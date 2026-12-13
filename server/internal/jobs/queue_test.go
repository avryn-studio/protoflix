package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type manualClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *manualClock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *manualClock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func openDB(t testing.TB) *sqlitedb.DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "jobs.db")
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
	t.Cleanup(func() { db.Close() })
	return db
}

func newTestQueue(t testing.TB, o QueueOptions) *Queue {
	t.Helper()
	q, err := NewQueue(openDB(t), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	return q
}

var (
	wA = WorkerInfo{ID: "worker-a", Kind: "local"}
	wB = WorkerInfo{ID: "worker-b", Kind: "local"}
)

func mustEnqueue(t *testing.T, q *Queue, r EnqueueRequest) Job {
	t.Helper()
	j, _, err := q.Enqueue(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func claimOne(t *testing.T, q *Queue, w WorkerInfo, typ string) Lease {
	t.Helper()
	ls, err := q.Claim(context.Background(), w, []string{typ}, 1)
	if err != nil || len(ls) != 1 {
		t.Fatalf("claim = %v, %v", ls, err)
	}
	return ls[0]
}

func state(t *testing.T, q *Queue, j Job) Job {
	t.Helper()
	got, err := q.Get(context.Background(), j.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestHappyPath(t *testing.T) {
	bus := events.NewBus(64)
	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()
	q := newTestQueue(t, QueueOptions{Bus: bus})
	ctx := context.Background()
	j := mustEnqueue(t, q, EnqueueRequest{Type: "probe", Label: "Analyse", Payload: map[string]string{"file": "fil_x"}})
	if j.State != StateQueued || j.Attempts != 0 || j.MaxAttempts != 5 || j.Priority != 50 {
		t.Fatalf("job = %+v", j)
	}
	l := claimOne(t, q, wA, "probe")
	if l.Attempt != 1 || string(l.Payload) != `{"file":"fil_x"}` {
		t.Fatalf("lease = %+v", l)
	}
	if ls, _ := q.Claim(ctx, wB, []string{"probe"}, 5); len(ls) != 0 {
		t.Fatal("a running job was claimed twice")
	}
	if err := q.Complete(ctx, wA, l.JobID, json.RawMessage(`{"streams":3}`)); err != nil {
		t.Fatal(err)
	}
	got := state(t, q, j)
	if got.State != StateSucceeded || string(got.Result) != `{"streams":3}` || got.FinishedAt == nil || *got.Progress != 1 {
		t.Fatalf("finished job = %+v", got)
	}
	at, _ := q.Attempts(ctx, j.ID)
	if len(at) != 1 || at[0].Outcome != "succeeded" || at[0].Worker != "worker-a" {
		t.Fatalf("attempts = %+v", at)
	}
	var seen []State
	for len(seen) < 3 {
		select {
		case ev := <-sub.C():
			seen = append(seen, ev.Data.(View).State)
		case <-time.After(time.Second):
			t.Fatalf("events = %v", seen)
		}
	}
	if seen[0] != StateQueued || seen[1] != StateRunning || seen[2] != StateSucceeded {
		t.Fatalf("event states = %v", seen)
	}
}

func TestIdempotencyKey(t *testing.T) {
	q := newTestQueue(t, QueueOptions{})
	ctx := context.Background()
	a, created, _ := q.Enqueue(ctx, EnqueueRequest{Type: "scan", IdempotencyKey: "src_1"})
	b, created2, _ := q.Enqueue(ctx, EnqueueRequest{Type: "scan", IdempotencyKey: "src_1"})
	if !created || created2 || a.ID != b.ID {
		t.Fatal("a live job with the same key must be reused")
	}
	c, _, _ := q.Enqueue(ctx, EnqueueRequest{Type: "probe", IdempotencyKey: "src_1"})
	if c.ID == a.ID {
		t.Fatal("keys are scoped by type")
	}
	l := claimOne(t, q, wA, "scan")
	_ = q.Complete(ctx, wA, l.JobID, nil)
	d, created3, _ := q.Enqueue(ctx, EnqueueRequest{Type: "scan", IdempotencyKey: "src_1"})
	if !created3 || d.ID == a.ID {
		t.Fatal("after completion the key is free again")
	}
}

func TestPriorityAndSchedule(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now})
	low := mustEnqueue(t, q, EnqueueRequest{Type: "t", Priority: 10})
	high := mustEnqueue(t, q, EnqueueRequest{Type: "t", Priority: 90})
	later := mustEnqueue(t, q, EnqueueRequest{Type: "t", Priority: 100, RunAt: c.now().Add(time.Hour)})
	ls, _ := q.Claim(context.Background(), wA, []string{"t"}, 5)
	if len(ls) != 2 || ls[0].JobID != high.ID || ls[1].JobID != low.ID {
		t.Fatalf("claim order = %+v", ls)
	}
	c.add(time.Hour)
	if l := claimOne(t, q, wA, "t"); l.JobID != later.ID {
		t.Fatal("scheduled job not released at its time")
	}
}

func TestFailuresRetryThenDeadLetterOrFail(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now, BackoffBase: time.Second, BackoffMax: time.Minute})
	ctx := context.Background()
	j := mustEnqueue(t, q, EnqueueRequest{Type: "t", MaxAttempts: 3})
	for attempt := 1; attempt <= 3; attempt++ {
		l := claimOne(t, q, wA, "t")
		if l.Attempt != attempt {
			t.Fatalf("attempt = %d, want %d", l.Attempt, attempt)
		}
		if err := q.Fail(ctx, wA, l.JobID, JobError{Code: "io", Message: "disk busy", Retryable: true}); err != nil {
			t.Fatal(err)
		}
		got := state(t, q, j)
		if attempt < 3 {
			if got.State != StateRetryWait || !got.RunAt.After(c.now()) || got.LastError.Code != "io" {
				t.Fatalf("after attempt %d: %+v", attempt, got)
			}
			if ls, _ := q.Claim(ctx, wA, []string{"t"}, 1); len(ls) != 0 {
				t.Fatal("retry claimed before its backoff")
			}
			c.add(2 * time.Minute)
		} else if got.State != StateDeadLetter || got.FinishedAt == nil {
			t.Fatalf("after the last attempt: %+v", got)
		}
	}

	p := mustEnqueue(t, q, EnqueueRequest{Type: "t"})
	l := claimOne(t, q, wA, "t")
	_ = q.Fail(ctx, wA, l.JobID, JobError{Code: "bad_payload", Message: "unknown file", Retryable: false})
	if got := state(t, q, p); got.State != StateFailed || got.Attempts != 1 {
		t.Fatalf("permanent error: %+v", got)
	}
}

func TestExpiredLeaseIsReapedAndOldWorkerLosesIt(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now, LeaseDuration: time.Minute, BackoffBase: time.Second})
	ctx := context.Background()
	j := mustEnqueue(t, q, EnqueueRequest{Type: "t", MaxAttempts: 2})
	l := claimOne(t, q, wA, "t")

	c.add(30 * time.Second)
	if _, err := q.Heartbeat(ctx, wA, l.JobID, nil); err != nil {
		t.Fatal(err)
	}
	c.add(50 * time.Second) // within the extended lease
	if n, _ := q.Reap(ctx); n != 0 {
		t.Fatal("a heartbeated job was reaped")
	}
	c.add(time.Minute) // worker A went silent
	if n, _ := q.Reap(ctx); n != 1 {
		t.Fatal("expired lease not reaped")
	}
	if got := state(t, q, j); got.State != StateRetryWait || got.LastError.Code != "lease_expired" {
		t.Fatalf("reaped job: %+v", got)
	}
	if err := q.Complete(ctx, wA, l.JobID, nil); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale worker completed a reclaimed job: %v", err)
	}
	if _, err := q.Heartbeat(ctx, wA, l.JobID, nil); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale heartbeat: %v", err)
	}
	c.add(time.Minute)
	l2 := claimOne(t, q, wB, "t")
	c.add(5 * time.Minute)
	_, _ = q.Reap(ctx)
	if got := state(t, q, j); got.State != StateDeadLetter || l2.Attempt != 2 {
		t.Fatalf("second expiry must dead-letter: %+v", got)
	}
}

