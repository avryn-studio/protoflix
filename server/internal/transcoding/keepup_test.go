package transcoding

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

func TestSpeedMeterSlidingWindow(t *testing.T) {
	var m speedMeter
	t0 := time.Unix(1000, 0)
	if s, span := m.speed(); s != 0 || span != 0 {
		t.Fatalf("empty: %v %v", s, span)
	}
	// 0.5× for 30 s, then 2× for 20 s: the window sees the 2× only.
	for i := 0; i <= 30; i += 5 {
		m.add(t0.Add(time.Duration(i)*time.Second), time.Duration(i)*time.Second/2)
	}
	if s, span := m.speed(); span < keepUpWindow || s < 0.49 || s > 0.51 {
		t.Fatalf("first stretch: %.2f over %v", s, span)
	}
	for i := 35; i <= 50; i += 5 {
		m.add(t0.Add(time.Duration(i)*time.Second), 15*time.Second+time.Duration(i-30)*2*time.Second)
	}
	if s, span := m.speed(); span != keepUpWindow || s < 1.99 || s > 2.01 {
		t.Fatalf("second stretch: %.2f over %v", s, span)
	}
	// Going back (a new run) starts again.
	m.add(t0.Add(55*time.Second), time.Second)
	if s, span := m.speed(); s != 0 || span != 0 {
		t.Fatalf("after going back: %v %v", s, span)
	}
}

func TestBehindNeedsAMeasureLongEnough(t *testing.T) {
	for _, c := range []struct {
		speed float64
		span  time.Duration
		want  bool
	}{
		{0.5, 5 * time.Second, false}, // too soon to say anything
		{0.5, keepUpQuick, true},      // clearly behind: decided early
		{0.9, keepUpQuick, false},     // a little: wait for more
		{0.9, keepUpSure, true},
		{0.98, 2 * keepUpSure, false}, // noise, it keeps up
		{1.4, keepUpSure, false},
	} {
		if got := behind(c.speed, c.span); got != c.want {
			t.Errorf("behind(%.2f, %v) = %v", c.speed, c.span, got)
		}
	}
}

func TestWorthIt(t *testing.T) {
	for _, c := range []struct {
		speed, forecast float64
		want            bool
	}{
		{0.7, 1.2, true},   // keeps up
		{0.85, 0.97, true}, // Interstellar on Zetta: waits from 18 % to 3 % of the time
		{0.6, 0.68, false}, // the decoder is the wall: 67 % to 47 %, not worth the picture
		{0.9, 0.93, false}, // 11 % to 7.5 %: not half
	} {
		if got := worthIt(c.speed, c.forecast); got != c.want {
			t.Errorf("worthIt(%.2f, %.2f) = %v", c.speed, c.forecast, got)
		}
	}
}

func TestPickRung(t *testing.T) {
	forecast := []Rung{{1920, 1080, 8e6, 1}, {1280, 720, 4e6, 0.55}, {960, 540, 2e6, 0.4}}
	unknown := []Rung{{1920, 1080, 8e6, 0}, {1280, 720, 4e6, 0}, {960, 540, 2e6, 0}}
	for _, c := range []struct {
		name     string
		rungs    []Rung
		from     int
		measured float64
		want     int
	}{
		{"720p keeps up", forecast, 0, 0.8, 1},         // 0.8/0.55 = 1.45
		{"720p is not enough", forecast, 0, 0.6, 2},    // 1.09 at 720p, 1.5 at 540p
		{"nothing keeps up", forecast, 0, 0.3, 2},      // the smallest still
		{"from 720p", forecast, 1, 0.9, 2},             // 0.9*0.55/0.4 = 1.24
		{"already the smallest", forecast, 2, 0.5, -1}, // nothing lower
		{"no forecast, small deficit", unknown, 0, 0.9, 1},
		{"no forecast, large deficit", unknown, 0, 0.62, 2},
	} {
		if got := pickRung(c.rungs, c.from, c.measured); got != c.want {
			t.Errorf("%s: rung %d, want %d", c.name, got, c.want)
		}
	}
}

const partZero = `#EXTM3U
#EXT-X-VERSION:7
#EXT-X-TARGETDURATION:2
#EXT-X-MEDIA-SEQUENCE:0
#EXT-X-PLAYLIST-TYPE:EVENT
#EXT-X-INDEPENDENT-SEGMENTS
#EXT-X-MAP:URI="init.mp4"
#EXTINF:1.001000,
seg00000.m4s
#EXTINF:2.002000,
seg00001.m4s
#EXTINF:2.002000,
seg00002.m4s
`

