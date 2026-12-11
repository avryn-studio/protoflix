package transcoding

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// resizeRun is a run that can be made smaller while it goes on (Resizer):
// at the media time it answers, its speed becomes the new size's. It writes
// one playlist, as FFmpeg with patches 0090 and 0091 does.
type resizeRun struct {
	e     *resizeEngine
	spec  Spec
	dir   string
	done  chan struct{}
	once  sync.Once
	mu    sync.Mutex
	t0    time.Time
	pos0  time.Duration
	speed float64
	// pending change: from at, this speed
	at      time.Duration
	next    float64
	changes int
}

type resizeAsk struct {
	w, h    int
	bitrate int64
	at      time.Duration
}

func (r *resizeRun) Done() <-chan struct{} { return r.done }
func (r *resizeRun) Err() error            { return nil }
func (r *resizeRun) Offset() time.Duration { return r.spec.Seek }
func (r *resizeRun) Speed() float64        { return 0 }
func (r *resizeRun) Stop()                 { r.once.Do(func() { close(r.done) }) }

func (r *resizeRun) Position() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	pos := r.pos0 + time.Duration(float64(time.Since(r.t0))*r.speed)
	if r.at > 0 && pos >= r.at {
		// From the change on, at the new size's speed.
		reached := r.t0.Add(time.Duration(float64(r.at-r.pos0) / r.speed))
		r.t0, r.pos0, r.speed, r.at = reached, r.at, r.next, 0
		r.changes++
		pos = r.pos0 + time.Duration(float64(time.Since(r.t0))*r.speed)
	}
	return pos
}

func (r *resizeRun) Resize(w, h int, bitrate int64) (time.Duration, error) {
	r.e.mu.Lock()
	fail := r.e.fail > 0 && len(r.e.asks) >= r.e.fail-1
	if !fail {
		r.e.asks = append(r.e.asks, resizeAsk{w, h, bitrate, 0})
	}
	r.e.mu.Unlock()
	if fail {
		return 0, errors.New("disk full")
	}
	pos := r.Position()
	at := (pos/segEvery + 3) * segEvery
	r.mu.Lock()
	r.at, r.next = at, r.e.speeds[h]
	r.mu.Unlock()
	r.e.mu.Lock()
	r.e.asks[len(r.e.asks)-1].at = r.spec.Seek + at
	r.e.mu.Unlock()
	return r.spec.Seek + at, nil
}

func (r *resizeRun) write() {
	t := time.NewTicker(5 * time.Millisecond)
	defer t.Stop()
	written := -1
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
		}
		segs := int(r.Position() / segEvery)
		if segs == written {
			continue
		}
		written = segs
		var b strings.Builder
		fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MAP:URI=%q\n", InitName)
		for i := 0; i < segs; i++ {
			fmt.Fprintf(&b, "#EXTINF:%.6f,\nseg%05d.m4s\n", segEvery.Seconds(), i)
			_ = os.WriteFile(filepath.Join(r.dir, fmt.Sprintf("seg%05d.m4s", i)), []byte("x"), 0o600)
		}
		if segs > 0 {
			_ = writeFileAtomic(filepath.Join(r.dir, PlaylistName), []byte(b.String()))
		}
	}
}

type resizeEngine struct {
	speeds map[int]float64 // by height
	can    bool            // Hardware.ResizeInRun
	fail   int             // the fail-th Resize fails (0: none)
	mu     sync.Mutex
	runs   []*resizeRun
	asks   []resizeAsk
}

func (e *resizeEngine) Start(_ context.Context, s Spec, dir string) (Run, error) {
	r := &resizeRun{e: e, spec: s, dir: dir, done: make(chan struct{}), t0: time.Now(), speed: e.speeds[s.Encode.Height]}
	e.mu.Lock()
	e.runs = append(e.runs, r)
	e.mu.Unlock()
	go r.write()
	return r, nil
}
func (e *resizeEngine) SelfTest(context.Context) error { return nil }
func (e *resizeEngine) Hardware(context.Context) Hardware {
	return Hardware{ResizeInRun: e.can}
}

func (e *resizeEngine) state() ([]*resizeRun, []resizeAsk) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]*resizeRun(nil), e.runs...), append([]resizeAsk(nil), e.asks...)
}

