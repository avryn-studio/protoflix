package transcoding

import (
	"context"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// retryFast shrinks the wait between two tries of a part.
func retryFast(t *testing.T) {
	t.Helper()
	a, h := partRetryAfter, partHealthy
	partRetryAfter, partHealthy = 20*time.Millisecond, time.Minute
	t.Cleanup(func() { partRetryAfter, partHealthy = a, h })
}

// stoppedAhead starts a conversion on the RTX and waits for it to stop
// ahead: it returns its session and where it stopped.
func stoppedAhead(t *testing.T, m *Manager, e *paceEngine) (id.ID, time.Duration) {
	t.Helper()
	a := id.New()
	if _, err := m.StartFirst(context.Background(), a, []Spec{pooledSpec("rtx", 1080), pooledSpec("igpu", 1080)}); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	first := e.run(0)
	until(t, "not stopped ahead", func() bool { in, _ := m.Info(a); return first.stopped.Load() && in.Produced > 0 && in.Speed == 0 })
	in, _ := m.Info(a)
	return a, in.Produced
}

// A part that cannot start (FFmpeg out of threads, 2026-12-06) is tried
// again: the playback goes on where it stopped, not ended mid-film.
func TestPartTriesAgain(t *testing.T) {
	retryFast(t)
	m, e := poolManager(t, 1, 1, map[int]float64{1080: 20}, 2*time.Second)
	a, cut := stoppedAhead(t, m, e)
	e.fail(1)
	m.Report(a, cut-300*time.Millisecond, true)
	until(t, "not started again", func() bool { return len(e.parts()) > 0 })
	if n := e.failures(); n != 1 {
		t.Fatalf("failed starts: %d", n)
	}
	next := e.parts()[0]
	if next.Seek != cut || next.Part.N != 1 || time.Duration(next.Part.FirstSegment)*segEvery != cut {
		t.Fatalf("next part: seek %v (stopped at %v), %+v", next.Seek, cut, next.Part)
	}
	if in, _ := m.Info(a); in.Ended || in.Failed {
		t.Fatalf("info: %+v", in)
	}
}

// After maxPartTries in a row, the playback ends where it stopped, failed.
func TestPartGivesUp(t *testing.T) {
	retryFast(t)
	m, e := poolManager(t, 1, 1, map[int]float64{1080: 20}, 2*time.Second)
	a, cut := stoppedAhead(t, m, e)
	e.fail(-1)
	m.Report(a, cut-300*time.Millisecond, true)
	until(t, "not given up", func() bool { in, _ := m.Info(a); return in.Ended && in.Failed })
	if n := e.failures(); n != maxPartTries {
		t.Fatalf("failed starts: %d, want %d", n, maxPartTries)
	}
	if len(e.parts()) != 0 {
		t.Fatalf("parts: %+v", e.parts())
	}
	// Its place went back: another takes it.
	if _, err := m.StartFirst(context.Background(), id.New(), []Spec{pooledSpec("rtx", 1080)}); err == nil {
		t.Fatal("started while every start fails")
	}
	e.fail(0)
	if i, err := m.StartFirst(context.Background(), id.New(), []Spec{pooledSpec("rtx", 1080)}); err != nil || i != 0 {
		t.Fatalf("the place not given back: %d %v", i, err)
	}
}

// A run that dies on its own keeps its segments and starts again from the
// next one, nearer its player.
func TestPartDiedStartsAgain(t *testing.T) {
	retryFast(t)
	m, e := poolManager(t, 1, 1, map[int]float64{1080: 1}, time.Hour)
	a := id.New()
	if _, err := m.StartFirst(context.Background(), a, []Spec{pooledSpec("rtx", 1080), pooledSpec("igpu", 1080)}); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	first := e.run(0)
	until(t, "no segment", func() bool { return first.Position() > 3*segEvery })
	first.die(errors.New("pthread_create() failed: Resource temporarily unavailable"))
	until(t, "not stopped", func() bool { in, _ := m.Info(a); return in.Speed == 0 && in.Produced > 0 })
	in, _ := m.Info(a)
	if in.Ended || in.Failed {
		t.Fatalf("ended: %+v", in)
	}
	cut := in.Produced
	until(t, "not started again", func() bool { return len(e.parts()) > 0 })
	next := e.parts()[0]
	if next.Seek != cut || next.Part.N != 1 || time.Duration(next.Part.FirstSegment)*segEvery != cut {
		t.Fatalf("next part: seek %v (stopped at %v), %+v", next.Seek, cut, next.Part)
	}
}

// A card whose conversions keep only real time while it is full serves its
// places, not half as many again: the next playback it alone does is refused.
// Before any measure, and on a fast card, 1.5 times its places.
func TestPooledShareFollowsSpeed(t *testing.T) {
	s := speedSettle
	speedSettle = 30 * time.Millisecond
	t.Cleanup(func() { speedSettle = s })
	m, _ := poolManager(t, 2, 1, map[int]float64{1080: 1}, time.Hour)
	m.mu.Lock()
	before := m.shareLocked("rtx")
	m.mu.Unlock()
	if before != parkedShare {
		t.Fatalf("share before a measure: %v", before)
	}
	for i := 0; i < 2; i++ {
		a := id.New()
		if _, err := m.StartFirst(context.Background(), a, []Spec{pooledSpec("rtx", 1080)}); err != nil {
			t.Fatal(err)
		}
		m.Report(a, 0, false)
	}
	until(t, "no speed measured", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		_, ok := m.fullSpeed["rtx"]
		return ok
	})
	m.mu.Lock()
	sh, igpu := m.shareLocked("rtx"), m.shareLocked("igpu")
	m.mu.Unlock()
	if sh != 1 || igpu != parkedShare {
		t.Fatalf("shares: rtx %v, igpu %v", sh, igpu)
	}
	if _, err := m.StartFirst(context.Background(), id.New(), []Spec{pooledSpec("rtx", 1080)}); err == nil {
		t.Fatal("a third on a card that keeps real time with two")
	}
}
