package jobs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// TestQueueBenchmark is the ADR 0006 benchmark. It is skipped unless
// PROTOFLIX_BENCH is set (e.g. PROTOFLIX_BENCH=100000). It reports
// enqueue rate, processing rate, pickup latency percentiles and the
// effect of purge on the database file.
func TestQueueBenchmark(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("PROTOFLIX_BENCH"))
	if n <= 0 {
		t.Skip("set PROTOFLIX_BENCH=<jobs> to run")
	}
	db := openDB(t)
	q, err := NewQueue(db, QueueOptions{LeaseDuration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	ctx := context.Background()

	start := time.Now()
	for i := 0; i < n; i++ {
		if _, _, err := q.Enqueue(ctx, EnqueueRequest{Type: "bench", Payload: map[string]int{"i": i}}); err != nil {
			t.Fatal(err)
		}
	}
	enqueue := time.Since(start)

	var handled atomic.Int64
	noop := func(context.Context, Lease, Progress) (json.RawMessage, error) { handled.Add(1); return nil, nil }
	start = time.Now()
	var stops []func()
	for w := 0; w < 8; w++ {
		r, err := NewRunner(q, []HandlerSpec{{Type: "bench", Handler: noop, Concurrency: 4}},
			RunnerOptions{Worker: WorkerInfo{ID: "bench-" + strconv.Itoa(w), Kind: "local"}, Wake: q.Wake(), PollInterval: 50 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		rctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { _ = r.Run(rctx); close(done) }()
		stops = append(stops, func() { cancel(); <-done })
	}
	// Wait on an in-memory counter: polling the database would compete
	// with the workers for the writer and skew the measurement.
	for handled.Load() < int64(n) {
		time.Sleep(50 * time.Millisecond)
	}
	for countState(t, q, StateRunning) > 0 { // last completions in flight
		time.Sleep(50 * time.Millisecond)
	}
	process := time.Since(start)
	if got := countState(t, q, StateSucceeded); got != n {
		t.Fatalf("%d succeeded, want %d", got, n)
	}
	for _, s := range stops {
		s()
	}

	// Per-job time from claim to completion (queue overhead of a no-op job).
	var claims []time.Duration
	cursor := ""
	for {
		page, next, err := q.List(ctx, ListFilter{Cursor: cursor, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range page {
			if d := j.Duration(); d != nil {
				claims = append(claims, *d)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	sort.Slice(claims, func(i, j int) bool { return claims[i] < claims[j] })
	pct := func(p float64) time.Duration { return claims[int(float64(len(claims)-1)*p)] }

	size := func() int64 {
		var total int64
		for _, ext := range []string{"", "-wal"} {
			if st, err := os.Stat(db.Path() + ext); err == nil {
				total += st.Size()
			}
		}
		return total
	}
	before := size()
	purged, err := q.Purge(ctx, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("jobs: %d", n)
	t.Logf("enqueue: %v total, %.0f jobs/s (one transaction each)", enqueue, float64(n)/enqueue.Seconds())
	t.Logf("process (8 runners × 4, no-op handler): %v total, %.0f jobs/s", process, float64(n)/process.Seconds())
	t.Logf("start→finish per job: p50 %v, p95 %v, p99 %v", pct(0.5), pct(0.95), pct(0.99))
	t.Logf("database + wal before purge: %.1f MiB; purged %d jobs", float64(before)/(1<<20), purged)
	_ = filepath.Base(db.Path())
}
