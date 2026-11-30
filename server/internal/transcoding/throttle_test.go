package transcoding_test

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// aheadRun has produced as far as the test says, and remembers being held.
type aheadRun struct {
	dir     string
	done    chan struct{}
	pos     atomic.Int64
	paused  atomic.Bool
	pauses  atomic.Int32
	offset  time.Duration
	stopped atomic.Bool
}

func (r *aheadRun) Done() <-chan struct{}   { return r.done }
func (r *aheadRun) Err() error              { return nil }
func (r *aheadRun) Position() time.Duration { return time.Duration(r.pos.Load()) }
func (r *aheadRun) Speed() float64          { return 2 }
func (r *aheadRun) Offset() time.Duration   { return r.offset }
func (r *aheadRun) Pause()                  { r.paused.Store(true); r.pauses.Add(1) }
func (r *aheadRun) Resume()                 { r.paused.Store(false) }
func (r *aheadRun) Stop() {
	if r.stopped.CompareAndSwap(false, true) {
		close(r.done)
	}
}

type aheadEngine struct {
	run    *aheadRun
	offset time.Duration
}

func (e *aheadEngine) Start(_ context.Context, _ transcoding.Spec, dir string) (transcoding.Run, error) {
	for _, f := range []string{"seg00000.m4s", transcoding.PlaylistName} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			return nil, err
		}
	}
	e.run = &aheadRun{dir: dir, done: make(chan struct{}), offset: e.offset}
	return e.run, nil
}
func (e *aheadEngine) SelfTest(context.Context) error { return nil }
func (e *aheadEngine) Hardware(context.Context) transcoding.Hardware {
	return transcoding.Hardware{}
}

func TestARunWorksAheadOfThePlayerNoFurther(t *testing.T) {
	e := &aheadEngine{offset: 100 * time.Second}
	m, err := transcoding.NewManager(e, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 5 * time.Millisecond,
		StallAfter: 50 * time.Millisecond, Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	sid := id.New()
	if err := m.Start(context.Background(), sid, transcoding.Spec{VideoIndex: 0}); err != nil {
		t.Fatal(err)
	}
	run := e.run
	until := func(what string, cond func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
			if cond() {
				return
			}
		}
		t.Fatal(what)
	}
	held := run.paused.Load

	// The player is at 100 s, the film produced to 140 s: within what is allowed.
	m.Report(sid, 100*time.Second, false)
	run.pos.Store(int64(40 * time.Second))
	time.Sleep(30 * time.Millisecond)
	if held() {
		t.Fatal("held within the allowed lead")
	}
	// Produced to 170 s: a player in pause does not need more.
	run.pos.Store(int64(70 * time.Second))
	until("not held past the lead", held)

	// Held long past the stall delay: it is waiting, not stuck.
	time.Sleep(100 * time.Millisecond)
	if run.stopped.Load() {
		t.Fatal("a held run was taken for a stuck one")
	}
	// Still ahead by more than the resume mark: it stays held.
	m.Report(sid, 120*time.Second, false)
	time.Sleep(30 * time.Millisecond)
	if !held() {
		t.Fatal("resumed too soon")
	}
	// The player caught up.
	m.Report(sid, 150*time.Second, false)
	until("not resumed", func() bool { return !held() })
	if n := run.pauses.Load(); n != 1 {
		t.Fatalf("held %d times", n)
	}
}

func TestAClientThatReportsNothingIsNotStarved(t *testing.T) {
	e := &aheadEngine{}
	m, err := transcoding.NewManager(e, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 5 * time.Millisecond,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	if err := m.Start(context.Background(), id.New(), transcoding.Spec{VideoIndex: 0}); err != nil {
		t.Fatal(err)
	}
	// Ahead of where a player started now, by the lead exactly at the mark: with no news it is
	// assumed to be moving, so the estimate catches up and the run is released.
	e.run.pos.Store(int64(61 * time.Second))
	for deadline := time.Now().Add(5 * time.Second); !e.run.paused.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not held")
		}
	}
	e.run.pos.Store(int64(10 * time.Second)) // as the estimate moved on
	for deadline := time.Now().Add(5 * time.Second); e.run.paused.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("held for good")
		}
	}
}

