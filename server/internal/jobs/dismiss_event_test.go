package jobs

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/platform/id"
)

// A dismissed failure is said to every page open on the queue, which drops it
// without being read again (V2, administration).
func TestDismissIsPublished(t *testing.T) {
	bus := events.NewBus(64)
	q := newTestQueue(t, QueueOptions{Bus: bus})
	ctx := context.Background()
	fail := func(typ string) Job {
		t.Helper()
		j := mustEnqueue(t, q, EnqueueRequest{Type: typ})
		l := claimOne(t, q, wA, typ)
		if err := q.Fail(ctx, wA, l.JobID, JobError{Code: "refused", Message: "no"}); err != nil {
			t.Fatal(err)
		}
		return j
	}
	one := fail("downloads.fetch")
	fail("library.scan")
	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()
	next := func() events.Event {
		t.Helper()
		for {
			select {
			case ev := <-sub.C():
				if ev.Type == "removed" {
					return ev
				}
			case <-time.After(time.Second):
				t.Fatal("no jobs.removed")
			}
		}
	}
	if err := q.Dismiss(ctx, one.ID); err != nil {
		t.Fatal(err)
	}
	ev := next()
	if d := ev.Data.(map[string]string); ev.Topic != "jobs" || d["id"] != id.Encode(id.Job, one.ID) || !ev.Audience.Admins {
		t.Fatalf("one: %+v", ev)
	}
	if n, err := q.DismissFailed(ctx, "library.scan"); err != nil || n != 1 {
		t.Fatalf("all: %d %v", n, err)
	}
	ev = next()
	if d := ev.Data.(map[string]string); d["state"] != "failed" || d["type"] != "library.scan" {
		t.Fatalf("all: %+v", ev)
	}
	// Nothing removed, nothing said.
	if n, _ := q.DismissFailed(ctx, ""); n != 0 {
		t.Fatalf("again: %d", n)
	}
	select {
	case ev := <-sub.C():
		t.Fatalf("said for nothing: %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
}
