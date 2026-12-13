package jobs

import (
	"context"
	"testing"
	"time"
)

// A retryable error may say when: the backoff stands aside. Asking for the
// same work with Hasten runs the waiting job at once; without it, nothing moves.
func TestRetryAfterAndHasten(t *testing.T) {
	ctx := context.Background()
	q := newTestQueue(t, QueueOptions{})
	req := EnqueueRequest{Type: "t", Label: "x", IdempotencyKey: "k", MaxAttempts: 8}
	if _, _, err := q.Enqueue(ctx, req); err != nil {
		t.Fatal(err)
	}
	w := WorkerInfo{ID: "w"}
	ls, err := q.Claim(ctx, w, []string{"t"}, 1)
	if err != nil || len(ls) != 1 {
		t.Fatalf("%v %v", ls, err)
	}
	if err := q.Fail(ctx, w, ls[0].JobID, JobError{Code: "c", Message: "m", Retryable: true, After: 2 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	j, created, err := q.Enqueue(ctx, req)
	if err != nil || created || time.Until(j.RunAt) < 119*time.Minute {
		t.Fatalf("%+v %v %v", j.RunAt, created, err)
	}
	req.Hasten = true
	if j, created, err = q.Enqueue(ctx, req); err != nil || created || j.RunAt.After(time.Now()) {
		t.Fatalf("%+v %v %v", j.RunAt, created, err)
	}
	if ls, err = q.Claim(ctx, w, []string{"t"}, 1); err != nil || len(ls) != 1 || ls[0].Attempt != 2 || ls[0].MaxAttempts != 9 { // one more than its own eight
		t.Fatalf("%+v %v", ls, err)
	}
}