const partOne = `#EXTM3U
#EXT-X-VERSION:7
#EXT-X-TARGETDURATION:3
#EXT-X-MEDIA-SEQUENCE:3
#EXT-X-PLAYLIST-TYPE:EVENT
#EXT-X-INDEPENDENT-SEGMENTS
#EXT-X-MAP:URI="init1.mp4"
#EXTINF:1.001000,
seg00003.m4s
#EXTINF:2.502000,
seg00004.m4s
#EXT-X-ENDLIST
`

func TestJoinPlaylist(t *testing.T) {
	a, b := parsePlaylist([]byte(partZero)), parsePlaylist([]byte(partOne))
	if d := a.duration(); d != 5005*time.Millisecond {
		t.Fatalf("duration %v", d)
	}
	if n := a.lastNumber(); n != 2 {
		t.Fatalf("last %d", n)
	}
	want := `#EXTM3U
#EXT-X-VERSION:7
#EXT-X-TARGETDURATION:3
#EXT-X-MEDIA-SEQUENCE:0
#EXT-X-PLAYLIST-TYPE:EVENT
#EXT-X-INDEPENDENT-SEGMENTS
#EXT-X-MAP:URI="init.mp4"
#EXTINF:1.001000,
seg00000.m4s
#EXTINF:2.002000,
seg00001.m4s
#EXTINF:2.002000,
seg00002.m4s
#EXT-X-DISCONTINUITY
#EXT-X-MAP:URI="init1.mp4"
#EXTINF:1.001000,
seg00003.m4s
#EXTINF:2.502000,
seg00004.m4s
#EXT-X-ENDLIST
`
	if got := string(joinPlaylist([]playlistPart{a, b})); got != want {
		t.Fatalf("joined:\n%s", got)
	}
	// The new part not started yet: the parts kept, not ended.
	if got := string(joinPlaylist([]playlistPart{a, parsePlaylist(nil)})); strings.Contains(got, "DISCONTINUITY") || strings.Contains(got, "ENDLIST") || !strings.HasSuffix(got, "seg00002.m4s\n") {
		t.Fatalf("waiting for the new part:\n%s", got)
	}
}

// paceRun produces media at a speed set by the size it was started at, and
// writes a segment's entry in its playlist every 2 s of media.
type paceRun struct {
	spec    Spec
	dir     string
	speed   float64
	started time.Time
	done    chan struct{}
	stopped atomic.Bool
	once    sync.Once
	// mu: one write at a time; Stop writes what was made, then ends.
	mu      sync.Mutex
	written int
	err     error // set by die
}

func (r *paceRun) Done() <-chan struct{} { return r.done }
func (r *paceRun) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}
func (r *paceRun) Offset() time.Duration { return r.spec.Seek }
func (r *paceRun) Speed() float64        { return r.speed }
func (r *paceRun) Position() time.Duration {
	return time.Duration(float64(time.Since(r.started)) * r.speed)
}

// Stop ends the run with every whole segment made in its playlist, as
// FFmpeg's does: a writer behind under load would leave it short.
func (r *paceRun) Stop() {
	r.once.Do(func() {
		r.mu.Lock()
		r.flush()
		r.stopped.Store(true)
		close(r.done)
		r.mu.Unlock()
	})
}

// die ends the run on its own with err, its whole segments written, as an
// FFmpeg that runs out of threads.
func (r *paceRun) die(err error) {
	r.once.Do(func() {
		r.mu.Lock()
		r.flush()
		r.stopped.Store(true)
		r.err = err
		close(r.done)
		r.mu.Unlock()
	})
}

// segEvery: the media time of a segment in this test's runs.
const segEvery = 200 * time.Millisecond

func (r *paceRun) write() {
	t := time.NewTicker(5 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
		}
		r.mu.Lock()
		if !r.stopped.Load() {
			r.flush()
		}
		r.mu.Unlock()
	}
}

// flush writes the segments made so far and the playlist; under mu.
func (r *paceRun) flush() {
	n, first := 0, 0
	if r.spec.Part != nil {
		n, first = r.spec.Part.N, r.spec.Part.FirstSegment
	}
	segs := int(r.Position() / segEvery)
	if segs == r.written {
		return
	}
	r.written = segs
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXT-X-MAP:URI=%q\n", first, InitPart(n))
	for i := 0; i < segs; i++ {
		fmt.Fprintf(&b, "#EXTINF:%.6f,\nseg%05d.m4s\n", segEvery.Seconds(), first+i)
		_ = os.WriteFile(filepath.Join(r.dir, fmt.Sprintf("seg%05d.m4s", first+i)), []byte("x"), 0o600)
	}
	if segs > 0 {
		_ = writeFileAtomic(filepath.Join(r.dir, PlaylistPart(n)), []byte(b.String()))
	}
}

