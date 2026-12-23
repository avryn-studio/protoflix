package jobs

import (
	"testing"
	"time"
)

// Cancelling a recurring job while it waits skips that time, not all the next ones (audit 2026-12).
func TestCancellingOneTimeKeepsTheNext(t *testing.T) {
	c := &manualClock{t: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	q := newTestQueue(t, QueueOptions{Now: c.now})
	if err := q.EnsureRecurring(t.Context(), "quality.check", "Q", time.Hour); err != nil {
		t.Fatal(err)
	}
	list, _, err := q.List(t.Context(), ListFilter{})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if _, err := q.Cancel(t.Context(), list[0].ID); err != nil {
		t.Fatal(err)
	}
	if ls, _ := q.Claim(t.Context(), wA, []string{"quality.check"}, 5); len(ls) != 0 {
		t.Fatal("run at once")
	}
	c.add(time.Hour)
	if ls, _ := q.Claim(t.Context(), wA, []string{"quality.check"}, 5); len(ls) != 1 {
		t.Fatalf("%d jobs an hour later", len(ls))
	}
}
