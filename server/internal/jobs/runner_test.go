package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func fastQueue(t testing.TB, db *sqlitedb.DB) *Queue {
	t.Helper()
	q, err := NewQueue(db, QueueOptions{LeaseDuration: 400 * time.Millisecond, BackoffBase: 5 * time.Millisecond, BackoffMax: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	return q
}

func runRunner(t testing.TB, q *Queue, specs []HandlerSpec, worker string) (stop func()) {
	t.Helper()
	r, err := NewRunner(q, specs, RunnerOptions{Worker: WorkerInfo{ID: worker, Kind: "local"}, Wake: q.Wake(),
		PollInterval: 20 * time.Millisecond, HeartbeatEvery: 50 * time.Millisecond, StopGrace: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = r.Run(ctx); close(done) }()
	return func() { cancel(); <-done }
}

func waitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func countState(t testing.TB, q *Queue, s State) int {
	t.Helper()
	n, cursor := 0, ""
	for {
		page, next, err := q.List(context.Background(), ListFilter{State: s, Cursor: cursor, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		n += len(page)
		if next == "" {
			return n
		}
		cursor = next
	}
}

// Many jobs, several concurrent workers, injected panics and errors: every
// job ends succeeded and each successful completion happens exactly once.
func TestRunnersProcessEverythingOnce(t *testing.T) {
	db := openDB(t)
	q := fastQueue(t, db)
	ctx := context.Background()
	n := 2000
	if raceEnabled {
		n = 300
	}
	var mu sync.Mutex
	succeeded := map[string]int{}
	var attempts atomic.Int64
	handler := func(ctx context.Context, l Lease, p Progress) (json.RawMessage, error) {
		attempts.Add(1)
		var in struct{ N int }
		_ = json.Unmarshal(l.Payload, &in)
		if in.N%97 == 0 && l.Attempt == 1 {
			panic("injected panic")
		}
		if in.N%31 == 0 && l.Attempt == 1 {
			return nil, errors.New("injected transient error")
		}
		p(0.5)
		mu.Lock()
		succeeded[l.JobID.String()]++
		mu.Unlock()
		return json.RawMessage(`{"ok":true}`), nil
	}
	for i := 0; i < n; i++ {
		if _, _, err := q.Enqueue(ctx, EnqueueRequest{Type: "work", Payload: map[string]int{"N": i}}); err != nil {
			t.Fatal(err)
		}
	}
	spec := []HandlerSpec{{Type: "work", Handler: handler, Concurrency: 4}}
	var stops []func()
	for w := 0; w < 4; w++ {
		stops = append(stops, runRunner(t, q, spec, fmt.Sprintf("w%d", w)))
	}
	waitFor(t, "all jobs succeeded", func() bool { return countState(t, q, StateSucceeded) == n })
	for _, s := range stops {
		s()
	}
	mu.Lock()
	defer mu.Unlock()
	if len(succeeded) != n {
		t.Fatalf("%d distinct jobs succeeded, want %d", len(succeeded), n)
	}
	for jid, k := range succeeded {
		if k != 1 {
			t.Fatalf("job %s completed %d times", jid, k)
		}
	}
	t.Logf("%d jobs, %d attempts (panics and injected errors retried)", n, attempts.Load())
}

func TestGracefulShutdownReleasesRunningJobs(t *testing.T) {
	q := fastQueue(t, openDB(t))
	started := make(chan struct{}, 1)
	block := func(ctx context.Context, l Lease, p Progress) (json.RawMessage, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	j, _, _ := q.Enqueue(context.Background(), EnqueueRequest{Type: "slow"})
	stop := runRunner(t, q, []HandlerSpec{{Type: "slow", Handler: block}}, "w")
	<-started
	stop()
	got, _ := q.Get(context.Background(), j.ID)
	if got.State != StateQueued || got.Attempts != 0 {
		t.Fatalf("after shutdown: %+v (must be released, attempt not counted)", got)
	}
}

func TestAdminCancellationStopsRunningHandler(t *testing.T) {
	q := fastQueue(t, openDB(t))
	started := make(chan struct{}, 1)
	block := func(ctx context.Context, l Lease, p Progress) (json.RawMessage, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	j, _, _ := q.Enqueue(context.Background(), EnqueueRequest{Type: "slow"})
	stop := runRunner(t, q, []HandlerSpec{{Type: "slow", Handler: block}}, "w")
	defer stop()
	<-started
	if _, err := q.Cancel(context.Background(), j.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled state", func() bool {
		got, _ := q.Get(context.Background(), j.ID)
		return got.State == StateCancelled
	})
}

func TestTimeoutIsRetried(t *testing.T) {
	q := fastQueue(t, openDB(t))
	var calls atomic.Int32
	h := func(ctx context.Context, l Lease, p Progress) (json.RawMessage, error) {
		if calls.Add(1) == 1 {
			sub, cancel := context.WithCancel(ctx) // as handlers make their own
			defer cancel()
			<-sub.Done() // first attempt hangs past its timeout
			return nil, sub.Err()
		}
		return nil, nil
	}
	j, _, _ := q.Enqueue(context.Background(), EnqueueRequest{Type: "t"})
	stop := runRunner(t, q, []HandlerSpec{{Type: "t", Handler: h, Timeout: 100 * time.Millisecond, Held: func() bool { return false }}}, "w")
	defer stop()
	waitFor(t, "success after timeout", func() bool {
		got, _ := q.Get(context.Background(), j.ID)
		return got.State == StateSucceeded
	})
	at, _ := q.Attempts(context.Background(), j.ID)
	if len(at) != 2 || at[0].Error == nil || at[0].Error.Code != "timeout" {
		t.Fatalf("attempts = %+v", at)
	}
}

// ---------- crash test: kill -9 of a worker process ----------

const helperEnv = "PROTOFLIX_JOBS_HELPER_DB"

// TestHelperWorker is not a test: it is the worker process killed by
// TestWorkerKilledMidJob. It runs only when the env var is set.
func TestHelperWorker(t *testing.T) {
	path := os.Getenv(helperEnv)
	if path == "" {
		t.Skip("helper process")
	}
	db, err := sqlitedb.Open(context.Background(), path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	q, err := NewQueue(db, QueueOptions{LeaseDuration: 500 * time.Millisecond, BackoffBase: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	slow := func(ctx context.Context, l Lease, p Progress) (json.RawMessage, error) {
		select {
		case <-time.After(time.Hour): // never finishes: it will be killed
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}
	r, _ := NewRunner(q, []HandlerSpec{{Type: "crash", Handler: slow, Concurrency: 8}},
		RunnerOptions{Worker: WorkerInfo{ID: "doomed", Kind: "local"}, PollInterval: 10 * time.Millisecond, HeartbeatEvery: 100 * time.Millisecond})
	_ = r.Run(context.Background())
}

func TestWorkerKilledMidJob(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns a process")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "crash.db")
	ctx := context.Background()
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q, err := NewQueue(db, QueueOptions{LeaseDuration: 500 * time.Millisecond, BackoffBase: 5 * time.Millisecond, BackoffMax: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	const n = 50
	ids := make([]id.ID, n)
	for i := range ids {
		j, _, err := q.Enqueue(ctx, EnqueueRequest{Type: "crash", Payload: map[string]string{"i": strconv.Itoa(i)}})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = j.ID
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperWorker$", "-test.count=1")
	cmd.Env = append(os.Environ(), helperEnv+"="+path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the doomed worker to hold 8 jobs", func() bool { return countState(t, q, StateRunning) == 8 })
	if err := cmd.Process.Kill(); err != nil { // SIGKILL / TerminateProcess: no cleanup at all
		t.Fatal(err)
	}
	_ = cmd.Wait()

	// The coordinator's reaper and a healthy worker take over.
	var mu sync.Mutex
	ran := map[string]int{}
	ok := func(ctx context.Context, l Lease, p Progress) (json.RawMessage, error) {
		mu.Lock()
		ran[l.JobID.String()]++
		mu.Unlock()
		return nil, nil
	}
	reapCtx, stopReap := context.WithCancel(ctx)
	defer stopReap()
	go func() {
		for reapCtx.Err() == nil {
			_, _ = q.Reap(reapCtx)
			time.Sleep(50 * time.Millisecond)
		}
	}()
	stop := runRunner(t, q, []HandlerSpec{{Type: "crash", Handler: ok, Concurrency: 8}}, "survivor")
	defer stop()
	waitFor(t, "every job to succeed after the crash", func() bool { return countState(t, q, StateSucceeded) == n })

	for _, jid := range ids {
		j, err := q.Get(ctx, jid)
		if err != nil || j.State != StateSucceeded {
			t.Fatalf("job lost or not finished: %+v %v", j, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ran) != n {
		t.Fatalf("survivor completed %d distinct jobs, want %d", len(ran), n)
	}
	reaped := 0
	for _, jid := range ids {
		at, _ := q.Attempts(ctx, jid)
		for _, a := range at {
			if a.Outcome == "lease_expired" {
				reaped++
				if a.Worker != "doomed" {
					t.Fatalf("expired attempt belongs to %s", a.Worker)
				}
			}
		}
	}
	if reaped != 8 {
		t.Fatalf("%d attempts marked lease_expired, want the 8 jobs held by the killed worker", reaped)
	}
}

// ADR 0068: the time a job is made to wait does not count in its timeout.
func TestHeldTimeIsNotLate(t *testing.T) {
	q := newTestQueue(t, QueueOptions{})
	for _, held := range []bool{true, false} {
		kind := map[bool]string{true: "held", false: "late"}[held]
		done := make(chan error, 1)
		stop := runRunner(t, q, []HandlerSpec{{Type: kind, Timeout: 200 * time.Millisecond, Held: func() bool { return held },
			Handler: func(ctx context.Context, _ Lease, _ Progress) (json.RawMessage, error) {
				select {
				case <-ctx.Done():
				case <-time.After(1200 * time.Millisecond):
				}
				done <- ctx.Err()
				return nil, nil
			}}}, kind)
		if _, _, err := q.Enqueue(context.Background(), EnqueueRequest{Type: kind}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; (err == nil) != held {
			t.Errorf("held %v: %v", held, err)
		}
		stop()
	}
}