// After a crash, the local worker's jobs come back at once, a remote one's
// keep their lease.
func TestJobsOfTheLastRunComeBackAtStartup(t *testing.T) {
	q := newTestQueue(t, QueueOptions{BackoffBase: time.Millisecond})
	here, away := mustEnqueue(t, q, EnqueueRequest{Type: "t", MaxAttempts: 3}), mustEnqueue(t, q, EnqueueRequest{Type: "u", MaxAttempts: 3})
	claimOne(t, q, WorkerInfo{ID: NewWorkerID("local"), Kind: "local"}, "t")
	claimOne(t, q, WorkerInfo{ID: "remote-x", Kind: "remote"}, "u")
	if err := q.TakeBackLocal(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := state(t, q, here); got.State != StateRetryWait || got.Attempts != 1 {
		t.Errorf("local: %+v", got)
	}
	if got := state(t, q, away); got.State != StateRunning {
		t.Errorf("remote: %+v", got)
	}
}

func TestCancelAndRetry(t *testing.T) {
	q := newTestQueue(t, QueueOptions{})
	ctx := context.Background()
	waiting := mustEnqueue(t, q, EnqueueRequest{Type: "t"})
	if got, err := q.Cancel(ctx, waiting.ID); err != nil || got.State != StateCancelled {
		t.Fatalf("cancel queued: %+v %v", got, err)
	}
	running := mustEnqueue(t, q, EnqueueRequest{Type: "t"})
	l := claimOne(t, q, wA, "t")
	if got, _ := q.Cancel(ctx, running.ID); got.State != StateRunning || !got.CancelRequested {
		t.Fatalf("cancel running: %+v", got)
	}
	if cancel, _ := q.Heartbeat(ctx, wA, l.JobID, nil); !cancel {
		t.Fatal("heartbeat did not report the cancellation")
	}
	_ = q.Fail(ctx, wA, l.JobID, JobError{Code: "cancelled", Message: "stop"})
	if got := state(t, q, running); got.State != StateCancelled {
		t.Fatalf("cancelled job ended as %s", got.State)
	}
	if _, err := q.Cancel(ctx, running.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("cancel twice: %v", err)
	}
	// The attempt made stays counted and recorded; the budget grows by a full one.
	got, err := q.Retry(ctx, running.ID)
	if err != nil || got.State != StateQueued || got.Attempts != 1 || got.MaxAttempts != 1+running.MaxAttempts {
		t.Fatalf("retry: %+v %v", got, err)
	}
	if _, err := q.Retry(ctx, running.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry of a queued job: %v", err)
	}
	// Claimed again, it is attempt 2: a reset to 0 made the claim collide with the recorded attempt 1 forever.
	if l2 := claimOne(t, q, wB, "t"); l2.Attempt != 2 {
		t.Fatalf("attempt after retry = %d", l2.Attempt)
	}
}

func TestReleaseDoesNotCountTheAttempt(t *testing.T) {
	q := newTestQueue(t, QueueOptions{})
	ctx := context.Background()
	j := mustEnqueue(t, q, EnqueueRequest{Type: "t"})
	l := claimOne(t, q, wA, "t")
	if err := q.Release(ctx, wA, l.JobID); err != nil {
		t.Fatal(err)
	}
	if got := state(t, q, j); got.State != StateQueued || got.Attempts != 0 {
		t.Fatalf("released job: %+v", got)
	}
	if l2 := claimOne(t, q, wB, "t"); l2.Attempt != 1 {
		t.Fatalf("attempt after release = %d", l2.Attempt)
	}
}

func TestListPagination(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now})
	for i := 0; i < 120; i++ {
		mustEnqueue(t, q, EnqueueRequest{Type: fmt.Sprintf("t%d", i%2)})
		if i%3 == 0 {
			c.add(time.Millisecond) // several jobs share a timestamp: the id breaks ties
		}
	}
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		page, next, err := q.List(context.Background(), ListFilter{Type: "t0", Cursor: cursor, Limit: 25})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, j := range page {
			if seen[j.ID.String()] || j.Type != "t0" {
				t.Fatalf("duplicate or wrong type in pages: %v", j)
			}
			seen[j.ID.String()] = true
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if len(seen) != 60 || pages != 3 {
		t.Fatalf("%d jobs over %d pages", len(seen), pages)
	}
	if _, _, err := q.List(context.Background(), ListFilter{Cursor: "garbage"}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("bad cursor: %v", err)
	}
}