func resizeManager(t *testing.T, e *resizeEngine) *Manager {
	t.Helper()
	shortKeepUp(t)
	m, err := NewManager(e, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 20 * time.Millisecond,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return m
}

// With an FFmpeg that can, a slow conversion on the processor is made smaller
// within its run: no second run, the rung's size and bitrate asked once, the
// playlist served as the run writes it, and its init segments too.
func TestKeepUpLowersTheSizeInTheRun(t *testing.T) {
	e := &resizeEngine{speeds: map[int]float64{1080: 0.7, 720: 1.4, 540: 2}, can: true}
	m := resizeManager(t, e)
	sid := id.New()
	if err := m.Start(context.Background(), sid, keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, asks := e.state(); len(asks) == 0 && time.Now().Before(deadline); _, asks = e.state() {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond) // long enough for a second step, were there one
	runs, asks := e.state()
	if len(runs) != 1 || len(asks) != 1 {
		t.Fatalf("%d runs, asks %+v", len(runs), asks)
	}
	if !runs[0].spec.KeepUp.InRun || ladder.InRun {
		t.Fatalf("InRun %v on the run, %v on the plan's ladder", runs[0].spec.KeepUp.InRun, ladder.InRun)
	}
	if a := asks[0]; a.w != 1280 || a.h != 720 || a.bitrate != 4e6 || a.at <= 0 || a.at%segEvery != 0 {
		t.Fatalf("asked %+v", a)
	}
	runs[0].mu.Lock()
	changes := runs[0].changes
	runs[0].mu.Unlock()
	if changes != 1 {
		t.Fatalf("%d changes made", changes)
	}
	if in, _ := m.Info(sid); in.LoweredWidth != 1280 || in.LoweredHeight != 720 || in.Ended {
		t.Fatalf("info: %+v", in)
	}
	// FFmpeg's own playlist, not one joined by the Manager.
	p, ok := m.File(sid, PlaylistName)
	if !ok || filepath.Base(p) != PlaylistName {
		t.Fatalf("playlist %q", p)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "#EXT-X-DISCONTINUITY") {
		t.Fatalf("joined by the Manager:\n%s", b)
	}
	// The init segments FFmpeg writes at each change are served.
	for _, name := range []string{"init1.mp4", "init2.mp4"} {
		_ = os.WriteFile(filepath.Join(filepath.Dir(p), name), []byte("moov"), 0o600)
		if got, ok := m.File(sid, name); !ok || filepath.Base(got) != name {
			t.Fatalf("%s not served: %q", name, got)
		}
	}
	// What FFmpeg reads is not.
	_ = os.WriteFile(filepath.Join(filepath.Dir(p), "reinit.txt"), []byte("x"), 0o600)
	if _, ok := m.File(sid, "reinit.txt"); ok {
		t.Fatal("reinit.txt served")
	}

	// A seek keeps the lower size, in a run that can be lowered again.
	if err := m.Start(context.Background(), sid, func() Spec { s := keepUpSpec(ladder); s.Seek = time.Minute; return s }()); err != nil {
		t.Fatal(err)
	}
	runs, _ = e.state()
	if last := runs[len(runs)-1].spec; last.Encode.Height != 720 || !last.KeepUp.InRun {
		t.Fatalf("after the seek: %dx%d, in run %v", last.Encode.Width, last.Encode.Height, last.KeepUp.InRun)
	}
}

// Still behind once the first change is made: one more rung, within the same
// run, and never back up.
func TestKeepUpLowersTheSizeInTheRunTwice(t *testing.T) {
	e := &resizeEngine{speeds: map[int]float64{1080: 0.7, 720: 0.75, 540: 0.9}, can: true}
	m := resizeManager(t, e)
	if err := m.Start(context.Background(), id.New(), keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	runs, asks := e.state()
	if len(runs) != 1 || len(asks) != 2 || asks[0].h != 720 || asks[1].h != 540 || asks[1].bitrate != 2e6 || asks[1].at <= asks[0].at {
		t.Fatalf("%d runs, asks %+v", len(runs), asks)
	}
}

// Nothing is measured before the change is reached: until then the run still
// makes the larger picture, and a second step would be taken for nothing.
func TestKeepUpWaitsForTheChangeInTheRun(t *testing.T) {
	e := &resizeEngine{speeds: map[int]float64{1080: 0.7, 720: 1.4, 540: 2}, can: true}
	m := resizeManager(t, e)
	sid := id.New()
	if err := m.Start(context.Background(), sid, keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, asks := e.state(); len(asks) == 0 && time.Now().Before(deadline); _, asks = e.state() {
		time.Sleep(5 * time.Millisecond)
	}
	m.mu.Lock()
	waiting := m.sessions[sid].resizeAt
	m.mu.Unlock()
	_, asks := e.state()
	if len(asks) != 1 || waiting != asks[0].at {
		t.Fatalf("waiting for %v, asks %+v", waiting, asks)
	}
}

// Without the ability (an FFmpeg without 0090 and 0091, ProtoFlix 1.0.0's
// included), the run is restarted as before, even if it could be asked.
func TestKeepUpRestartsWithoutTheAbility(t *testing.T) {
	e := &resizeEngine{speeds: map[int]float64{1080: 0.7, 720: 1.4, 540: 2}}
	m := resizeManager(t, e)
	if err := m.Start(context.Background(), id.New(), keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for runs, _ := e.state(); len(runs) < 2 && time.Now().Before(deadline); runs, _ = e.state() {
		time.Sleep(10 * time.Millisecond)
	}
	runs, asks := e.state()
	if len(runs) != 2 || len(asks) != 0 || runs[0].spec.KeepUp.InRun || runs[1].spec.Part == nil || runs[1].spec.Encode.Height != 720 {
		t.Fatalf("%d runs, asks %+v", len(runs), asks)
	}
}

// A change that cannot be asked (the file not written) falls back to the
// restart; once the run's playlist holds a change, it keeps the size instead,
// as a part would write init1.mp4 again.
func TestKeepUpInRunFailure(t *testing.T) {
	e := &resizeEngine{speeds: map[int]float64{1080: 0.7, 720: 1.4, 540: 2}, can: true, fail: 1}
	m := resizeManager(t, e)
	if err := m.Start(context.Background(), id.New(), keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for runs, _ := e.state(); len(runs) < 2 && time.Now().Before(deadline); runs, _ = e.state() {
		time.Sleep(10 * time.Millisecond)
	}
	runs, _ := e.state()
	if len(runs) != 2 || runs[1].spec.Part == nil || runs[1].spec.KeepUp.InRun {
		t.Fatalf("%d runs", len(runs))
	}

	e = &resizeEngine{speeds: map[int]float64{1080: 0.7, 720: 0.75, 540: 0.9}, can: true, fail: 2}
	m = resizeManager(t, e)
	if err := m.Start(context.Background(), id.New(), keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	runs, asks := e.state()
	if len(runs) != 1 || len(asks) != 1 || asks[0].h != 720 {
		t.Fatalf("%d runs, asks %+v", len(runs), asks)
	}
}

// The decoder's wall holds within the run as with the restart: no smaller
// size would keep up, nothing is asked.
func TestKeepUpInRunKeepsTheSizeWhenTheDecoderIsTheWall(t *testing.T) {
	e := &resizeEngine{speeds: map[int]float64{1080: 0.6, 720: 0.65, 540: 0.68}, can: true}
	m := resizeManager(t, e)
	wall := &KeepUp{Rungs: []Rung{{1920, 1080, 8e6, 1}, {1280, 720, 4e6, 0.92}, {960, 540, 2e6, 0.88}}}
	if err := m.Start(context.Background(), id.New(), keepUpSpec(wall)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if runs, asks := e.state(); len(runs) != 1 || len(asks) != 0 {
		t.Fatalf("%d runs, asks %+v", len(runs), asks)
	}
}

// Which runs are marked: the setting on, the ability found, an encode on the
// processor; never a card, a hybrid, burnt subtitles, tones (they would stay
// at the planned size), a file still arriving or a part.
func TestInRunMarksOnlyTheProcessor(t *testing.T) {
	m := &Manager{hardware: Hardware{ResizeInRun: true}}
	base := func() Spec { return keepUpSpec(ladder) }
	if s := m.inRun(base()); !s.KeepUp.InRun || ladder.InRun {
		t.Fatal("processor encode not marked, or the shared ladder changed")
	}
	sub := 3
	for name, change := range map[string]func(*Spec){
		"setting off": func(s *Spec) { s.KeepUp = nil },
		"a card":      func(s *Spec) { e := *s.Encode; e.Hardware = "vaapi"; s.Encode = &e },
		"hybrid":      func(s *Spec) { e := *s.Encode; e.Hybrid = true; s.Encode = &e; s.Hybrid = true },
		"card decode": func(s *Spec) { e := *s.Encode; e.HWDecode = true; s.Encode = &e },
		"burnt subs":  func(s *Spec) { e := *s.Encode; e.BurnSubtitle = &sub; s.Encode = &e },
		"HDR to SDR":  func(s *Spec) { e := *s.Encode; e.ToneMap, e.SoftToneMap = true, true; s.Encode = &e },
		"following":   func(s *Spec) { s.Follow = &Follow{Total: 1} },
		"a part":      func(s *Spec) { s.Part = &Part{N: 1} },
		"copied":      func(s *Spec) { s.Encode = nil },
	} {
		s := base()
		change(&s)
		if s = m.inRun(s); s.KeepUp != nil && s.KeepUp.InRun {
			t.Errorf("%s: marked", name)
		}
	}
	// A spec already marked loses it where the run cannot (a part of the restart).
	marked := m.inRun(base())
	marked.Part = &Part{N: 1}
	if s := m.inRun(marked); s.KeepUp.InRun {
		t.Error("a part kept the mark")
	}
	m.hardware.ResizeInRun = false
	if s := m.inRun(base()); s.KeepUp.InRun {
		t.Error("marked without the ability")
	}
}

// With the whole chain given at each change (patch 0103), HDR mapped to SDR
// is lowered within the run too, and every marked run gives its chain.
func TestInRunTakesTonesWithTheGraph(t *testing.T) {
	m := &Manager{hardware: Hardware{ResizeInRun: true, ResizeGraph: true}}
	s := keepUpSpec(ladder)
	e := *s.Encode
	e.ToneMap, e.SoftToneMap = true, true
	s.Encode = &e
	if s = m.inRun(s); !s.KeepUp.InRun || !s.KeepUp.Graph {
		t.Fatalf("HDR to SDR: %+v", *s.KeepUp)
	}
	if s := m.inRun(keepUpSpec(ladder)); !s.KeepUp.Graph {
		t.Fatal("SDR without its graph")
	}
	m.hardware.ResizeGraph = false
	if s = m.inRun(s); s.KeepUp.InRun || s.KeepUp.Graph {
		t.Fatal("tones in the run without the graph")
	}
}
