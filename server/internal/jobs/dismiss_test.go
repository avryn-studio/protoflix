package jobs

import (
	"context"
	"errors"
	"testing"

	"protoflix/server/internal/platform/id"
)

// A failure the admin will not retry can be removed, alone or with the others
// (V1 review, 5.4); nothing else can.
func TestDismissFailures(t *testing.T) {
	q := newTestQueue(t, QueueOptions{})
	ctx := context.Background()
	fail := func(typ string) Job {
		t.Helper()
		j := mustEnqueue(t, q, EnqueueRequest{Type: typ})
		l := claimOne(t, q, wA, typ)
		if err := q.Fail(ctx, wA, l.JobID, JobError{Code: "refused", Message: "no"}); err != nil {
			t.Fatal(err)
		}
		if got := state(t, q, j); got.State != StateFailed {
			t.Fatalf("not failed: %s", got.State)
		}
		return j
	}
	one := fail("downloads.fetch")
	waiting := mustEnqueue(t, q, EnqueueRequest{Type: "waiting"})
	if err := q.Dismiss(ctx, waiting.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("queued job dismissed: %v", err)
	}
	if err := q.Dismiss(ctx, id.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no such job: %v", err)
	}
	if err := q.Dismiss(ctx, one.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Get(ctx, one.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	if at, err := q.Attempts(ctx, one.ID); err != nil || len(at) != 0 {
		t.Fatalf("attempts left: %v %v", at, err)
	}

	fail("downloads.fetch")
	fail("downloads.fetch")
	other := fail("scan")
	if n, err := q.DismissFailed(ctx, "downloads.fetch"); err != nil || n != 2 {
		t.Fatalf("by type: %d %v", n, err)
	}
	if got := state(t, q, other); got.State != StateFailed {
		t.Fatalf("another type removed: %s", got.State)
	}
	if got := state(t, q, waiting); got.State != StateQueued {
		t.Fatalf("a queued job removed: %s", got.State)
	}
	if n, err := q.DismissFailed(ctx, ""); err != nil || n != 1 {
		t.Fatalf("all: %d %v", n, err)
	}
}