func TestRecurringJobsKeepGoing(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now})
	ctx := context.Background()
	for i := 0; i < 2; i++ { // idempotent across restarts
		if err := q.EnsureRecurring(ctx, "maintenance.x", "Maintenance", time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	l := claimOne(t, q, wA, "maintenance.x")
	_ = q.Fail(ctx, wA, l.JobID, JobError{Code: "boom", Message: "permanent", Retryable: false})
	if ls, _ := q.Claim(ctx, wA, []string{"maintenance.x"}, 5); len(ls) != 0 {
		t.Fatal("next run must wait for the interval")
	}
	c.add(time.Hour)
	if l2 := claimOne(t, q, wA, "maintenance.x"); l2.JobID == l.JobID {
		t.Fatal("not rescheduled after a failure")
	}
}

func TestOneOffJobOfARecurringType(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now})
	ctx := context.Background()
	if err := q.EnsureRecurring(ctx, "m.x", "M", time.Hour); err != nil {
		t.Fatal(err)
	}
	first := claimOne(t, q, wA, "m.x")
	if err := q.Complete(ctx, wA, first.JobID, nil); err != nil {
		t.Fatal(err)
	}
	// The next occurrence waits; a "run now" job ends without touching it.
	now := mustEnqueue(t, q, EnqueueRequest{Type: "m.x", IdempotencyKey: "now"})
	l := claimOne(t, q, wA, "m.x")
	if l.JobID != now.ID {
		t.Fatalf("claimed %v", l.JobID)
	}
	if err := q.Complete(ctx, wA, l.JobID, nil); err != nil {
		t.Fatalf("one-off job not recorded: %v", err)
	}
	c.add(time.Hour)
	next := claimOne(t, q, wA, "m.x")
	if err := q.Complete(ctx, wA, next.JobID, nil); err != nil {
		t.Fatal(err)
	}
	if ls, _ := q.Claim(ctx, wA, []string{"m.x"}, 5); len(ls) != 0 {
		t.Fatal("exactly one occurrence must stay scheduled")
	}
}

