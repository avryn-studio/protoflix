package transcoding

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// benchFake is an engine whose chains share their throughput between the
// conversions they run at once, as a card's decoder does: each card
// conversion goes at the card's total for that source divided by how many
// run there. A hybrid one goes at hybridSpeed. Positions, processor time
// and watts are integrated exactly between starts and stops.
type benchFake struct {
	chains []Chain
	// tput: by hardware name ("" for the processor), then source height.
	tput        map[string]map[int]float64
	hybridSpeed float64
	// cost, when set: what one conversion (decode: its decoding alone)
	// takes of its chain's time per second of source; those on one chain
	// then go at one speed, the chain's time shared by their costs.
	cost   func(s Spec, decode bool) float64
	cpus   float64 // logical processors, for CPUTimes
	cpuPer float64 // what one conversion takes of them

	mu       sync.Mutex
	runs     []*fakeRun
	at       time.Time // last integration
	busy     float64
	total    float64
	started  int
	samples  int
	watts    map[string]float64 // by chain, per conversion
	playback chan struct{}      // closed at the first run that is not the bench's
}

type fakeRun struct {
	e      *benchFake
	spec   Spec
	bench  bool
	decode bool
	pos    float64 // seconds
	speed  float64
	done   chan struct{}
	once   sync.Once
	stopAt time.Time
}

func (e *benchFake) SelfTest(context.Context) error { return nil }
func (e *benchFake) Hardware(context.Context) Hardware {
	if len(e.chains) == 0 {
		return Hardware{}
	}
	return e.chains[0].Hardware
}
func (e *benchFake) Chains(context.Context) []Chain { return e.chains }
func (e *benchFake) Processor(context.Context) Hardware {
	return Hardware{SoftwareEncode: 1e8, SoftToneMap: true, MaxHeight: 1080}
}

// integrate brings every run and the processor's time to now, under mu.
func (e *benchFake) integrate() {
	now := time.Now()
	if !e.at.IsZero() {
		dt := now.Sub(e.at).Seconds()
		active := 0.0
		for _, r := range e.runs {
			if !r.stopped() {
				r.pos += dt * r.speed
				active++
			}
		}
		e.total += dt * e.cpus
		e.busy += dt * min(e.cpus, active*e.cpuPer)
	}
	e.at = now
}

// share sets each running conversion's speed, under mu.
func (e *benchFake) share() {
	n := map[string]int{}
	sum := map[string]float64{}
	for _, r := range e.runs {
		if !r.stopped() && !r.spec.Encode.Hybrid {
			n[r.spec.Encode.Hardware]++
			if e.cost != nil {
				sum[r.spec.Encode.Hardware] += e.cost(r.spec, r.decode)
			}
		}
	}
	for _, r := range e.runs {
		if r.stopped() {
			continue
		}
		if r.spec.Encode.Hybrid {
			r.speed = e.hybridSpeed
			continue
		}
		hw := r.spec.Encode.Hardware
		if e.cost != nil {
			r.speed = 1 / sum[hw]
			continue
		}
		r.speed = e.tput[hw][r.spec.Encode.SourceHeight] / float64(n[hw])
		if r.decode {
			r.speed *= 3
		}
	}
}

func (e *benchFake) Start(ctx context.Context, s Spec, dir string) (Run, error) {
	return e.start(s, dir, false)
}

func (e *benchFake) StartDecode(_ context.Context, s Spec, dir string) (Run, error) {
	return e.start(s, dir, true)
}

func (e *benchFake) start(s Spec, dir string, decode bool) (Run, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	bench := strings.HasPrefix(filepath.Base(dir), "r") // the bench's steps: r1, r2…
	r := &fakeRun{e: e, spec: s, bench: bench, decode: decode, done: make(chan struct{})}
	if !bench {
		if e.playback != nil {
			select {
			case <-e.playback:
			default:
				close(e.playback)
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "seg1.m4s"), []byte("x"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, PlaylistName), []byte("#EXTM3U\n"), 0o600)
		s.Encode = &VideoEncode{Hardware: "slow", SourceHeight: 1}
		r.spec = s
	}
	e.integrate()
	e.runs = append(e.runs, r)
	e.started++
	e.share()
	return r, nil
}

