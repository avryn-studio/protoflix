package transcoding_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// chainsEngine finds two chains, like the hybrid laptop, and remembers what
// each conversion was started with.
type chainsEngine struct {
	mu    sync.Mutex
	specs []transcoding.Spec
	woke  []string
}

type idleRun struct{ done chan struct{} }

func (r *idleRun) Done() <-chan struct{}   { return r.done }
func (r *idleRun) Err() error              { return nil }
func (r *idleRun) Position() time.Duration { return 0 }
func (r *idleRun) Speed() float64          { return 1 }
func (r *idleRun) Offset() time.Duration   { return 0 }
func (r *idleRun) Stop() {
	select {
	case <-r.done:
	default:
		close(r.done)
	}
}

func (e *chainsEngine) Start(_ context.Context, spec transcoding.Spec, dir string) (transcoding.Run, error) {
	for _, f := range []string{"seg00000.m4s", transcoding.PlaylistName} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			return nil, err
		}
	}
	e.mu.Lock()
	e.specs = append(e.specs, spec)
	e.mu.Unlock()
	return &idleRun{done: make(chan struct{})}, nil
}
func (e *chainsEngine) SelfTest(context.Context) error { return nil }
func (e *chainsEngine) Hardware(ctx context.Context) transcoding.Hardware {
	return e.Chains(ctx)[0].Hardware
}
func (e *chainsEngine) Chains(context.Context) []transcoding.Chain {
	return []transcoding.Chain{
		{Hardware: transcoding.Hardware{Name: "nvidia", Encoder: "h264_nvenc", MaxEncodes: 4, HybridDecode: true, ToneFilterCUDA: true}, Kind: "nvidia",
			Label: "RTX", MemoryBudget: 2000 << 20},
		{Hardware: transcoding.Hardware{Name: "vaapi:/dev/dri/renderD129", Encoder: "h264_vaapi", MaxEncodes: 4, ToneFilterVulkan: true}, Kind: "vaapi",
			Label: "AMD", Integrated: true, SystemMemory: true},
	}
}
func (e *chainsEngine) Processor(context.Context) transcoding.Hardware {
	return transcoding.Hardware{SoftwareEncode: 400e6, MaxHeight: 2160}
}
func (e *chainsEngine) Wake(_ context.Context, hw string) {
	e.mu.Lock()
	e.woke = append(e.woke, hw)
	e.mu.Unlock()
}

func newChainsManager(t *testing.T) (*transcoding.Manager, *chainsEngine) {
	t.Helper()
	e := &chainsEngine{}
	m, err := transcoding.NewManager(e, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), Hybrid: true, Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	p := transcoding.DefaultPlacement()
	p.AllCards = true
	m.SetPlacement(p)
	return m, e
}

func placed(chain string, load float64, mem int64) transcoding.Spec {
	return transcoding.Spec{VideoIndex: 0, AudioIndex: -1, Chain: chain, Load: load, Memory: mem,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 1080, Bitrate: 12e6, HWDecode: true, ToneMap: true, SoftToneMap: true, ToneFilter: true}}
}

func TestTheFirstDetectedChainIsTheSingleOne(t *testing.T) {
	m, _ := newChainsManager(t)
	if hw := m.Hardware(); hw.Name != "nvidia" {
		t.Fatalf("primary: %+v", hw)
	}
	cs := m.Chains()
	if len(cs) < 2 || cs[0].Label != "RTX" || cs[1].Label != "AMD" || !cs[1].Awake {
		t.Fatalf("chains: %+v", cs)
	}
}

func TestAPlacedConversionRunsOnItsChainWithItsCapabilities(t *testing.T) {
	m, e := newChainsManager(t)
	sid := id.New()
	i, err := m.StartFirst(context.Background(), sid, []transcoding.Spec{placed("vaapi:/dev/dri/renderD129", 1, 800<<20), placed("nvidia", 1, 800<<20)})
	if err != nil || i != 0 {
		t.Fatalf("start: %d %v", i, err)
	}
	enc := e.specs[0].Encode
	if enc.Hardware != "vaapi:/dev/dri/renderD129" || !enc.CardTones || enc.CardTonesVAAPI {
		t.Fatalf("the iGPU's chain: %+v", enc)
	}
	if in, _ := m.Info(sid); in.Chain != "vaapi:/dev/dri/renderD129" {
		t.Fatalf("info: %+v", in)
	}
	cs := m.Chains()
	if cs[1].Runs != 1 || cs[1].Load != 1 || cs[0].Runs != 0 {
		t.Fatalf("usage: %+v", cs)
	}
}

// The card's memory is counted: two 4K films fill 2000 MiB, the third goes
// to the next chain, and a seek of one of them stays on its chain.
func TestTheCardsMemoryIsCounted(t *testing.T) {
	m, e := newChainsManager(t)
	ctx := context.Background()
	var on []string
	sids := []id.ID{id.New(), id.New(), id.New()}
	for _, sid := range sids {
		i, err := m.StartFirst(ctx, sid, []transcoding.Spec{placed("nvidia", 1, 803<<20), placed("vaapi:/dev/dri/renderD129", 1, 803<<20)})
		if err != nil {
			t.Fatal(err)
		}
		on = append(on, []string{"nvidia", "vaapi"}[i])
	}
	if on[0] != "nvidia" || on[1] != "nvidia" || on[2] != "vaapi" {
		t.Fatalf("placed: %v", on)
	}
	// A seek: its room is its own.
	if err := m.Start(ctx, sids[0], placed("nvidia", 1, 803<<20)); err != nil {
		t.Fatalf("seek: %v", err)
	}
	if got := e.specs[len(e.specs)-1].Encode.Hardware; got != "nvidia" {
		t.Fatalf("seek on %s", got)
	}
	// A hybrid one takes 157 MiB: 1763 MiB fit, a third full one would not.
	if err := m.Start(ctx, id.New(), placed("nvidia", 1, 803<<20)); !errors.Is(err, transcoding.ErrChainFull) {
		t.Fatalf("over the memory: %v", err)
	}
	h := placed("nvidia", 1, 157<<20)
	h.Hybrid = true
	h.Encode.HWDecode = false
	if err := m.Start(ctx, id.New(), h); err != nil {
		t.Fatalf("hybrid: %v", err)
	}
}

