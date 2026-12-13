package yield

import (
	"context"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

// home is a server with one line shared by a film and a download, and a player
// that holds at most 40 s ahead.
type home struct {
	t             *testing.T
	ck            *clock
	c             *Controller
	film          id.ID
	remote        bool
	line          float64 // bytes a second both ways take from
	need          float64 // the film's, bytes a second
	source        float64 // the most the download can bring
	own           float64 // the player's own line, 0: no bound
	buffer, pos   float64 // seconds
	stalled       float64
	downloaded    float64
	lastBeat      time.Time
	playing, mute bool
}

func newHome(t *testing.T, line, need, source float64) *home {
	h := &home{t: t, ck: &clock{time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)}, film: id.New(), remote: true, line: line, need: need, source: source}
	h.c = New(Options{Now: h.ck.now})
	return h
}

func (h *home) play() {
	h.playing, h.buffer, h.pos = true, 0, 0
	h.c.Begin(Watch{ID: h.film, Remote: h.remote})
	h.lastBeat = h.ck.at
}

// run lets seconds go by, and returns the download's mean rate.
func (h *home) run(seconds int) float64 {
	before := h.downloaded
	for range seconds {
		h.ck.at = h.ck.at.Add(time.Second)
		down := h.source
		if r := float64(h.c.Down().Rate()); r > 0 {
			down = min(down, r)
		}
		if h.playing {
			want := h.line
			if h.buffer >= 40 {
				want = h.need
			}
			if h.own > 0 {
				want = min(want, h.own)
			}
			// A greedy download, with more connections, takes its part first.
			down = min(down, h.line*0.95)
			got := min(want, h.line-down)
			h.buffer += got / h.need
			if h.buffer >= 1 {
				h.buffer--
				h.pos++
			} else if h.pos > 5 {
				h.stalled++
			}
			if !h.mute && (h.ck.at.Sub(h.lastBeat) >= 10*time.Second || h.buffer < 1) {
				state := "playing"
				if h.buffer < 1 {
					state = "buffering"
				}
				h.lastBeat = h.ck.at
				h.c.Beat(Beat{ID: h.film, Remote: h.remote, Position: time.Duration(h.pos) * time.Second, Duration: 2 * time.Hour, State: state,
					BufferMs: int64(h.buffer * 1000), ThroughputBps: int64(got * 8), NeedBps: int64(h.need * 8)})
			}
		}
		h.downloaded += down
		h.c.Down().Moved(int64(down))
		h.c.Tick()
	}
	return (h.downloaded - before) / float64(seconds)
}

const mo = 1 << 20

func TestDownloadTakesWhatTheFilmLeaves(t *testing.T) {
	h := newHome(t, 12*mo, 4*mo, 100*mo)
	h.source = 12 * mo
	if full := h.run(30); full < 11*mo {
		t.Fatalf("nobody watches: %.1f Mo/s, all of it wanted", full/mo)
	}
	h.play()
	h.run(60)
	later := h.run(600)
	if h.stalled > 0 {
		t.Errorf("the film waited %v s", h.stalled)
	}
	// 8 Mo/s are left: most of it must be used, not a fixed crumb.
	if later < 5.5*mo || later > 8.1*mo {
		t.Errorf("beside the film: %.1f Mo/s, wanted between 5.5 and 8", later/mo)
	}
	h.playing = false
	h.c.End(h.film)
	if r := h.c.Down().Rate(); r != 0 {
		t.Errorf("the film is over, the lane still leaves %d", r)
	}
}

func TestWithoutTheRuleTheFilmWaits(t *testing.T) { // what the simulation shows without it
	h := newHome(t, 12*mo, 4*mo, 12*mo)
	h.c.SetOn(false)
	h.run(30)
	h.play()
	h.run(120)
	if h.stalled == 0 {
		t.Error("the simulated film never waits: the other test proves nothing")
	}
}