func (r *fakeRun) stopped() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (r *fakeRun) Done() <-chan struct{} { return r.done }
func (r *fakeRun) Err() error            { return nil }
func (r *fakeRun) Offset() time.Duration { return 0 }
func (r *fakeRun) Speed() float64        { return r.speed }
func (r *fakeRun) Stop() {
	r.once.Do(func() {
		r.e.mu.Lock()
		r.e.integrate()
		close(r.done)
		r.e.share()
		r.e.mu.Unlock()
	})
}
func (r *fakeRun) Position() time.Duration {
	r.e.mu.Lock()
	defer r.e.mu.Unlock()
	r.e.integrate()
	if r.pos == 0 && !r.stopped() {
		return time.Millisecond // its first segment, at once
	}
	return time.Duration(r.pos * float64(time.Second))
}

// live counts the conversions running, the bench's or not.
func (e *benchFake) live(bench bool) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, r := range e.runs {
		if r.bench == bench && !r.stopped() {
			n++
		}
	}
	return n
}

func (e *benchFake) BenchSamples(_ context.Context, dir string, _ []Chain, sources []BenchSource) (map[string]string, error) {
	e.mu.Lock()
	e.samples++
	e.mu.Unlock()
	out := map[string]string{}
	for _, s := range sources {
		if err := os.WriteFile(filepath.Join(dir, s.Name+".mkv"), []byte("x"), 0o600); err != nil {
			return nil, err
		}
		out[s.Name] = s.Name + ".mkv"
	}
	return out, nil
}

type fakeMeter struct {
	e     *benchFake
	chain string
}

func (f fakeMeter) Watts() (float64, bool) {
	f.e.mu.Lock()
	defer f.e.mu.Unlock()
	n := 0.0
	for _, r := range f.e.runs {
		if !r.stopped() && r.spec.Encode.Hardware == f.chain {
			n++
		}
	}
	return 5 + n*f.e.watts[f.chain], true
}

func (e *benchFake) PowerMeter(c Chain) PowerMeter {
	name := c.Hardware.Name
	if c.Kind == ChainProcessor {
		name = ""
	}
	if _, ok := e.watts[name]; !ok {
		return nil
	}
	return fakeMeter{e, name}
}

func (e *benchFake) CPUTimes() (float64, float64, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.integrate()
	return e.busy, e.total, true
}

func (e *benchFake) BenchInfo(context.Context, []Chain) BenchInfo {
	return BenchInfo{FFmpeg: "8.0-protoflix", CPU: "Test CPU", Drivers: map[string]string{"gtx": "driver 591.44"}}
}

var _ Bencher = (*benchFake)(nil)

// shortBench shrinks the bench's times for a test.
func shortBench(t *testing.T) {
	q, w, f, i := benchQuiet, benchWindow, benchFirst, benchIdle
	benchQuiet, benchWindow, benchFirst, benchIdle = 150*time.Millisecond, 120*time.Millisecond, time.Second, 40*time.Millisecond
	t.Cleanup(func() { benchQuiet, benchWindow, benchFirst, benchIdle = q, w, f, i })
}

func decodesAll(Source) bool { return true }

// gtxChain is the tower's GTX 1080 as the bench sees it, amdChain a card
// of its own that takes hybrid ones too.
var (
	gtxChain = Chain{Hardware: Hardware{Name: "gtx", MaxEncodes: 8, HybridDecode: true, SoftToneMap: true, DecodesBeforeSoftToneMap: true,
		ToneFilterCUDA: true, Decodes: decodesAll}, Kind: "nvidia", Label: "GeForce GTX 1080"}
	amdChain = Chain{Hardware: Hardware{Name: "amd", MaxEncodes: 2, HybridDecode: true, SoftToneMap: true, DecodesBeforeSoftToneMap: true,
		Decodes: decodesAll}, Kind: "vaapi", Driver: "amdgpu", Label: "AMD · renderD129"}
)