type paceEngine struct {
	speeds map[int]float64 // by height
	mu     sync.Mutex
	runs   []*paceRun
	// failing: the next starts that fail, -1 all of them.
	failing int
	failed  int
}

// fail makes the next n starts fail (-1: all).
func (e *paceEngine) fail(n int) {
	e.mu.Lock()
	e.failing = n
	e.mu.Unlock()
}

func (e *paceEngine) failures() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.failed
}

func (e *paceEngine) Start(_ context.Context, s Spec, dir string) (Run, error) {
	e.mu.Lock()
	if e.failing != 0 {
		if e.failing > 0 {
			e.failing--
		}
		e.failed++
		e.mu.Unlock()
		return nil, errors.New("pthread_create() failed: Resource temporarily unavailable")
	}
	e.mu.Unlock()
	height := 0
	if s.Encode != nil {
		height = s.Encode.Height
	}
	r := &paceRun{spec: s, dir: dir, speed: e.speeds[height], started: time.Now(), done: make(chan struct{}), written: -1}
	e.mu.Lock()
	e.runs = append(e.runs, r)
	e.mu.Unlock()
	go r.write()
	return r, nil
}
func (e *paceEngine) SelfTest(context.Context) error    { return nil }
func (e *paceEngine) Hardware(context.Context) Hardware { return Hardware{} }

func (e *paceEngine) heights() []int {
	e.mu.Lock()
	defer e.mu.Unlock()
	var h []int
	for _, r := range e.runs {
		h = append(h, r.spec.Encode.Height)
	}
	return h
}

// shortKeepUp shrinks the times of "never pause" for a test.
func shortKeepUp(t *testing.T) {
	w, q, s, st := keepUpWindow, keepUpQuick, keepUpSure, keepUpSettle
	keepUpWindow, keepUpQuick, keepUpSure, keepUpSettle = 400*time.Millisecond, 200*time.Millisecond, 400*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { keepUpWindow, keepUpQuick, keepUpSure, keepUpSettle = w, q, s, st })
}

var ladder = &KeepUp{Rungs: []Rung{{1920, 1080, 8e6, 1}, {1280, 720, 4e6, 0.55}, {960, 540, 2e6, 0.4}}}

func keepUpManager(t *testing.T, e *paceEngine) *Manager {
	t.Helper()
	shortKeepUp(t)
	m, err := NewManager(e, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 20 * time.Millisecond,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	// After Shutdown, before the folder goes: the fake runs' writers tick every 5 ms.
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond) })
	t.Cleanup(m.Shutdown)
	return m
}

func keepUpSpec(ku *KeepUp) Spec {
	return Spec{VideoIndex: 0, AudioIndex: -1, Encode: &VideoEncode{Width: 1920, Height: 1080, Bitrate: 8e6}, KeepUp: ku}
}