func TestWideLineIsGivenBack(t *testing.T) {
	h := newHome(t, 110*mo, 4*mo, 80*mo)
	h.run(30)
	h.play()
	h.run(120)
	if got := h.run(60); got < 70*mo {
		t.Errorf("room for both, the download only gets %.1f Mo/s", got/mo)
	}
	if h.stalled > 0 {
		t.Errorf("the film waited %v s", h.stalled)
	}
}

func TestAtHomeNothingSlowsUntilTheFilmSuffers(t *testing.T) {
	h := newHome(t, 110*mo, 4*mo, 80*mo)
	h.remote = false
	h.run(30)
	h.play()
	h.run(60)
	if r := h.c.Down().Rate(); r != 0 {
		t.Errorf("a film at home that is well slowed the download to %d", r)
	}
	h.line = 20 * mo // the disk is taken by something else
	h.run(60)
	if r := h.c.Down().Rate(); r == 0 {
		t.Error("the film suffered, nothing slowed")
	}
}

func TestViewerOnASlowLineDoesNotStarveDownloads(t *testing.T) {
	h := newHome(t, 100*mo, 4*mo, 40*mo)
	h.own = 2 * mo // the viewer's own line is too slow, whatever is done here
	h.run(30)
	h.play()
	h.run(600)
	if got := h.run(60); got < 5*mo {
		t.Errorf("the film's trouble is elsewhere, the download stays at %.2f Mo/s", got/mo)
	}
}

func TestGoneAndPaused(t *testing.T) {
	h := newHome(t, 100*mo, 4*mo, 40*mo)
	h.run(10)
	h.play()
	h.mute = true // gone without a word
	h.run(30)
	if h.c.Down().Rate() == 0 {
		t.Error("open 30 s after the last word")
	}
	h.run(20)
	if r := h.c.Down().Rate(); r != 0 {
		t.Errorf("50 s without a word, still %d", r)
	}

	h = newHome(t, 100*mo, 4*mo, 40*mo)
	h.play()
	h.playing = false
	for range 8 { // paused, its player still speaks
		h.ck.at = h.ck.at.Add(10 * time.Second)
		h.c.Beat(Beat{ID: h.film, Remote: true, State: "paused", BufferMs: 20_000})
		h.c.Tick()
	}
	if r := h.c.Down().Rate(); r != 0 {
		t.Errorf("80 s of pause, still %d", r)
	}
	h.c.Beat(Beat{ID: h.film, Remote: true, State: "playing", BufferMs: 20_000})
	h.c.Beat(Beat{ID: h.film, Remote: true, State: "buffering", BufferMs: 0}) // in the grace of the resume
	if r := h.c.Down().Rate(); r != 0 {
		t.Errorf("a resume that has what it needs slowed to %d", r)
	}
}

func TestHeavyTasks(t *testing.T) {
	h := newHome(t, 100*mo, 4*mo, 0)
	h.remote = false
	lead, speed := time.Minute, 3.0
	busy, total, load := 0.0, 0.0, 0.3
	h.c.cpu = func() (float64, float64, bool) { total++; busy += load; return busy, total, true }
	h.c.SetConversion(func(id.ID) (Conversion, bool) {
		return Conversion{Produced: time.Duration(h.pos)*time.Second + lead, Speed: speed}, true
	})
	g := h.c.Heavy()
	h.run(5)
	if !g.Open() {
		t.Fatal("closed while nobody watches")
	}
	h.playing = true
	h.c.Begin(Watch{ID: h.film, Converts: true})
	if g.Open() {
		t.Error("open while a conversion starts")
	}
	h.run(40)
	if !g.Open() {
		t.Error("a conversion three times as fast as the film, the processor at 30 %: the tasks should go on")
	}
	leave := g.Enter()
	lead, speed = 10*time.Second, 0.9 // they cost it its lead
	h.run(5)
	if g.Open() {
		t.Error("the conversion falls behind, the tasks go on")
	}
	leave()
	lead, speed, load = time.Minute, 3, 0.97
	h.run(60)
	if !g.Open() {
		t.Error("room again, still closed: a conversion takes all the processor it finds, that proves nothing")
	}

	// A player that says nothing of what it holds: the processor decides.
	mute := id.New()
	beat := func() {
		for range 6 {
			h.ck.at = h.ck.at.Add(10 * time.Second)
			h.c.Beat(Beat{ID: mute, State: "playing", Position: h.ck.at.Sub(h.lastBeat)})
			h.c.Tick()
		}
	}
	h.c.End(h.film)
	h.playing = false
	h.c.Begin(Watch{ID: mute, Converts: true})
	h.c.SetConversion(nil)
	h.lastBeat = h.ck.at
	for range 6 { // the load is smoothed
		h.c.Tick()
	}
	beat()
	if g.Open() {
		t.Error("open with the processor at 97 % without them, and nothing known of the player")
	}
	load = 0.3
	beat()
	if !g.Open() {
		t.Error("the processor is free, still closed")
	}
}

