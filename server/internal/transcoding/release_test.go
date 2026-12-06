package transcoding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// cardPace is paceEngine on a card that holds places conversions at once.
type cardPace struct {
	*paceEngine
	places int
}

func (e cardPace) Hardware(context.Context) Hardware {
	return Hardware{Name: "card", MaxEncodes: e.places}
}

// releaseManager: a manager on such a card, its conversions released at lead
// ahead of their players.
func releaseManager(t *testing.T, places int, speed float64, lead time.Duration) (*Manager, *paceEngine) {
	t.Helper()
	saved := releaseAhead
	releaseAhead = lead
	t.Cleanup(func() { releaseAhead = saved })
	e := &paceEngine{speeds: map[int]float64{1080: speed}}
	m, err := NewManager(cardPace{e, places}, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	// After Shutdown, before the folder goes: the fake runs' writers tick every 5 ms.
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond) })
	t.Cleanup(m.Shutdown)
	return m, e
}

func cardSpec() Spec {
	return Spec{VideoIndex: 0, AudioIndex: -1, Encode: &VideoEncode{Width: 1920, Height: 1080, Bitrate: 8e6, HWDecode: true}}
}

func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal(what)
}

func (e *paceEngine) run(i int) *paceRun {
	e.mu.Lock()
	defer e.mu.Unlock()
	if i >= len(e.runs) {
		return nil
	}
	return e.runs[i]
}

func (e *paceEngine) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.runs)
}

// Far ahead of a player in pause, a conversion stops and gives its place back,
// its playlist not over; others take the card's places, up to half as many
// again as it has. When the player comes near, it goes on where it stopped,
// across a discontinuity, its segments numbered on.
func TestReleaseAheadGivesThePlaceBackAndGoesOn(t *testing.T) {
	m, e := releaseManager(t, 2, 20, 2*time.Second)
	a := id.New()
	if err := m.Start(context.Background(), a, cardSpec()); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	first := e.run(0)
	until(t, "not stopped ahead", func() bool { in, _ := m.Info(a); return first.stopped.Load() && in.Produced > 0 && in.Speed == 0 })
	in, _ := m.Info(a)
	// Where its last whole segment ends: the writer lists segments a little behind.
	if in.Ended || in.Failed || in.Produced < time.Second || in.Produced%segEvery != 0 {
		t.Fatalf("stopped ahead: %+v", in)
	}
	p, ok := m.File(a, PlaylistName)
	if !ok {
		t.Fatal("no playlist")
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "#EXT-X-ENDLIST") {
		t.Fatalf("the playlist ends:\n%s", b)
	}

	// Its place is free: two more on a card of two, then no more (1.5 × 2).
	for range 2 {
		if err := m.Start(context.Background(), id.New(), cardSpec()); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Start(context.Background(), id.New(), cardSpec()); !errors.Is(err, ErrBusy) {
		t.Fatalf("a fourth on a card of two: %v", err)
	}

	// The player comes near: it goes on where it stopped.
	m.Report(a, in.Produced-300*time.Millisecond, true)
	until(t, "not started again", func() bool {
		for i := 0; i < e.count(); i++ {
			if r := e.run(i); r.spec.Part != nil {
				return true
			}
		}
		return false
	})
	var next Spec
	for i := 0; i < e.count(); i++ {
		if r := e.run(i); r.spec.Part != nil {
			next = r.spec
		}
	}
	if next.Seek != in.Produced || next.Part.N != 1 || time.Duration(next.Part.FirstSegment)*segEvery != next.Seek {
		t.Fatalf("next part: seek %v (stopped at %v), %+v", next.Seek, in.Produced, next.Part)
	}
	until(t, "the new part not in the playlist", func() bool {
		p, _ := m.File(a, PlaylistName)
		b, _ := os.ReadFile(p)
		return strings.Contains(string(b), `URI="init1.mp4"`)
	})
	p, _ = m.File(a, PlaylistName)
	b, _ := os.ReadFile(p)
	pl := string(b)
	if strings.Count(pl, "#EXT-X-DISCONTINUITY") != 1 {
		t.Fatalf("playlist:\n%s", pl)
	}
	seen := map[string]bool{}
	for _, l := range strings.Split(pl, "\n") {
		if strings.HasPrefix(l, "seg") {
			if seen[l] {
				t.Fatalf("%s twice:\n%s", l, pl)
			}
			seen[l] = true
		}
	}
}

// The card full, a conversion far enough ahead lends its place at once to a
// new playback rather than that one being refused; one not far enough does not.
func TestReleaseAheadLendsItsPlace(t *testing.T) {
	m, e := releaseManager(t, 1, 1.2, 4*time.Second)
	a := id.New()
	if err := m.Start(context.Background(), a, cardSpec()); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	// 1 s ahead: under 70 % of the lead, it keeps its place.
	until(t, "no progress", func() bool { in, _ := m.Info(a); return in.Produced >= time.Second })
	if err := m.Start(context.Background(), id.New(), cardSpec()); !errors.Is(err, ErrBusy) {
		t.Fatalf("lent too soon: %v", err)
	}
	// Past 2.8 s and short of 4 s: it lends it.
	until(t, "no progress", func() bool { in, _ := m.Info(a); return in.Produced >= 3*time.Second })
	if err := m.Start(context.Background(), id.New(), cardSpec()); err != nil {
		t.Fatalf("not lent: %v", err)
	}
	if !e.run(0).stopped.Load() {
		t.Fatal("the lender still runs beside the new one")
	}
	if in, _ := m.Info(a); in.Ended || in.Failed {
		t.Fatalf("the lender: %+v", in)
	}
}

// A conversion whose process is over holds no place on the card.
func TestAnEndedRunHoldsNoPlace(t *testing.T) {
	m, e := releaseManager(t, 1, 1, time.Hour)
	if err := m.Start(context.Background(), id.New(), cardSpec()); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), id.New(), cardSpec()); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second on a card of one: %v", err)
	}
	e.run(0).Stop() // the film's end
	if err := m.Start(context.Background(), id.New(), cardSpec()); err != nil {
		t.Fatalf("after the first ended: %v", err)
	}
}

