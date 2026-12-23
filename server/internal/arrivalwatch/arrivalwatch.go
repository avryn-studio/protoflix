// Package arrivalwatch calls whoever waits for a title each time the catalogue
// may have gained one (ADR 0071): what a file came from does not matter, only
// that the catalogue changed. It knows neither titles nor accounts: each one
// it calls asks the catalogue what it waits for (catalog.Service.Held).
//
// The « Demandes » module is the first, the wishes the second (app/wishes.go).
package arrivalwatch

import (
	"context"
	"sync"
	"time"

	"protoflix/server/internal/events"
)

const (
	quiet  = 2 * time.Second  // a burst of changes is looked at once, when it is over
	atMost = 30 * time.Second // or this long after it began
	every  = time.Hour        // rights that changed, an event missed
)

// Watcher follows the catalogue.
type Watcher struct {
	bus  *events.Bus
	poke chan struct{}

	mu    sync.Mutex
	calls []func(context.Context)

	quiet, atMost, every time.Duration
}

// New returns a watcher; Run starts it.
func New(bus *events.Bus) *Watcher {
	return &Watcher{bus: bus, poke: make(chan struct{}, 1), quiet: quiet, atMost: atMost, every: every}
}

// Add gives one more to call. Calls are made one after the other, never two at a time.
func (w *Watcher) Add(f func(context.Context)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, f)
}

// Poke asks for a look soon, without a change of the catalogue. It never waits.
func (w *Watcher) Poke() {
	select {
	case w.poke <- struct{}{}:
	default:
	}
}

// Run looks once, then after each change, until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for ctx.Err() == nil {
		var sub *events.Subscription
		var evs <-chan events.Event
		if w.bus != nil {
			sub, _, _ = w.bus.Subscribe(0)
			evs = sub.C()
		}
		// At the start, and after being dropped for falling behind: what was missed is caught here.
		w.look(ctx)
		w.follow(ctx, evs)
		if sub != nil {
			sub.Close()
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (w *Watcher) follow(ctx context.Context, evs <-chan events.Event) {
	tick := time.NewTicker(w.every)
	defer tick.Stop()
	var due <-chan time.Time
	var first time.Time
	soon := func() {
		now := time.Now()
		if due == nil {
			first = now
		}
		due = time.After(max(0, min(w.quiet, w.atMost-now.Sub(first))))
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-evs:
			if !ok {
				return
			}
			if ev.Topic == "catalog" && ev.Type == "changed" {
				soon()
			}
		case <-w.poke:
			soon()
		case <-due:
			due = nil
			w.look(ctx)
		case <-tick.C:
			w.look(ctx)
		}
	}
}

func (w *Watcher) look(ctx context.Context) {
	w.mu.Lock()
	calls := w.calls
	w.mu.Unlock()
	for _, f := range calls {
		if ctx.Err() != nil {
			return
		}
		f(ctx)
	}
}