func TestSparesTheFilmThatArrives(t *testing.T) {
	c := New(Options{})
	d := id.New()
	s := id.New()
	c.Begin(Watch{ID: s, Remote: true, Arriving: d})
	if !c.Spares(d) || c.Spares(id.New()) || c.Spares(id.ID{}) {
		t.Error("the download that brings the film watched, and only it, runs free")
	}
	c.End(s)
	if c.Spares(d) {
		t.Error("nobody watches it any more")
	}
}

func TestLaneHoldsItsRateAndLetsGo(t *testing.T) {
	l := newLane("down", time.Now)
	l.mu.Lock()
	l.set(1 << 20)
	l.mu.Unlock()
	ctx := context.Background()
	start := time.Now()
	for range 8 { // 512 KiB at 1 Mio/s
		if err := l.Wait(ctx, 64<<10); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 300*time.Millisecond || d > 2*time.Second {
		t.Errorf("512 KiB at 1 Mio/s took %v", d)
	}
	if !l.Slowing() {
		t.Error("it holds someone, and does not say so")
	}
	_ = l.Wait(ctx, 64<<20) // a minute's debt
	done := make(chan error, 1)
	go func() { done <- l.Wait(ctx, 1) }()
	time.Sleep(20 * time.Millisecond)
	l.open()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("still held once open")
	}
	var none *Lane
	if err := none.Wait(ctx, 1); err != nil || none.Rate() != 0 || none.Slowing() {
		t.Error("no lane holds nothing")
	}
}

func TestTimeoutStopsWhileHeld(t *testing.T) {
	g := newGate()
	g.set(false)
	ctx, cancel := Timeout(context.Background(), 60*time.Millisecond, Held(WithGate(context.Background(), g)))
	defer cancel()
	time.Sleep(200 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("late while it was held")
	}
	g.set(true)
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("never late")
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Errorf("late says %v", ctx.Err())
	}
}

func TestWaitAtTheGate(t *testing.T) {
	g := newGate()
	ctx := WithGate(context.Background(), g)
	if err := Wait(ctx, 0); err != nil {
		t.Fatal(err)
	}
	g.set(false)
	if err := Wait(ctx, 10*time.Millisecond); err != nil {
		t.Errorf("bounded wait: %v", err)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := Wait(stopped, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	if err := Wait(context.Background(), 0); err != nil {
		t.Errorf("no gate: %v", err)
	}
}

// A line at rest for hours is still known: a player that says nothing of what
// it holds does not keep the downloads at the floor for as long as it plays.
func TestAQuietNightDoesNotHoldDownloadsBack(t *testing.T) {
	for _, light := range []bool{false, true} {
		h := newHome(t, 100*mo, mo/10, 40*mo)
		if !light { // music needs no past measure
			h.run(30)
		}
		h.source = 0
		h.run(3 * 3600)
		h.mute, h.source = true, 40*mo
		h.play()
		h.c.viewers[h.film].Light = light
		for range 60 {
			h.run(10)
			h.c.Beat(Beat{ID: h.film, Remote: true, Light: light, Position: time.Duration(h.pos) * time.Second, State: "playing", BufferMs: -1})
		}
		if got := h.run(5); got < 15*mo {
			t.Errorf("light %v: %.1f Mo/s after ten minutes", light, got/mo)
		}
	}
}