// The administrator's lead is kept within its bounds.
func TestSetReleaseAheadBounds(t *testing.T) {
	m, _ := releaseManager(t, 1, 1, 10*time.Minute)
	for _, c := range []struct{ set, want time.Duration }{
		{time.Minute, MinReleaseAhead}, {5 * time.Minute, 5 * time.Minute}, {time.Hour, MaxReleaseAhead},
	} {
		m.SetReleaseAhead(c.set)
		if got := m.ReleaseAhead(); got != c.want {
			t.Fatalf("set %v: %v", c.set, got)
		}
	}
	if m.reclaimAt() != 12*time.Minute || m.preemptAt() != 21*time.Minute {
		t.Fatalf("at 30 min: reclaim %v, lend %v", m.reclaimAt(), m.preemptAt())
	}
}

// stillRun: a run that has made pos at speed, and goes on no further.
type stillRun struct {
	pos   time.Duration
	speed float64
	done  chan struct{}
}

func (r stillRun) Done() <-chan struct{}   { return r.done }
func (r stillRun) Err() error              { return nil }
func (r stillRun) Stop()                   {}
func (r stillRun) Position() time.Duration { return r.pos }
func (r stillRun) Speed() float64          { return r.speed }
func (r stillRun) Offset() time.Duration   { return 0 }

