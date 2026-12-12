package transcoding

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

func shortPace(t *testing.T) {
	shortKeepUp(t)
	s, u := paceSettle, paceSure
	paceSettle, paceSure = 50*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { paceSettle, paceSure = s, u })
}

func paceManager(t *testing.T, e *paceEngine, max int) *Manager {
	t.Helper()
	shortPace(t)
	m, err := NewManager(e, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 20 * time.Millisecond, MaxEncodes: max,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return m
}

// A conversion measured under real time while it works: the card takes no
// one more, though its count has room; at speed, it does.
func TestASlowConversionClosesItsChain(t *testing.T) {
	for _, c := range []struct {
		speed float64
		want  error
	}{{0.8, ErrBusy}, {1.4, nil}} {
		// Each with its own test: the first manager stops before the second
		// one shrinks the times again.
		t.Run(fmt.Sprintf("%.1f", c.speed), func(t *testing.T) {
			e := &paceEngine{speeds: map[int]float64{1080: c.speed}}
			m := paceManager(t, e, 3)
			if err := m.Start(context.Background(), id.New(), keepUpSpec(nil)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(800 * time.Millisecond)
			if err := m.Start(context.Background(), id.New(), keepUpSpec(nil)); err != c.want {
				t.Errorf("beside one at %.1f×: %v", c.speed, err)
			}
		})
	}
}

// A conversion reading a file still arriving (Follow) waits for the file,
// not for its chain: it closes nothing.
func TestAFollowingConversionClosesNothing(t *testing.T) {
	e := &paceEngine{speeds: map[int]float64{1080: 0.8}}
	m := paceManager(t, e, 3)
	s := keepUpSpec(nil)
	s.Follow = &Follow{}
	if err := m.Start(context.Background(), id.New(), s); err != nil {
		t.Fatal(err)
	}
	time.Sleep(800 * time.Millisecond)
	if err := m.Start(context.Background(), id.New(), keepUpSpec(nil)); err != nil {
		t.Errorf("beside a download: %v", err)
	}
}
