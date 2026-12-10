package transcoding

import (
	"log/slog"
	"math"
	"time"
)

// A limit that follows what each chain really gives (roadmap, « Limite qui
// suit la température »): a conversion working, not paused ahead of its
// player, runs as fast as its chain lets it. When one is measured under
// real time (slowBelow) over paceSure, its chain is short of time (heat, a thermal
// limit, a source heavier than the bench's): that chain takes no one more
// until it is back to speed. Its own conversions go on. The temperature is
// not read: sensors are not always there, the speed always is. On the N100,
// eight Heart held 1.01 to 1.04 times with the case at 58 °C (2026-12-01).

// Variables, so that tests can shrink the times.
var (
	// slowBelow: under real time, a working conversion falls behind its
	// player; its chain has no time left for another.
	slowBelow = 1.0
	// paceSettle: a run's first seconds (FFmpeg starting, the first
	// segment) are not measured.
	paceSettle = 10 * time.Second
	// paceSure: measured this long under slowBelow, the chain is short.
	paceSure = 20 * time.Second
)

// notePace measures a run's speed while it works, and says when its chain
// becomes short or is back to speed. Not a run that follows a file still
// arriving (Follow): it waits for the file, not for its chain.
func (m *Manager) notePace(e *entry, run Run, paused bool) {
	now := time.Now()
	pos := run.Offset() + run.Position()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !e.encode || e.released || e.follow || paused || run.Position() <= 0 || now.Sub(e.started) < paceSettle {
		e.pace.reset()
		m.setSlow(e, false, 0)
		return
	}
	e.pace.add(now, pos)
	sp, span := e.pace.speed()
	m.setSlow(e, span >= paceSure && sp < slowBelow, sp)
}

// setSlow, under mu, marks e, and says it once each way.
func (m *Manager) setSlow(e *entry, slow bool, speed float64) {
	if e.slow == slow {
		return
	}
	e.slow = slow
	chain := e.chain
	if chain == "" {
		chain = m.hardware.Name
	}
	if e.cpu {
		chain = ChainProcessor
	}
	if slow {
		m.o.Logger.Info("transcoding: a conversion slows down, its chain takes no one more until it is back to speed",
			slog.String("chain", chain), slog.Float64("speed", math.Round(speed*100)/100))
	} else {
		m.o.Logger.Info("transcoding: back to speed, its chain takes viewers again", slog.String("chain", chain))
	}
}

// cardSlow says, under mu, whether a conversion on the one chain (chain "",
// the card or, without one, the processor) is short; chainSlow, one on
// chain. A hybrid one apart (the processor decodes it), and one put all on
// the processor beside the card (cpu).
func (m *Manager) cardSlow() bool {
	for _, e := range m.sessions {
		if e.slow && e.chain == "" && !e.cpu && !e.hybrid && !e.ended() {
			return true
		}
	}
	return false
}

func (m *Manager) chainSlow(chain string) bool {
	for _, e := range m.sessions {
		if e.slow && e.chain == chain && !e.hybrid && !e.ended() {
			return true
		}
	}
	return false
}

// processorSlow says, under mu, whether a conversion all on the processor is
// short.
func (m *Manager) processorSlow() bool {
	for _, e := range m.sessions {
		if e.slow && (e.cpu || e.chain == ChainProcessor) && !e.ended() {
			return true
		}
	}
	return false
}
