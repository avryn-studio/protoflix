package transcoding

import (
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// leadRun is a run whose position the test sets, and that may be held.
type leadRun struct {
	Run
	pos  time.Duration
	held bool
	done chan struct{}
}

func (r *leadRun) Offset() time.Duration   { return 0 }
func (r *leadRun) Position() time.Duration { return r.pos }
func (r *leadRun) Done() <-chan struct{}   { return r.done }
func (r *leadRun) Speed() float64          { return 1 }
func (r *leadRun) Pause()                  { r.held = true }
func (r *leadRun) Resume()                 { r.held = false }

// Those well ahead are held while one is short, and go on once it has enough
// or they come near their own player; the same run is not held again at once.
func TestWhoWaitsGoesFirst(t *testing.T) {
	m, _ := releaseManager(t, 4, 1, time.Minute)
	add := func(lead time.Duration) (*entry, *leadRun) {
		r := &leadRun{pos: lead, done: make(chan struct{})}
		// Its player stands still at 0: its lead is its position.
		e := &entry{encode: true, releasable: true, shown: true, run: r, clientKnown: true, clientStill: true}
		m.mu.Lock()
		m.sessions[id.New()] = e
		m.mu.Unlock()
		return e, r
	}
	far, farRun := add(40 * time.Second)
	_, midRun := add(22 * time.Second)
	_, newRun := add(0)
	waits, waitsRun := add(70 * time.Second)
	waits.waits = true // held already, far ahead: not ours to let go
	t.Cleanup(func() {
		m.mu.Lock()
		clear(m.sessions)
		m.mu.Unlock()
	})
	look := func(far, mid, fresh bool) {
		t.Helper()
		m.mu.Lock()
		m.favourLocked()
		m.mu.Unlock()
		if farRun.held != far || midRun.held != mid || newRun.held != fresh || waitsRun.held {
			t.Fatalf("held: far %v, middle %v, new %v, waiting %v", farRun.held, midRun.held, newRun.held, waitsRun.held)
		}
	}
	look(true, false, false)
	newRun.pos = 15 * time.Second // past short, not yet enough
	look(true, false, false)
	farRun.pos = 17 * time.Second // its own player comes near
	look(false, false, false)
	farRun.pos = 24 * time.Second // and not held again at once
	look(false, false, false)
	farRun.pos = 30 * time.Second
	look(true, false, false)
	newRun.pos = 20 * time.Second
	look(false, false, false)

	// One whose file is still arriving holds nobody, nor is it held.
	newRun.pos = 0
	m.mu.Lock()
	for _, e := range m.sessions {
		if e.run == Run(newRun) {
			e.follow = true
		}
	}
	m.mu.Unlock()
	look(false, false, false)

	// Held, it is not taken for slow.
	m.mu.Lock()
	far.held = farRun
	if !far.heldBack(farRun) || far.heldBack(newRun) {
		t.Error("heldBack mixes the runs up")
	}
	m.mu.Unlock()
}