func TestTheAdministratorsLimitsHold(t *testing.T) {
	m, _ := newChainsManager(t)
	ctx := context.Background()
	p := m.Placement()
	p.Disabled = []string{"nvidia"}
	p.MaxEncodes = map[string]int{"vaapi:/dev/dri/renderD129": 1}
	m.SetPlacement(p)
	if err := m.Start(ctx, id.New(), placed("nvidia", 0.4, 300<<20)); !errors.Is(err, transcoding.ErrChainFull) {
		t.Fatalf("disabled: %v", err)
	}
	if err := m.Start(ctx, id.New(), placed("vaapi:/dev/dri/renderD129", 3, 0)); err != nil {
		t.Fatalf("one: %v", err)
	}
	if _, err := m.StartFirst(ctx, id.New(), []transcoding.Spec{placed("vaapi:/dev/dri/renderD129", 0.4, 0)}); !errors.Is(err, transcoding.ErrBusy) {
		t.Fatalf("a second: %v", err)
	}
}

func TestTheProcessorIsTimedAndShared(t *testing.T) {
	m, e := newChainsManager(t)
	until := time.Now().Add(5 * time.Second)
	for len(m.Chains()) < 3 && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
	}
	cs := m.Chains()
	if len(cs) != 3 || cs[2].Kind != transcoding.ChainProcessor {
		t.Fatalf("processor: %+v", cs)
	}
	sp := placed(transcoding.ChainProcessor, 1, 0)
	sp.Encode.HWDecode = false
	if err := m.Start(context.Background(), id.New(), sp); err != nil {
		t.Fatal(err)
	}
	if enc := e.specs[0].Encode; enc.Hardware != "" || enc.CardTones {
		t.Fatalf("on the processor: %+v", enc)
	}
}

func TestOnlyTheChosenCardIsWoken(t *testing.T) {
	m, e := newChainsManager(t)
	m.Chains()                               // detected
	m.WakeChain("vaapi:/dev/dri/renderD129") // does not sleep
	m.WakeChain("nvidia")
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		e.mu.Lock()
		n := len(e.woke)
		e.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.woke) != 1 || e.woke[0] != "nvidia" {
		t.Fatalf("woke: %v", e.woke)
	}
}

// What a conversion takes of the system's memory counts by its estimate until
// it has made its first segment, then by what shows: 3 GiB available, 1 GiB
// kept, 800 MiB each, two fit, not four, whether they show or not yet.
func TestAnIGPUsConversionsCountTheirMemoryOnce(t *testing.T) {
	var e *chainsEngine
	defer transcoding.SetMemAvailable(func() int64 {
		e.mu.Lock()
		defer e.mu.Unlock()
		return 3<<30 - int64(len(e.specs))*800<<20 // what started shows
	})()
	m, eng := newChainsManager(t)
	e = eng
	ctx := context.Background()
	ok := 0
	for range 4 {
		if err := m.Start(ctx, id.New(), placed("vaapi:/dev/dri/renderD129", 0.5, 800<<20)); err == nil {
			ok++
		} else if !errors.Is(err, transcoding.ErrChainFull) {
			t.Fatal(err)
		}
	}
	if ok != 2 {
		t.Fatalf("%d placed", ok)
	}
}

func TestRextDecodingIsAnAbility(t *testing.T) {
	hw := transcoding.Hardware{Decodes: func(s transcoding.Source) bool {
		return s.Codec == "hevc" && (s.PixFmt == "yuv420p12le" || s.PixFmt == "yuv422p10le")
	}}
	got := strings.Join(transcoding.Abilities(hw), ",")
	if got != "decode_hevc12,decode_hevc422" {
		t.Fatalf("abilities: %s", got)
	}
	ex := transcoding.Exclusives([]transcoding.Hardware{hw, {Decodes: func(s transcoding.Source) bool { return s.PixFmt == "yuv420p12le" }}})
	if strings.Join(ex[0], ",") != "decode_hevc422" || len(ex[1]) != 0 {
		t.Fatalf("exclusives: %v", ex)
	}
}

// A reserve waits only where the card has room beside its conversions
// (ffmpeg.SetReserveGate): 2000 MiB, two films of 950 leave 100.
func TestCardRoomCountsTheConversions(t *testing.T) {
	m, _ := newChainsManager(t)
	ctx := context.Background()
	m.Hardware() // the detection done
	if !m.CardRoom("nvidia", 46<<20) {
		t.Fatal("an empty card has room")
	}
	for range 2 {
		if _, err := m.StartFirst(ctx, id.New(), []transcoding.Spec{placed("nvidia", 1, 950<<20)}); err != nil {
			t.Fatal(err)
		}
	}
	if !m.CardRoom("nvidia", 46<<20) || m.CardRoom("nvidia", 101<<20) {
		t.Fatal("100 MiB left: room for a reserve, not for more")
	}
	if m.CardRoom("nowhere", 1) {
		t.Fatal("an unknown chain has no room")
	}
	if !m.CardRoom("vaapi:/dev/dri/renderD129", 1<<40) {
		t.Fatal("a chain with no budget has room")
	}
}
