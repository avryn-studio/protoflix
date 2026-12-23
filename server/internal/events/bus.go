// Package events is the in-process event bus behind the SSE stream
// (GET /api/v1/events, ADR 0007).
//
// Events are notifications, not a source of truth: a client that misses
// some re-reads the REST resources. The bus keeps a short ring of recent
// events so a reconnecting client (Last-Event-ID) can catch up; when the
// gap is too old it is told to resync. Nothing is persisted (ADR 0013).
//
// Every event carries an Audience; the SSE handler delivers it only to
// principals allowed to see it, so private data never leaks between
// accounts through the stream.
package events

import (
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// Audience restricts who receives an event. Admins receive every event
// whose Admins flag is set; Account, when set, also receives it; so does
// whoever may see Library, when set; and so does the session of Device, when
// set (a command for one TV, ADR 0044).
// An event with none of them is delivered to nobody (fail closed).
type Audience struct {
	// Everyone: any signed-in account. Only for what says nothing of
	// anyone (a module surface to read again).
	Everyone bool
	Admins   bool
	Account  *id.ID
	Library  *id.ID
	Device   *id.ID
}

// Event is one notification.
type Event struct {
	Seq      uint64
	Topic    string // e.g. "jobs"
	Type     string // e.g. "updated"
	Data     any    // JSON-serialisable, already filtered for the audience
	Audience Audience
	At       time.Time
}

// Bus fans events out to subscribers.
type Bus struct {
	mu   sync.Mutex
	seq  uint64
	ring []Event
	next int
	full bool
	subs map[*Subscription]struct{}
	// SubscriberBuffer is each subscriber's queue length; a subscriber that
	// falls this far behind is dropped and must reconnect.
	SubscriberBuffer int
}

// NewBus returns a bus keeping the last ringSize events for catch-up.
func NewBus(ringSize int) *Bus {
	if ringSize < 16 {
		ringSize = 16
	}
	return &Bus{ring: make([]Event, ringSize), subs: map[*Subscription]struct{}{}, SubscriberBuffer: 64}
}

// Publish assigns a sequence number and delivers the event.
func (b *Bus) Publish(topic, typ string, data any, aud Audience) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	ev := Event{Seq: b.seq, Topic: topic, Type: typ, Data: data, Audience: aud, At: time.Now().UTC()}
	b.ring[b.next] = ev
	b.next = (b.next + 1) % len(b.ring)
	if b.next == 0 {
		b.full = true
	}
	for s := range b.subs {
		select {
		case s.ch <- ev:
		default:
			// Too slow: drop it rather than block publishers. The client
			// reconnects with Last-Event-ID and catches up or resyncs.
			delete(b.subs, s)
			close(s.ch)
		}
	}
}

// Subscription receives events until Close or until it falls behind.
type Subscription struct {
	ch  chan Event
	bus *Bus
	// Seq is the last event published when the subscription started: where a
	// client that has heard nothing yet resumes from.
	Seq uint64
}

// C returns the event channel; it is closed when the subscriber is dropped.
func (s *Subscription) C() <-chan Event { return s.ch }

// Close unsubscribes. Safe to call more than once.
func (s *Subscription) Close() {
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	if _, ok := s.bus.subs[s]; ok {
		delete(s.bus.subs, s)
		close(s.ch)
	}
}

// Subscribe starts a subscription. With after > 0 it also returns the
// buffered events with Seq > after; resync is true when some of them are
// no longer buffered (the client must reload its state).
func (b *Bus) Subscribe(after uint64) (sub *Subscription, replay []Event, resync bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sub = &Subscription{ch: make(chan Event, b.SubscriberBuffer), bus: b, Seq: b.seq}
	b.subs[sub] = struct{}{}
	if after == 0 || after >= b.seq {
		return sub, nil, after > b.seq
	}
	oldest := b.oldestLocked()
	if oldest == 0 || after+1 < oldest {
		resync = true
	}
	for _, ev := range b.orderedLocked() {
		if ev.Seq > after {
			replay = append(replay, ev)
		}
	}
	return sub, replay, resync
}

// Missed reports whether an event that match accepts was published in the last d: what a client may have
// missed between its reads and its stream. It is true too when the ring no longer goes back that far.
func (b *Bus) Missed(d time.Duration, match func(Event) bool) bool {
	b.mu.Lock()
	evs := b.orderedLocked()
	full := b.full
	b.mu.Unlock()
	from := time.Now().Add(-d)
	if full && len(evs) > 0 && evs[0].At.After(from) {
		return true
	}
	for _, ev := range evs {
		if ev.At.After(from) && match(ev) {
			return true
		}
	}
	return false
}

func (b *Bus) oldestLocked() uint64 {
	evs := b.orderedLocked()
	if len(evs) == 0 {
		return 0
	}
	return evs[0].Seq
}

func (b *Bus) orderedLocked() []Event {
	if !b.full {
		return append([]Event(nil), b.ring[:b.next]...)
	}
	return append(append([]Event(nil), b.ring[b.next:]...), b.ring[:b.next]...)
}

// Subscribers returns the number of live subscriptions (metrics, tests).
func (b *Bus) Subscribers() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}