func benchManager(t *testing.T, e *benchFake) *Manager {
	t.Helper()
	shortBench(t)
	saved := memAvailable
	memAvailable = func() int64 { return 0 }
	t.Cleanup(func() { memAvailable = saved })
	m, err := NewManager(e, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	m.Hardware()
	return m
}

// The bench finds, on each chain, how many conversions keep 1.2 times real
// time together, and what bounds them: the GTX's 8 NVENC sessions, the
// other card's decoder, the processor; the hybrid ones beside a card's own,
// within the processor's share; watts and the processor's share read.
func TestBenchCounts(t *testing.T) {
	e := &benchFake{chains: []Chain{gtxChain, amdChain}, hybridSpeed: 1.5, cpus: 16, cpuPer: 1,
		tput: map[string]map[int]float64{
			"gtx": {2160: 10.9, 1080: 40},
			"amd": {2160: 3, 1080: 4.9},
			"":    {2160: 0.8, 1080: 6},
		},
		watts: map[string]float64{"gtx": 10, "": 4}}
	m := benchManager(t, e)
	b, err := m.RunBench(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	gtx, amd, proc := b.Chains["gtx"], b.Chains["amd"], b.Chains[ChainProcessor]
	if gtx.Viewers4K != 8 || gtx.Viewers1080 != 8 || gtx.Hybrid4K != 0 || !slices.Equal(gtx.Limits, []string{LimitSessions}) {
		t.Fatalf("gtx: %+v", gtx)
	}
	if gtx.Speed4K < 1.3 || gtx.Speed4K > 1.42 || !gtx.WattsMeasured || gtx.WattsIdle != 5 || gtx.WattsBusy != 85 {
		t.Fatalf("gtx, speed and watts: %+v", gtx)
	}
	if amd.Viewers4K != 2 || amd.Viewers1080 != 4 || amd.Hybrid4K != processorShare() || !slices.Equal(amd.Limits, []string{LimitDecoder}) || amd.WattsMeasured {
		t.Fatalf("amd: %+v", amd)
	}
	// The GTX holds its 8 sessions well ahead: sharing adds viewers; the
	// AMD card's decoder runs out first: it adds none.
	if gtx.Sharing != SharingHelps || gtx.SharingViewers != 2 || amd.Sharing != SharingNoGain || proc.Sharing != "" {
		t.Fatalf("sharing: gtx %q %d, amd %q, processor %q", gtx.Sharing, gtx.SharingViewers, amd.Sharing, proc.Sharing)
	}
	if amd.HybridCPUShare <= amd.CPUShare || amd.CPUShare <= 0 {
		t.Fatalf("amd, processor share: %+v", amd)
	}
	share := processorShare()
	if proc.Viewers4K != 0 || proc.Viewers1080 != min(5, share) || !slices.Equal(proc.Limits, []string{LimitCPU}) || !proc.WattsMeasured {
		t.Fatalf("processor: %+v", proc)
	}
	if b.At.IsZero() || b.Fingerprint != m.Fingerprint() {
		t.Fatalf("bench: %+v", b)
	}
	if e.live(true) != 0 {
		t.Fatal("bench conversions left running")
	}
	// What it leaves in the conversions' folder is gone.
	left, _ := os.ReadDir(m.o.Dir)
	if len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
	// The most places each chain held: either source, hybrid ones included,
	// the card's 8 sessions at most.
	if gtx.MaxPlaces != 8 || amd.MaxPlaces != max(4, 2+share) || proc.MaxPlaces != min(5, share) {
		t.Fatalf("max places: gtx %d, amd %d, processor %d", gtx.MaxPlaces, amd.MaxPlaces, proc.MaxPlaces)
	}
	// Then the estimate is the bench's, and the chains carry their bound.
	m.SetBench(b)
	if est := m.Estimate(Preset(ModeMax, m.Chains(), b)); !est.Measured || est.Viewers4K < 8 {
		t.Fatalf("estimate: %+v", est)
	}
	for _, c := range m.Chains() {
		if name := c.Hardware.Name; c.Kind != ChainProcessor && c.MaxPlaces != b.Chains[name].MaxPlaces {
			t.Fatalf("%s: max places %d, measured %d", name, c.MaxPlaces, b.Chains[name].MaxPlaces)
		}
	}
	// A count of places beyond the bench's is brought down to it.
	m.SetPlacement(Placement{AllCards: true, MaxEncodes: map[string]int{"gtx": 12, "amd": 1}})
	if got := m.Placement().MaxEncodes; got["gtx"] != 8 || got["amd"] != 1 {
		t.Fatalf("bounded: %v", got)
	}
}

// A playback that starts stops the bench's step under way before its own
// conversion starts; the bench goes on once the server is idle again, and
// ends with every figure.
func TestBenchStopsForAPlayback(t *testing.T) {
	e := &benchFake{chains: []Chain{gtxChain}, hybridSpeed: 1.5, cpus: 16, cpuPer: 1, playback: make(chan struct{}),
		tput: map[string]map[int]float64{"gtx": {2160: 10.9, 1080: 40}, "": {2160: 0.8, 1080: 6}, "slow": {1: 1}}}
	m := benchManager(t, e)
	var logged syncBuffer
	m.o.Logger = slog.New(slog.NewTextHandler(&logged, nil))
	type result struct {
		b   *Bench
		err error
	}
	got := make(chan result, 1)
	go func() {
		b, err := m.RunBench(context.Background())
		got <- result{b, err}
	}()
	until(t, "the bench never ran", func() bool { return e.live(true) > 0 })
	if _, err := m.RunBench(context.Background()); !errors.Is(err, ErrBenchRunning) {
		t.Fatalf("a second bench: %v", err)
	}
	sid := id.New()
	if err := m.Start(context.Background(), sid, Spec{VideoIndex: 0, AudioIndex: -1}); err != nil {
		t.Fatal(err)
	}
	<-e.playback
	if n := e.live(true); n != 0 {
		t.Fatalf("%d bench conversions beside a playback", n)
	}
	// While someone watches, nothing of the bench runs.
	stop := time.Now().Add(3 * benchQuiet)
	for time.Now().Before(stop) {
		if e.live(true) != 0 {
			t.Fatal("the bench went on during a playback")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m.Stop(sid)
	var r result
	select {
	case r = <-got:
	case <-time.After(30 * time.Second):
		t.Fatal("the bench never ended")
	}
	if r.err != nil || r.b.Chains["gtx"].Viewers4K != 8 {
		t.Fatalf("bench: %+v %v", r.b, r.err)
	}
	// The journal says it waited, and when it went on.
	for _, want := range []string{"bench waits for no one to watch", "bench goes on"} {
		if !strings.Contains(logged.String(), want) {
			t.Fatalf("not in the journal: %q in %s", want, logged.String())
		}
	}
}

// syncBuffer: a log written from several goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A bench stopped by its caller says so, and leaves nothing running.
func TestBenchCancelled(t *testing.T) {
	e := &benchFake{chains: []Chain{gtxChain}, hybridSpeed: 1.5, cpus: 16, cpuPer: 1,
		tput: map[string]map[int]float64{"gtx": {2160: 10.9, 1080: 40}, "": {2160: 0.8, 1080: 6}}}
	m := benchManager(t, e)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := m.RunBench(ctx)
		done <- err
	}()
	until(t, "the bench never ran", func() bool { return e.live(true) > 0 })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if e.live(true) != 0 {
		t.Fatal("bench conversions left running")
	}
}

// The fingerprint names the chains, their drivers, our FFmpeg and the
// processor: another driver or FFmpeg, another fingerprint.
func TestFingerprint(t *testing.T) {
	chains := []Chain{gtxChain, amdChain, {Hardware: Hardware{Name: "processor"}, Kind: ChainProcessor}}
	info := BenchInfo{FFmpeg: "8.0-protoflix", CPU: "AMD Ryzen 7 5700G", Drivers: map[string]string{"gtx": "driver 591.44", "amd": "amdgpu kernel 6.17"}}
	fp := fingerprint(chains, info, 16)
	want := "ffmpeg 8.0-protoflix | cpu AMD Ryzen 7 5700G ×16 | gtx (GeForce GTX 1080) driver 591.44 | amd (AMD · renderD129) amdgpu kernel 6.17"
	if fp != want {
		t.Fatalf("fingerprint:\n%s\nwant\n%s", fp, want)
	}
	info.Drivers["gtx"] = "driver 596.02"
	if fingerprint(chains, info, 16) == fp {
		t.Fatal("same fingerprint after a driver update")
	}
	if fingerprint(chains, info, 16) == fingerprint(chains, info, 8) {
		t.Fatal("same fingerprint with fewer processors")
	}
}

// Without a planner, the bench's own plans: 4K HDR10 mapped to 1080p, the
// 1080p one held to a lower bitrate, decoded on the card where it can.
func TestDefaultBenchPlan(t *testing.T) {
	s, ok := defaultBenchPlan(gtxChain.Hardware, Bench4K, "/r", "a.mkv")
	if !ok || s.Encode.Height != 1080 || !s.Encode.ToneMap || !s.Encode.HWDecode || s.Encode.Bitrate != 12e6 || s.AudioIndex != -1 {
		t.Fatalf("4K: %+v %+v", s, s.Encode)
	}
	s, ok = defaultBenchPlan(Hardware{SoftToneMap: true}, Bench1080, "/r", "b.mkv")
	if !ok || s.Encode.Height != 1080 || s.Encode.ToneMap || s.Encode.HWDecode || s.Encode.Bitrate >= Bench1080.BitRate {
		t.Fatalf("1080p: %+v %+v", s, s.Encode)
	}
	if _, ok := defaultBenchPlan(Hardware{}, Bench4K, "/r", "a.mkv"); ok {
		t.Fatal("4K HDR10 planned where no tones are mapped")
	}
}
