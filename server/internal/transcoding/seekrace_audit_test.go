package transcoding_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

type rrun struct {
	done    chan struct{}
	stopped atomic.Bool
}

func (r *rrun) Done() <-chan struct{}   { return r.done }
func (r *rrun) Err() error              { return nil }
func (r *rrun) Position() time.Duration { return 0 }
func (r *rrun) Speed() float64          { return 1 }
func (r *rrun) Offset() time.Duration   { return 0 }
func (r *rrun) Stop() {
	if r.stopped.CompareAndSwap(false, true) {
		close(r.done)
	}
}

// slowEngine: the call numbered `slow` produces nothing; the others at once.
type slowEngine struct {
	n    atomic.Int32
	slow int32
}

func (e *slowEngine) Start(_ context.Context, _ transcoding.Spec, dir string) (transcoding.Run, error) {
	k := e.n.Add(1)
	if k != e.slow {
		for _, f := range []string{"seg00000.m4s", transcoding.PlaylistName} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
				return nil, err
			}
		}
	}
	return &rrun{done: make(chan struct{})}, nil
}
func (e *slowEngine) SelfTest(context.Context) error                { return nil }
func (e *slowEngine) Hardware(context.Context) transcoding.Hardware { return transcoding.Hardware{} }

// A seek replaced by a newer one removes only its own folder, not the newer run's playlist (audit V1, 11.3).
func TestOverlappingSeeksKeepTheNewestOutput(t *testing.T) {
	lost := 0
	for i := 0; i < 50; i++ {
		dir := t.TempDir()
		eng := &slowEngine{slow: 2}
		m, err := transcoding.NewManager(eng, transcoding.Options{Dir: dir, FirstOutput: 2 * time.Second, WatchEvery: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		sid := id.New()
		spec := transcoding.Spec{VideoIndex: -1, AudioIndex: 0}
		if err := m.Start(context.Background(), sid, spec); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Add(1)
		var errA error
		go func() { defer wg.Done(); errA = m.Start(context.Background(), sid, spec) }() // seek A, slow
		time.Sleep(50 * time.Millisecond)
		errB := m.Start(context.Background(), sid, spec) // seek B
		wg.Wait()
		// Replaced, not broken: and not the code of an administrator's stop, which the player would show.
		if !errors.Is(errA, transcoding.ErrStopped) || transcoding.ErrStopped.Code == playback.ErrStopped.Code {
			t.Fatalf("seek A: %v (%s), want ErrStopped with a code of its own", errA, transcoding.ErrStopped.Code)
		}
		_, ok := m.File(sid, transcoding.PlaylistName)
		if errB == nil && !ok {
			lost++
		}
		m.Shutdown()
	}
	t.Logf("seek B succeeded but its playlist was gone: %d/50", lost)
	if lost > 0 {
		t.Fail()
	}
}
