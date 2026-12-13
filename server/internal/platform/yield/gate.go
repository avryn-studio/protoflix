package yield

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Gate holds the heavy tasks while it is closed. A nil Gate is open.
type Gate struct {
	mu      sync.Mutex
	closed  bool
	changed chan struct{}
	inside  int
}

func newGate() *Gate { return &Gate{changed: make(chan struct{})} }

// Open says whether heavy tasks may run now.
func (g *Gate) Open() bool {
	open, _ := g.State()
	return open
}

// State is Open, with a channel closed when it changes (nil: never).
func (g *Gate) State() (bool, <-chan struct{}) {
	if g == nil {
		return true, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.closed, g.changed
}

func (g *Gate) set(open bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed == !open {
		return
	}
	g.closed = !open
	close(g.changed)
	g.changed = make(chan struct{})
}

// Enter says a heavy task runs; leave when it is over.
func (g *Gate) Enter() (leave func()) {
	if g == nil {
		return func() {}
	}
	g.mu.Lock()
	g.inside++
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.inside--
			g.mu.Unlock()
		})
	}
}

func (g *Gate) working() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inside > 0
}

type gateKey struct{}

// WithGate gives g to what runs under the context it returns.
func WithGate(ctx context.Context, g *Gate) context.Context {
	if g == nil {
		return ctx
	}
	return context.WithValue(ctx, gateKey{}, g)
}

// GateOf is the context's gate, nil without one.
func GateOf(ctx context.Context) *Gate {
	g, _ := ctx.Value(gateKey{}).(*Gate)
	return g
}

// Wait returns once the context's gate is open, after atMost in any case (0:
// no bound), or with ctx's error.
func Wait(ctx context.Context, atMost time.Duration) error {
	g := GateOf(ctx)
	var over <-chan time.Time
	if atMost > 0 && g != nil {
		t := time.NewTimer(atMost)
		defer t.Stop()
		over = t.C
	}
	for {
		open, changed := g.State()
		if open {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-over:
			return ctx.Err()
		case <-changed:
		}
	}
}

// Timeout is context.WithTimeout on a clock that stops while held says so: work
// made to wait is not late.
func Timeout(ctx context.Context, d time.Duration, held func() bool) (context.Context, context.CancelFunc) {
	if held == nil {
		return context.WithTimeout(ctx, d)
	}
	in, cancel := context.WithCancel(ctx)
	out := &heldContext{Context: in}
	go func() {
		step := min(d/4+time.Millisecond, time.Second)
		t := time.NewTicker(step)
		defer t.Stop()
		last, left := time.Now(), d
		for {
			select {
			case <-in.Done():
				return
			case now := <-t.C:
				if !held() {
					left -= now.Sub(last)
				}
				last = now
				if left <= 0 {
					out.late.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	return out, cancel
}

// Held is what Timeout asks for a task of the context's gate; nil without one.
func Held(ctx context.Context) func() bool {
	g := GateOf(ctx)
	if g == nil {
		return nil
	}
	return func() bool { return !g.Open() }
}

type heldContext struct {
	context.Context
	late atomic.Bool
}

func (c *heldContext) Err() error {
	err := c.Context.Err()
	if err != nil && c.late.Load() {
		return context.DeadlineExceeded
	}
	return err
}
