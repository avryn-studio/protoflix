package transcoding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// haltedEngine makes one segment, then nothing more, without ending. The first
// dead runs die at once, before any output.
type haltedEngine struct {
	dead int
	hw   Hardware
}

func (e *haltedEngine) SelfTest(context.Context) error    { return nil }
func (e *haltedEngine) Hardware(context.Context) Hardware { return e.hw }
func (e *haltedEngine) Start(_ context.Context, s Spec, dir string) (Run, error) {
	r := &haltedRun{done: make(chan struct{})}
	if e.dead > 0 {
		e.dead--
		r.err = errors.New("the card is lost")
		close(r.done)
		return r, nil
	}
	for n, b := range map[string]string{"init.mp4": "i", "seg0.m4s": "s",
		PlaylistName: "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\nseg0.m4s\n"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o600); err != nil {
			return nil, err
		}
	}
	return r, nil
}

type haltedRun struct {
	once sync.Once
	done chan struct{}
	err  error
}

func (r *haltedRun) Done() <-chan struct{}   { return r.done }
func (r *haltedRun) Err() error              { return r.err }
func (r *haltedRun) Offset() time.Duration   { return 0 }
func (r *haltedRun) Position() time.Duration { return 4 * time.Second }
func (r *haltedRun) Speed() float64          { return 1 }
func (r *haltedRun) Stop() {
	if r.err == nil {
		r.once.Do(func() { close(r.done) })
	}
}

func haltedManager(t *testing.T, e *haltedEngine, stall time.Duration) *Manager {
	t.Helper()
	m, err := NewManager(e, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond, StallAfter: stall,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return m
}

// A conversion stopped because it makes nothing more was interrupted: it is
// failed, never a film made to its end, or the player would stop there for good.
func TestAStalledRunIsNotComplete(t *testing.T) {
	m := haltedManager(t, &haltedEngine{}, 100*time.Millisecond)
	sid := id.New()
	if err := m.Start(context.Background(), sid, Spec{VideoIndex: 0, AudioIndex: -1}); err != nil {
		t.Fatal(err)
	}
	until(t, "never stopped", func() bool { in, _ := m.Info(sid); return in.Ended })
	if in, _ := m.Info(sid); !in.Failed {
		t.Fatalf("info: %+v", in)
	}
}

// A film followed while it downloads waits for a paused download, far longer
// than another stalls, but not for good: its place goes back in the end.
func TestAFollowedRunWaitsForItsDownload(t *testing.T) {
	saved := followStallAfter
	followStallAfter = 800 * time.Millisecond
	t.Cleanup(func() { followStallAfter = saved })
	m := haltedManager(t, &haltedEngine{}, 100*time.Millisecond)
	local, linked := id.New(), id.New()
	began := time.Now()
	if err := m.Start(context.Background(), local, Spec{VideoIndex: 0, AudioIndex: -1, Follow: &Follow{}}); err != nil {
		t.Fatal(err)
	}
	// A linked server's file is whole: it stalls as any other.
	if err := m.Start(context.Background(), linked, Spec{VideoIndex: 0, AudioIndex: -1, Follow: &Follow{}, Remote: &RemoteFile{}}); err != nil {
		t.Fatal(err)
	}
	until(t, "a linked file's never stopped", func() bool { in, _ := m.Info(linked); return in.Ended && in.Failed })
	until(t, "never stopped", func() bool { in, _ := m.Info(local); return in.Ended && in.Failed })
	if d := time.Since(began); d < followStallAfter {
		t.Fatalf("stopped after %v", d)
	}
}

// The card's run dies before its first output and the processor takes over:
// the session is not left marked failed by the first one.
func TestAFallbackIsNotMarkedFailed(t *testing.T) {
	m := haltedManager(t, &haltedEngine{dead: 1, hw: Hardware{Name: "card", MaxEncodes: 2}}, time.Minute)
	sid := id.New()
	spec := cardSpec()
	spec.Encode.Hardware = "card"
	if err := m.Start(context.Background(), sid, spec); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	in, _ := m.Info(sid)
	if !in.SoftwareFallback || in.Ended || in.Failed {
		t.Fatalf("info: %+v", in)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.sessions[sid]; e.failed || e.parked {
		t.Fatalf("failed %v, parked %v", e.failed, e.parked)
	}
}