// The lightest of those far enough ahead lends its place, whatever the lead
// chosen; at alike speeds, the one furthest ahead; under lendLead, none.
func TestTheLightestLends(t *testing.T) {
	m, _ := releaseManager(t, 8, 1, 10*time.Minute)
	// Before Shutdown, which would wait for these runs to end.
	t.Cleanup(func() {
		m.mu.Lock()
		clear(m.sessions)
		m.mu.Unlock()
	})
	run := func(ahead time.Duration, speed float64) *entry {
		e := &entry{encode: true, releasable: true, shown: true, clientKnown: true, clientStill: true,
			run: stillRun{pos: ahead, speed: speed, done: make(chan struct{})}}
		m.mu.Lock()
		m.sessions[id.New()] = e
		m.mu.Unlock()
		return e
	}
	heavy := run(9*time.Minute, 1.6) // 4K HEVC 10-bit, furthest ahead
	light := run(2*time.Minute, 4.2) // 1080p H.264
	alike := run(3*time.Minute, 4.0) // as light, further ahead
	near := run(80*time.Second, 9)   // lightest, under lendLead
	pick := func() *entry {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.lender(nil, "")
	}
	if got := pick(); got != alike {
		t.Fatalf("first: %+v", got)
	}
	if got := pick(); got != light {
		t.Fatalf("second: %+v", got)
	}
	if got := pick(); got != heavy {
		t.Fatalf("third: %+v", got)
	}
	if got := pick(); got != nil {
		t.Fatalf("under lendLead: %+v", got)
	}
	if !alike.lent || !alike.parked || near.parked {
		t.Fatal("marks")
	}
}

// cardPlaybacks: a card of eight places whose decoder bounds its playbacks.
type cardPlaybacks struct {
	cardPace
	most int
}

func (e cardPlaybacks) Hardware(context.Context) Hardware {
	return Hardware{Name: "card", MaxEncodes: e.places, MaxPlaybacks: e.most}
}

// Playbacks on the card: parkedShare times its places, or MaxPlaybacks where
// fewer (a GTX 1080's decoder: eleven on eight places).
func TestMaxPlaybacks(t *testing.T) {
	for _, c := range []struct{ most, room int }{{0, 12}, {11, 11}, {20, 12}} {
		e := &paceEngine{speeds: map[int]float64{1080: 1}}
		m, err := NewManager(cardPlaybacks{cardPace{e, 8}, c.most}, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond,
			Free: func(string) (int64, bool) { return 1 << 40, true }})
		if err != nil {
			t.Fatal(err)
		}
		<-m.ready
		m.mu.Lock()
		n := 0
		for !m.tooManyParked() {
			m.sessions[id.New()] = &entry{encode: true, released: true}
			n++
		}
		clear(m.sessions)
		m.mu.Unlock()
		m.Shutdown()
		if n != c.room {
			t.Errorf("MaxPlaybacks %d: %d playbacks, want %d", c.most, n, c.room)
		}
	}
}

// cardPooled: a card whose places decode on it up to decode of them, the
// others on the processor when hybrid conversions are on (DecodePlaces).
type cardPooled struct {
	cardPace
	decode, most int
}

func (e cardPooled) Hardware(context.Context) Hardware {
	return Hardware{Name: "card", MaxEncodes: e.places, DecodePlaces: e.decode, MaxPlaybacks: e.most, HybridDecode: true}
}

func pooledManager(t *testing.T, places, decode, most int, hybrid bool, speed float64, lead time.Duration) (*Manager, *paceEngine) {
	t.Helper()
	saved := releaseAhead
	releaseAhead = lead
	t.Cleanup(func() { releaseAhead = saved })
	e := &paceEngine{speeds: map[int]float64{1080: speed}}
	m, err := NewManager(cardPooled{cardPace{e, places}, decode, most}, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond,
		Hybrid: hybrid, Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond) })
	t.Cleanup(m.Shutdown)
	<-m.ready
	return m, e
}