func TestPurge(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now})
	ctx := context.Background()
	done := mustEnqueue(t, q, EnqueueRequest{Type: "t"})
	l := claimOne(t, q, wA, "t")
	_ = q.Complete(ctx, wA, l.JobID, nil)
	live := mustEnqueue(t, q, EnqueueRequest{Type: "u"})
	c.add(48 * time.Hour)
	n, err := q.Purge(ctx, c.now().Add(-24*time.Hour), c.now().Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	if _, err := q.Get(ctx, done.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("old finished job kept")
	}
	if _, err := q.Get(ctx, live.ID); err != nil {
		t.Fatal("live job purged")
	}
}

func TestSubjectIsStoredAndShown(t *testing.T) {
	q := newTestQueue(t, QueueOptions{})
	ctx := context.Background()
	subj := &Subject{Kind: "source", ID: "src_X", LibraryID: "lib_Y"}
	j, _, err := q.Enqueue(ctx, EnqueueRequest{Type: "t", Label: "l", Subject: subj})
	if err != nil {
		t.Fatal(err)
	}
	got, err := q.Get(ctx, j.ID)
	if err != nil || got.Subject == nil || *got.Subject != *subj {
		t.Fatalf("subject = %+v, %v", got.Subject, err)
	}
	b, _ := json.Marshal(ToView(got))
	if !strings.Contains(string(b), `"subject":{"kind":"source","id":"src_X","library_id":"lib_Y"}`) {
		t.Fatalf("view: %s", b)
	}
	plain, _, _ := q.Enqueue(ctx, EnqueueRequest{Type: "t", Label: "l"})
	if b, _ := json.Marshal(ToView(plain)); !strings.Contains(string(b), `"subject":null`) {
		t.Fatalf("view without subject: %s", b)
	}
}

func TestLabelKeyAndParams(t *testing.T) {
	q := newTestQueue(t, QueueOptions{})
	ctx := context.Background()

	// Always reads the same: its type says it.
	plain, _, err := q.Enqueue(ctx, EnqueueRequest{Type: "maintenance.x", Label: "Entretien"})
	if err != nil {
		t.Fatal(err)
	}
	if v := ToView(plain); v.LabelKey != "maintenance.x" || len(v.LabelParams) != 0 {
		t.Fatalf("plain: %+v", v)
	}
	// Says more than its type.
	named, _, err := q.Enqueue(ctx, EnqueueRequest{Type: "library.scan", Label: "Scan complet de /films", LabelKey: "library.scan.full",
		LabelParams: map[string]string{"path": "/films"}})
	if err != nil {
		t.Fatal(err)
	}
	read, err := q.Get(ctx, named.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ToView(read))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"label":"Scan complet de /films","label_key":"library.scan.full","label_params":{"path":"/films"}`) {
		t.Fatalf("view: %s", raw)
	}
	// A job from before the key: no key, the label still reads.
	if _, err := q.db.Writer().ExecContext(ctx, `UPDATE jobs SET label_key = '' WHERE id = ?`, plain.ID.Bytes()); err != nil {
		t.Fatal(err)
	}
	old, err := q.Get(ctx, plain.ID)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(ToView(old)); strings.Contains(string(raw), "label_key") || strings.Contains(string(raw), "label_params") {
		t.Fatalf("old job: %s", raw)
	}
}
