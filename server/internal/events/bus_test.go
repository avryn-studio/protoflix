package events

import (
	"testing"

	"protoflix/server/internal/platform/id"
)

func TestReplayAndResync(t *testing.T) {
	b := NewBus(16)
	acc := id.New()
	for i := 0; i < 10; i++ {
		b.Publish("jobs", "updated", i, Audience{Admins: true, Account: &acc})
	}
	sub, replay, resync := b.Subscribe(7)
	defer sub.Close()
	if resync || len(replay) != 3 || replay[0].Seq != 8 {
		t.Fatalf("replay after 7 = %+v resync=%v", replay, resync)
	}
	for i := 0; i < 30; i++ { // overflow the 16-event ring
		b.Publish("jobs", "updated", i, Audience{Admins: true})
	}
	sub2, replay2, resync2 := b.Subscribe(5)
	defer sub2.Close()
	if !resync2 || len(replay2) != 16 {
		t.Fatalf("old cursor: resync=%v replay=%d", resync2, len(replay2))
	}
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	b := NewBus(16)
	b.SubscriberBuffer = 4
	slow, _, _ := b.Subscribe(0)
	for i := 0; i < 10; i++ {
		b.Publish("t", "x", i, Audience{Admins: true}) // never blocks the publisher
	}
	n := 0
	for range slow.C() {
		n++
	}
	if n != 4 || b.Subscribers() != 0 {
		t.Fatalf("slow subscriber got %d events, %d subscribers left", n, b.Subscribers())
	}
	slow.Close() // closing a dropped subscription is safe
}