// In a pooled card, the first places decode on it, the others on the
// processor; none beyond the places, hybrid or not. Hybrid off, all decode on
// the card.
func TestPooledPlaces(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		m, e := pooledManager(t, 4, 2, 0, hybrid, 1, 10*time.Minute)
		for range 4 {
			if err := m.Start(context.Background(), id.New(), cardSpec()); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.Start(context.Background(), id.New(), cardSpec()); !errors.Is(err, ErrBusy) {
			t.Fatalf("hybrid %v, a fifth on four places: %v", hybrid, err)
		}
		for i := range 4 {
			enc := e.run(i).spec.Encode
			want := hybrid && i >= 2
			if enc.Hybrid != want || enc.HWDecode == want {
				t.Errorf("hybrid %v, run %d: hybrid %v, decoded on the card %v", hybrid, i, enc.Hybrid, enc.HWDecode)
			}
		}
	}
}

// A hybrid run in a pooled card gives its place back far ahead like any, and
// takes one again decoded where there is room then: on the card here.
func TestPooledHybridReleasedAndBack(t *testing.T) {
	m, e := pooledManager(t, 2, 1, 0, true, 20, 2*time.Second)
	a, b := id.New(), id.New()
	for _, s := range []id.ID{a, b} {
		if err := m.Start(context.Background(), s, cardSpec()); err != nil {
			t.Fatal(err)
		}
		m.Report(s, 0, false)
	}
	hyb := e.run(1)
	if !hyb.spec.Encode.Hybrid {
		t.Fatalf("the second: %+v", hyb.spec.Encode)
	}
	until(t, "the hybrid not stopped ahead", func() bool { in, _ := m.Info(b); return hyb.stopped.Load() && in.Produced > 0 })
	until(t, "the first not stopped ahead", func() bool { return e.run(0).stopped.Load() })
	in, _ := m.Info(b)
	m.Report(b, in.Produced-300*time.Millisecond, true)
	until(t, "not started again", func() bool {
		for i := 0; i < e.count(); i++ {
			if r := e.run(i); r.spec.Part != nil {
				return true
			}
		}
		return false
	})
	for i := 0; i < e.count(); i++ {
		if r := e.run(i); r.spec.Part != nil && (r.spec.Encode.Hybrid || !r.spec.Encode.HWDecode) {
			t.Fatalf("started again on a free card, still hybrid: %+v", r.spec.Encode)
		}
	}
}

// Hybrid ones in its places, the card's playbacks are parkedShare times its
// places again; off, MaxPlaybacks.
func TestPooledPlaybacks(t *testing.T) {
	for _, c := range []struct {
		hybrid bool
		room   int
	}{{true, 12}, {false, 11}} {
		m, _ := pooledManager(t, 8, 6, 11, c.hybrid, 1, 10*time.Minute)
		m.mu.Lock()
		n := 0
		for !m.tooManyParked() {
			m.sessions[id.New()] = &entry{encode: true, released: true, hybrid: n%4 == 0}
			n++
		}
		clear(m.sessions)
		m.mu.Unlock()
		if n != c.room {
			t.Errorf("hybrid %v: %d playbacks, want %d", c.hybrid, n, c.room)
		}
	}
}

// Where a place is a share of the video engine's time (the N100), runs keep
// their place to the end: none stops ahead, none lends. Measured there, one
// stopped ahead could not make its lead back once it took a place again.
func TestNoReleaseWhereAPlaceIsEngineTime(t *testing.T) {
	m, _ := releaseManager(t, 2, 20, 2*time.Second)
	<-m.ready
	m.mu.Lock()
	m.costed = true // places are shares of the engine, as on the N100
	m.hardware.EncodeCost = func(Spec) float64 { return 0.25 }
	m.mu.Unlock()
	a := id.New()
	if err := m.Start(context.Background(), a, cardSpec()); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	var releasable bool
	for _, e := range m.sessions {
		releasable = releasable || e.releasable
	}
	m.mu.Unlock()
	if releasable {
		t.Fatal("a run on an engine-time card may stop ahead")
	}
}
