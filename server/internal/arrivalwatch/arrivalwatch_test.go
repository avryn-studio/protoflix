package arrivalwatch

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/events"
)

func TestLooksAfterABurstOnce(t *testing.T) {
	bus := events.NewBus(16)
	w := New(bus)
	w.quiet, w.atMost = 60*time.Millisecond, time.Second
	calls := make(chan string, 16)
	w.Add(func(context.Context) { calls <- "a" })
	w.Add(func(context.Context) { calls <- "b" })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go w.Run(ctx)
	next := func(why string) {
		t.Helper()
		for _, want := range []string{"a", "b"} {
			select {
			case got := <-calls:
				if got != want {
					t.Fatalf("%s: %s before %s", why, got, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: nobody called", why)
			}
		}
	}
	next("at the start")
	for range 5 {
		bus.Publish("catalog", "changed", nil, events.Audience{Everyone: true})
	}
	bus.Publish("jobs", "updated", nil, events.Audience{Admins: true})
	next("after a burst")
	select {
	case <-calls:
		t.Fatal("called again for the same burst")
	case <-time.After(200 * time.Millisecond):
	}
	w.Poke()
	next("asked")
}

// Changes that never stop do not put the look off for ever.
func TestLooksDuringALongBurst(t *testing.T) {
	bus := events.NewBus(16)
	w := New(bus)
	w.quiet, w.atMost = 100*time.Millisecond, 250*time.Millisecond
	calls := make(chan struct{}, 64)
	w.Add(func(context.Context) { calls <- struct{}{} })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go w.Run(ctx)
	<-calls
	end := time.After(5 * time.Second)
	for {
		bus.Publish("catalog", "changed", nil, events.Audience{Everyone: true})
		select {
		case <-calls:
			return
		case <-end:
			t.Fatal("never called while changes came")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
