package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// Failures are kept as long as the administrator chose; a shorter choice removes the older ones at once,
// and never a success (V2, administration).
func TestKeepFailedDays(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	clock := &now
	q := newTestQueue(t, QueueOptions{Now: func() time.Time { return *clock }})
	ctx := context.Background()
	if d, err := q.KeepFailedDays(ctx); err != nil || d != DefaultKeepFailedDays {
		t.Fatalf("default: %d %v", d, err)
	}
	old := mustEnqueue(t, q, EnqueueRequest{Type: "old"})
	l := claimOne(t, q, wA, "old")
	if err := q.Fail(ctx, wA, l.JobID, JobError{Code: "refused", Message: "no"}); err != nil {
		t.Fatal(err)
	}
	done := mustEnqueue(t, q, EnqueueRequest{Type: "done"})
	l = claimOne(t, q, wA, "done")
	if err := q.Complete(ctx, wA, l.JobID, nil); err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * 24 * time.Hour)
	recent := mustEnqueue(t, q, EnqueueRequest{Type: "recent"})
	l = claimOne(t, q, wA, "recent")
	if err := q.Fail(ctx, wA, l.JobID, JobError{Code: "refused", Message: "no"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []int{0, 366} {
		if _, err := q.SetKeepFailedDays(ctx, bad, id.New()); !errors.Is(err, ErrBadKeepFailed) {
			t.Fatalf("%d: %v", bad, err)
		}
	}
	n, err := q.SetKeepFailedDays(ctx, 7, id.New())
	if err != nil || n != 1 {
		t.Fatalf("set: %d %v", n, err)
	}
	if d, _ := q.KeepFailedDays(ctx); d != 7 {
		t.Fatalf("kept: %d", d)
	}
	if _, err := q.Get(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old failure stays: %v", err)
	}
	for _, j := range []Job{recent, done} {
		if _, err := q.Get(ctx, j.ID); err != nil {
			t.Fatalf("%s went: %v", j.Type, err)
		}
	}
}