// specEngine is aheadEngine that also keeps the specs it starts.
type specEngine struct {
	aheadEngine
	specs []transcoding.Spec
}

func (e *specEngine) Start(ctx context.Context, s transcoding.Spec, dir string) (transcoding.Run, error) {
	e.specs = append(e.specs, s)
	return e.aheadEngine.Start(ctx, s, dir)
}

// Alone on the processor, a conversion gets x264's usual setting; beside
// another, the lighter one. A card's encode is not counted, nor changed.
func TestSecondProcessorEncodeIsLighter(t *testing.T) {
	e := &specEngine{}
	m, err := transcoding.NewManager(e, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), MaxEncodes: 4, MaxRuns: 4,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	start := func() {
		t.Helper()
		if err := m.Start(context.Background(), id.New(), transcoding.Spec{VideoIndex: 0, AudioIndex: -1, Encode: &transcoding.VideoEncode{Height: 1080}}); err != nil {
			t.Fatal(err)
		}
	}
	start()
	start()
	if len(e.specs) != 2 || e.specs[0].Encode.Faster != 0 || e.specs[1].Encode.Faster != 1 {
		t.Fatalf("Faster: %+v, %+v", e.specs[0].Encode, e.specs[1].Encode)
	}
}

// cardEngine is specEngine on a card that holds one encode, and takes more
// decoded on the processor (Hardware.HybridDecode).
type cardEngine struct{ specEngine }

func (e *cardEngine) Hardware(context.Context) transcoding.Hardware {
	return transcoding.Hardware{Name: "card", MaxEncodes: 1, HybridDecode: true}
}

// The card full: with Options.Hybrid, the next encode is decoded on the
// processor (and a seek in it stays so); without, it is refused.
func TestHybridBeyondTheCard(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		e := &cardEngine{}
		m, err := transcoding.NewManager(e, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), Hybrid: hybrid,
			Free: func(string) (int64, bool) { return 1 << 40, true }})
		if err != nil {
			t.Fatal(err)
		}
		spec := func() transcoding.Spec {
			return transcoding.Spec{VideoIndex: 0, AudioIndex: -1, Encode: &transcoding.VideoEncode{Height: 1080, HWDecode: true}}
		}
		if err := m.Start(context.Background(), id.New(), spec()); err != nil {
			t.Fatal(err)
		}
		second := id.New()
		err = m.Start(context.Background(), second, spec())
		if !hybrid {
			if err != transcoding.ErrBusy {
				t.Errorf("without hybrid: %v, want ErrBusy", err)
			}
			m.Shutdown()
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := e.specs[len(e.specs)-1].Encode; got.HWDecode || !got.Hybrid {
			t.Errorf("the second encode: HWDecode %v, Hybrid %v", got.HWDecode, got.Hybrid)
		}
		s := spec()
		s.Seek = 30 * time.Second
		if err := m.Start(context.Background(), second, s); err != nil {
			t.Fatal(err)
		}
		if got := e.specs[len(e.specs)-1].Encode.HWDecode; got {
			t.Error("a seek in the hybrid run went back to the card")
		}
		m.Shutdown()
	}
}

// The administrator's switch (SetHybrid) applies to the encodes that start,
// off as on, and says whether the card can take any.
func TestSetHybrid(t *testing.T) {
	e := &cardEngine{}
	m, err := transcoding.NewManager(e, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"),
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	spec := transcoding.Spec{VideoIndex: 0, AudioIndex: -1, Encode: &transcoding.VideoEncode{Height: 1080, HWDecode: true}}
	if err := m.Start(context.Background(), id.New(), spec); err != nil {
		t.Fatal(err)
	}
	if on, available := m.HybridState(); on || !available {
		t.Fatalf("state: on %v, available %v", on, available)
	}
	if err := m.Start(context.Background(), id.New(), spec); err != transcoding.ErrBusy {
		t.Fatalf("off: %v, want ErrBusy", err)
	}
	m.SetHybrid(true)
	if err := m.Start(context.Background(), id.New(), spec); err != nil {
		t.Fatalf("on: %v", err)
	}
	m.SetHybrid(false)
	if err := m.Start(context.Background(), id.New(), spec); err != transcoding.ErrBusy {
		t.Fatalf("off again: %v, want ErrBusy", err)
	}
}
