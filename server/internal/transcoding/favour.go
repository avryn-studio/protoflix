package transcoding

import (
	"log/slog"
	"time"
)

// Who waits goes first (Hardware.SharedTurns). A video engine that takes its
// conversions in equal turns gives a viewer who has just started, or jumped in
// the film, no more of it than one already far ahead. Measured on the gs101
// with four 4K films: a jump took up to 36 s, against 4 s with three
// (engine/ffmpeg/README.md, 2026-12-13). So while a conversion is short of
// lead, those with enough are held, as a conversion ahead of its player is.
//
// A conversion under favourShort of its player is short, until it has
// favourEnough; those past holdFrom are held, and go on at holdUntil at the
// latest, whoever still waits: nobody's film is spent on another's. The gaps
// keep them from being held and let go at every look.
const (
	favourShort  = 12 * time.Second
	favourEnough = 20 * time.Second
	holdFrom     = 25 * time.Second
	holdUntil    = 18 * time.Second
)

// favourEvery: how often the leads are looked at, while two share the engine.
// A variable, so that tests can shrink it.
var favourEvery = 250 * time.Millisecond

// favour starts the look at the leads, once, if the hardware needs it. It ends
// by itself when one conversion is left.
func (m *Manager) favour() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hardware.SharedTurns || m.favouring || m.ctx.Err() != nil || m.sharing() < 2 {
		return
	}
	m.favouring = true
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		t := time.NewTicker(favourEvery)
		defer t.Stop()
		for {
			select {
			case <-m.ctx.Done():
				return
			case <-t.C:
			}
			m.mu.Lock()
			m.favourLocked()
			if m.sharing() < 2 {
				m.favouring = false
				m.mu.Unlock()
				return
			}
			m.mu.Unlock()
		}
	}()
}

// sharing counts, under mu, the conversions on the card now.
func (m *Manager) sharing() int {
	n := 0
	for _, e := range m.sessions {
		if m.holdsPlace(e) {
			n++
		}
	}
	return n
}

// favourLocked holds and lets go, under mu.
func (m *Manager) favourLocked() {
	waiting := false
	for _, e := range m.sessions {
		// One that follows a file still arriving is never far ahead.
		if e.follow || e.closed || !m.holdsPlace(e) {
			e.short = false
			continue
		}
		lead := m.leadLocked(e)
		e.short = lead < favourShort || (e.short && lead < favourEnough)
		waiting = waiting || e.short
	}
	for _, e := range m.sessions {
		if e.run == nil || e.parked || e.closed || e.follow || !m.holdsPlace(e) {
			continue
		}
		p, ok := e.run.(Pauser)
		if !ok {
			continue
		}
		lead := m.leadLocked(e)
		switch held := e.heldBack(e.run); {
		case held && (!waiting || lead < holdUntil):
			e.held = nil
			p.Resume()
			m.o.Logger.Debug("transcoding: goes on, having let another first", slog.Duration("lead", lead.Round(time.Second)))
		case !held && !e.waits && waiting && lead > holdFrom && e.shown:
			e.held = e.run
			p.Pause()
			m.o.Logger.Debug("transcoding: held, another viewer waits", slog.Duration("lead", lead.Round(time.Second)))
		}
	}
}

// heldBack says, under mu, whether run is held for another viewer.
func (e *entry) heldBack(run Run) bool { return e.held != nil && e.held == run }
