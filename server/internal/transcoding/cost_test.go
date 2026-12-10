package transcoding_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// hwEngine is specEngine on a card described by the test.
type hwEngine struct {
	specEngine
	hw transcoding.Hardware
}

func (e *hwEngine) Hardware(context.Context) transcoding.Hardware { return e.hw }

func hwManager(t *testing.T, e transcoding.Engine, o transcoding.Options) *transcoding.Manager {
	t.Helper()
	o.Dir = filepath.Join(t.TempDir(), "t")
	o.Free = func(string) (int64, bool) { return 1 << 40, true }
	m, err := transcoding.NewManager(e, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return m
}

func encodeSpec(height int) transcoding.Spec {
	return transcoding.Spec{VideoIndex: 0, AudioIndex: -1, Encode: &transcoding.VideoEncode{Height: height, HWDecode: true}}
}

// Where the card counts each conversion's share (Hardware.EncodeCost), they
// start while the shares fit, MaxEncodes the ceiling; an administrator's own
// count leaves the shares aside.
func TestEncodesByTheirShareOfTheCard(t *testing.T) {
	// The share by the picture's height, as a test's stand-in for the film.
	share := func(s transcoding.Spec) float64 { return float64(s.Encode.Height) / 10000 }
	for _, c := range []struct {
		height, max int
		admin       int
		want        int
	}{
		{height: 1800, max: 8, want: 5}, // 5 × 0.18 fit, a sixth not
		{height: 1300, max: 8, want: 7},
		{height: 1240, max: 8, want: 8},
		{height: 1000, max: 8, want: 8}, // ten would fit: eight at most
		{height: 2000, max: 8, want: 5}, // five of a fifth make one
		{height: 1800, max: 8, admin: 3, want: 3},
	} {
		e := &hwEngine{hw: transcoding.Hardware{Name: "card", MaxEncodes: c.max, EncodeCost: share}}
		m := hwManager(t, e, transcoding.Options{MaxEncodes: c.admin, MaxRuns: 20})
		n := 0
		for ; n < 12; n++ {
			if err := m.Start(context.Background(), id.New(), encodeSpec(c.height)); err != nil {
				if err != transcoding.ErrBusy {
					t.Fatal(err)
				}
				break
			}
		}
		if n != c.want {
			t.Errorf("%+v: %d started", c, n)
		}
	}
}

// The card full and its memory holding no more hybrids (Hardware.HybridMax):
// the next one goes all on the processor, x264's lighter setting, and stays
// there after a seek; no more than the bench saw the processor hold.
func TestBeyondTheHybridsTheProcessor(t *testing.T) {
	if runtime.NumCPU()/4 < 3 {
		t.Skip("needs a quarter of the processors at 3 or more")
	}
	e := &hwEngine{hw: transcoding.Hardware{Name: "card", MaxEncodes: 1, HybridDecode: true, HybridMax: 1}}
	m := hwManager(t, e, transcoding.Options{Hybrid: true, MaxRuns: 20})
	quarter := runtime.NumCPU() / 4
	m.SetBench(&transcoding.Bench{Chains: map[string]transcoding.ChainBench{
		transcoding.ChainProcessor: {Viewers4K: 1, Viewers1080: quarter - 1, Speed4K: 4, Speed1080: 4}}})
	start := func(sid id.ID, s transcoding.Spec) *transcoding.VideoEncode {
		t.Helper()
		if err := m.Start(context.Background(), sid, s); err != nil {
			t.Fatal(err)
		}
		return e.specs[len(e.specs)-1].Encode
	}
	if got := start(id.New(), encodeSpec(1080)); got.Hardware != "card" || !got.HWDecode {
		t.Fatalf("first: %+v", got)
	}
	if got := start(id.New(), encodeSpec(1080)); !got.Hybrid || got.HWDecode || got.Hardware != "card" {
		t.Fatalf("second, hybrid: %+v", got)
	}
	third := id.New()
	if got := start(third, encodeSpec(1080)); got.Hardware != "" || got.Hybrid || got.HWDecode || got.Faster != 1 {
		t.Fatalf("third, on the processor: %+v", got)
	}
	if in, _ := m.Info(third); !in.SoftwareFallback {
		t.Error("the processor's run not said")
	}
	s := encodeSpec(1080)
	s.Seek = time.Minute
	if got := start(third, s); got.Hardware != "" {
		t.Fatalf("a seek went back to the card: %+v", got)
	}
	// As many on the processor alone as the bench saw it hold.
	for i := 2; i < quarter; i++ {
		start(id.New(), encodeSpec(1080))
	}
	if err := m.Start(context.Background(), id.New(), encodeSpec(1080)); err != transcoding.ErrBusy {
		t.Fatalf("past the bench's count: %v", err)
	}
}

// The card full, no hybrid left: all on the processor only where the bench
// measured it keeps up beside the card; otherwise refused. The laptop's RTX
// with two on the processor at 0.87 to 1.07 times (2026-12-01).
func TestTheProcessorTakesOnlyWhatTheBenchSawKeepUp(t *testing.T) {
	for _, c := range []struct {
		name  string
		bench *transcoding.Bench
		want  error
	}{
		{"no bench", nil, transcoding.ErrBusy},
		{"too slow beside the card", &transcoding.Bench{Chains: map[string]transcoding.ChainBench{
			transcoding.ChainProcessor: {Viewers1080: 3, Speed1080: 1.3}}}, transcoding.ErrBusy},
		{"keeps up", &transcoding.Bench{Chains: map[string]transcoding.ChainBench{
			transcoding.ChainProcessor: {Viewers1080: 3, Speed1080: 2.6}}}, nil},
	} {
		e := &hwEngine{hw: transcoding.Hardware{Name: "card", MaxEncodes: 2}}
		m := hwManager(t, e, transcoding.Options{MaxRuns: 20})
		m.SetBench(c.bench)
		for range 2 {
			if err := m.Start(context.Background(), id.New(), encodeSpec(1080)); err != nil {
				t.Fatal(err)
			}
		}
		// Two on the card: 1 + 2 x 0.25 = 1.5; 1.3 / 1.5 < 1.1, 2.6 / 1.5 > 1.1.
		err := m.Start(context.Background(), id.New(), encodeSpec(1080))
		if err != c.want {
			t.Errorf("%s: %v", c.name, err)
		}
		if err == nil && e.specs[len(e.specs)-1].Encode.Hardware != "" {
			t.Errorf("%s: not on the processor: %+v", c.name, e.specs[len(e.specs)-1].Encode)
		}
	}
}

// The card saying it has no room left (Hardware.HybridRoom): the conversion
// that would have been hybrid goes all on the processor instead of failing.
func TestNoRoomOnTheCardForAHybrid(t *testing.T) {
	asked := 0
	e := &hwEngine{hw: transcoding.Hardware{Name: "card", MaxEncodes: 1, HybridDecode: true,
		HybridRoom: func(context.Context) bool { asked++; return false }}}
	m := hwManager(t, e, transcoding.Options{Hybrid: true, MaxRuns: 20})
	for i := 0; i < 2; i++ {
		if err := m.Start(context.Background(), id.New(), encodeSpec(1080)); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.specs[1].Encode; got.Hardware != "" || got.Hybrid || got.HWDecode {
		t.Fatalf("second: %+v", got)
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}

// failRun is a hardware run that writes nothing and ends in error when it is
// let go (or stopped).
type failRun struct {
	done chan struct{}
	once sync.Once
}

func (r *failRun) end()                    { r.once.Do(func() { close(r.done) }) }
func (r *failRun) Done() <-chan struct{}   { return r.done }
func (r *failRun) Err() error              { return transcoding.ErrFailed }
func (r *failRun) Stop()                   { r.end() }
func (r *failRun) Position() time.Duration { return 0 }
func (r *failRun) Speed() float64          { return 0 }
func (r *failRun) Offset() time.Duration   { return 0 }

// failingCard starts its card's runs, which then fail before their first
// segment; the processor's work.
type failingCard struct {
	aheadEngine
	mu      sync.Mutex
	card    chan *failRun
	soft    int
	softDir string
	hold    bool // the card's run fails only when the test says
}

func (e *failingCard) Start(ctx context.Context, s transcoding.Spec, dir string) (transcoding.Run, error) {
	if s.Encode != nil && s.Encode.Hardware != "" {
		r := &failRun{done: make(chan struct{})}
		if !e.hold {
			r.end()
		}
		e.card <- r
		return r, nil
	}
	if _, err := os.Stat(dir); err != nil {
		return nil, err // as FFmpeg's "chdir: no such file or directory"
	}
	e.mu.Lock()
	e.soft++
	e.softDir = dir
	e.mu.Unlock()
	return e.aheadEngine.Start(ctx, s, dir)
}

func (e *failingCard) Hardware(context.Context) transcoding.Hardware {
	return transcoding.Hardware{Name: "card", MaxEncodes: 2}
}

// A card's run that fails at its start: the processor takes over, in the
// same folder made anew, and the player gets its segments.
func TestACardFailingAtStartFallsBackToTheProcessor(t *testing.T) {
	e := &failingCard{card: make(chan *failRun, 4)}
	m := hwManager(t, e, transcoding.Options{})
	sid := id.New()
	if err := m.Start(context.Background(), sid, encodeSpec(1080)); err != nil {
		t.Fatal(err)
	}
	if e.soft != 1 {
		t.Fatalf("processor runs: %d", e.soft)
	}
	if in, ok := m.Info(sid); !ok || !in.SoftwareFallback {
		t.Fatalf("info: %+v", in)
	}
	if p, ok := m.File(sid, transcoding.PlaylistName); !ok || filepath.Dir(p) != e.softDir {
		t.Fatalf("playlist %q, %v; the processor wrote in %q", p, ok, e.softDir)
	}
}

// Stopped while its card's run was failing: no processor run is started in a
// folder being removed, none is left running, and the start says so.
func TestNoFallbackForASessionStoppedMeanwhile(t *testing.T) {
	e := &failingCard{card: make(chan *failRun, 4), hold: true}
	m := hwManager(t, e, transcoding.Options{})
	sid := id.New()
	errc := make(chan error, 1)
	go func() { errc <- m.Start(context.Background(), sid, encodeSpec(1080)) }()
	select {
	case <-e.card:
	case <-time.After(5 * time.Second):
		t.Fatal("the card's run never started")
	}
	m.Stop(sid) // stops the card's run, which ends in error
	select {
	case err := <-errc:
		if !errors.Is(err, transcoding.ErrStopped) {
			t.Fatalf("start: %v, want ErrStopped", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("start never returned")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.soft != 0 {
		t.Fatalf("%d processor runs started for a stopped session", e.soft)
	}
	if len(m.Active()) != 0 {
		t.Fatalf("active: %v", m.Active())
	}
}