// A conversion that keeps up is never touched, the setting on.
func TestKeepUpLeavesAFastRunAlone(t *testing.T) {
	e := &paceEngine{speeds: map[int]float64{1080: 1.3, 720: 2, 540: 3}}
	m := keepUpManager(t, e)
	sid := id.New()
	if err := m.Start(context.Background(), sid, keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if h := e.heights(); len(h) != 1 {
		t.Fatalf("runs at %v", h)
	}
	if in, _ := m.Info(sid); in.LoweredHeight != 0 {
		t.Fatalf("lowered: %+v", in)
	}
}

// The setting off: a slow conversion stays at its size.
func TestKeepUpOffKeepsTheSize(t *testing.T) {
	e := &paceEngine{speeds: map[int]float64{1080: 0.5, 720: 2, 540: 3}}
	m := keepUpManager(t, e)
	if err := m.Start(context.Background(), id.New(), keepUpSpec(nil)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if h := e.heights(); len(h) != 1 {
		t.Fatalf("runs at %v", h)
	}
}

// A slow conversion steps down once, to the size forecast to keep up, and
// stays there: the playlist goes on across a discontinuity.
func TestKeepUpStepsDownOnceAndJoinsThePlaylist(t *testing.T) {
	e := &paceEngine{speeds: map[int]float64{1080: 0.7, 720: 1.4, 540: 2}}
	m := keepUpManager(t, e)
	sid := id.New()
	if err := m.Start(context.Background(), sid, keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(e.heights()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond) // long enough for a second step, were there one
	if h := e.heights(); len(h) != 2 || h[1] != 720 {
		t.Fatalf("runs at %v", h)
	}
	in, _ := m.Info(sid)
	if in.LoweredWidth != 1280 || in.LoweredHeight != 720 || in.Offset != 0 {
		t.Fatalf("info: %+v", in)
	}
	p, ok := m.File(sid, PlaylistName)
	if !ok {
		t.Fatal("no playlist")
	}
	b, _ := os.ReadFile(p)
	pl := string(b)
	if strings.Count(pl, "#EXT-X-DISCONTINUITY") != 1 || !strings.Contains(pl, `URI="init.mp4"`) || !strings.Contains(pl, `URI="init1.mp4"`) {
		t.Fatalf("playlist:\n%s", pl)
	}
	// Numbered on: no segment name twice.
	seen := map[string]bool{}
	for _, l := range strings.Split(pl, "\n") {
		if strings.HasPrefix(l, "seg") {
			if seen[l] {
				t.Fatalf("%s twice:\n%s", l, pl)
			}
			seen[l] = true
		}
	}
	if _, ok := m.File(sid, "init1.mp4"); ok {
		t.Fatal("the fake engine writes no init segment; File found one")
	}
	// The new part starts where the first one's whole segments end.
	e.mu.Lock()
	second := e.runs[1].spec
	e.mu.Unlock()
	if second.Part == nil || second.Part.N != 1 || second.Seek%segEvery != 0 || second.Seek == 0 ||
		time.Duration(second.Part.FirstSegment)*segEvery != second.Seek {
		t.Fatalf("second part: seek %v, %+v", second.Seek, second.Part)
	}

	// A seek keeps the lower size.
	if err := m.Start(context.Background(), sid, func() Spec { s := keepUpSpec(ladder); s.Seek = time.Minute; return s }()); err != nil {
		t.Fatal(err)
	}
	if h := e.heights(); h[len(h)-1] != 720 {
		t.Fatalf("after the seek: %v", h)
	}
	if in, _ := m.Info(sid); in.LoweredHeight != 720 || in.Offset != time.Minute {
		t.Fatalf("info after the seek: %+v", in)
	}
}

// Still behind after a step: one more, to the smallest, and never back up.
func TestKeepUpStepsDownAgainThenStops(t *testing.T) {
	e := &paceEngine{speeds: map[int]float64{1080: 0.7, 720: 0.75, 540: 0.9}}
	m := keepUpManager(t, e)
	sid := id.New()
	if err := m.Start(context.Background(), sid, keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	if h := e.heights(); len(h) != 3 || h[1] != 720 || h[2] != 540 {
		t.Fatalf("runs at %v", h)
	}
	p, _ := m.File(sid, PlaylistName)
	b, _ := os.ReadFile(p)
	if n := strings.Count(string(b), "#EXT-X-DISCONTINUITY"); n != 2 {
		t.Fatalf("%d discontinuities:\n%s", n, b)
	}
}

// A session stopped while its new part starts leaves nothing running.
func TestKeepUpStoppedDuringTheStep(t *testing.T) {
	e := &paceEngine{speeds: map[int]float64{1080: 0.5, 720: 0.01, 540: 0.01}}
	m := keepUpManager(t, e)
	sid := id.New()
	if err := m.Start(context.Background(), sid, keepUpSpec(ladder)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(e.heights()) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	m.Stop(sid)
	time.Sleep(100 * time.Millisecond)
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, r := range e.runs {
		if !r.stopped.Load() {
			t.Fatalf("run %d still running", i)
		}
	}
}

// Decoding is the wall (4K HEVC on a small old processor): no smaller size
// would keep up, so the size is kept rather than given up for nothing.
func TestKeepUpKeepsTheSizeWhenTheDecoderIsTheWall(t *testing.T) {
	e := &paceEngine{speeds: map[int]float64{1080: 0.6, 720: 0.65, 540: 0.68}}
	m := keepUpManager(t, e)
	wall := &KeepUp{Rungs: []Rung{{1920, 1080, 8e6, 1}, {1280, 720, 4e6, 0.92}, {960, 540, 2e6, 0.88}}}
	if err := m.Start(context.Background(), id.New(), keepUpSpec(wall)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if h := e.heights(); len(h) != 1 {
		t.Fatalf("runs at %v", h)
	}
}
