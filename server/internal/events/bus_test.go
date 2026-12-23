package events

import (
	"testing"
	"time"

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

// What was published since a page read its data is told, for the events it may see only.
func TestMissed(t *testing.T) {
	b := NewBus(16)
	any := func(Event) bool { return true }
	if b.Missed(time.Minute, any) {
		t.Fatal("nothing published, something missed")
	}
	b.Publish("quality", "updated", nil, Audience{Admins: true})
	if !b.Missed(time.Minute, any) || b.Missed(time.Minute, func(ev Event) bool { return ev.Topic == "jobs" }) {
		t.Fatal("the recent event is missed by who may see it, and by them only")
	}
	time.Sleep(20 * time.Millisecond)
	if b.Missed(5*time.Millisecond, any) {
		t.Fatal("an event older than the read is not missed")
	}
	for range 20 { // the ring forgets the first ones
		b.Publish("jobs", "updated", nil, Audience{Admins: true})
	}
	if !b.Missed(time.Minute, func(Event) bool { return false }) {
		t.Fatal("the ring no longer goes back that far: the page reads again")
	}
}
