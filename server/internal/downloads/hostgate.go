package downloads

import (
	"net/url"
	"strings"
	"sync"
	"time"
)

// A server that limits connections counts every download together: on
// 2026-12-12, one file came over four without a refusal, a second beside it
// had both refused within the minute. What it takes is therefore learnt by
// server, and shared between the downloads that come from it.

const (
	// gateCalm: without a refusal for this long, one more is tried.
	gateCalm = time.Minute
	// gateCalmMax: each refusal of one more doubles that wait, up to this.
	gateCalmMax = 16 * time.Minute
	// gateKept: how long a server nothing comes from is remembered.
	gateKept = time.Hour
)

// hostGate is how many requests one server takes at once.
type hostGate struct {
	mu sync.Mutex
	// limit is what it takes, as known; 0 while it has refused nothing.
	limit int
	// open requests, and the downloads they are for.
	open, active int
	// calm is waited before one more is tried, from changed on.
	calm    time.Duration
	changed time.Time
	climbed bool // the last change was one more
	idle    time.Time
	// first is the wait before the first try of one more (tests shorten it).
	first time.Duration
}

// join counts a download in, until leave.
func (g *hostGate) join() {
	g.mu.Lock()
	g.active++
	g.mu.Unlock()
}

func (g *hostGate) leave() {
	g.mu.Lock()
	g.active--
	g.idle = time.Now()
	g.mu.Unlock()
}

// take opens one more request for a download that has own of them, out of want
// at most. Its first is never held back: each download goes on, if slowly.
// The rest is shared evenly. A true answer is followed by done or refused.
func (g *hostGate) take(own, want int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.limit > 0 && time.Since(g.changed) >= g.calm {
		g.limit, g.changed, g.climbed = g.limit+1, time.Now(), true
		if g.limit >= want*max(g.active, 1) { // all that is asked for: nothing is limited
			g.limit = 0
		}
	}
	if own > 0 && g.limit > 0 {
		share := (g.limit + g.active - 1) / max(g.active, 1)
		if g.open >= g.limit || own >= share {
			return false
		}
	}
	if own >= want {
		return false
	}
	g.open++
	return true
}

func (g *hostGate) done() {
	g.mu.Lock()
	g.open--
	g.mu.Unlock()
}

// refused ends a request the server turned down for being one too many: it
// takes those still open, no more. It returns how many, and the limit kept.
func (g *hostGate) refused() (others, limit int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.open--
	if n := max(g.open, 1); g.limit == 0 || n < g.limit {
		g.limit = n
	}
	switch {
	case g.climbed:
		g.calm = min(2*g.calm, gateCalmMax)
	case g.calm == 0:
		g.calm = g.first
	}
	g.climbed, g.changed = false, time.Now()
	return g.open, g.limit
}

// busy is how many requests are open.
func (g *hostGate) busy() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open
}

// known is the limit the server set, 0 when it set none.
func (g *hostGate) known() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.limit
}

func (g *hostGate) forgotten() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active == 0 && time.Since(g.idle) > gateKept
}

// gateOf is the gate of a link's server, joined.
func (s *Service) gateOf(link string) *hostGate {
	host := link
	if u, err := url.Parse(link); err == nil {
		host = strings.ToLower(u.Host)
	}
	s.gatesMu.Lock()
	defer s.gatesMu.Unlock()
	for h, g := range s.gates {
		if h != host && g.forgotten() {
			delete(s.gates, h)
		}
	}
	g := s.gates[host]
	if g == nil || g.forgotten() {
		first := s.gateFirst
		if first == 0 {
			first = gateCalm
		}
		g = &hostGate{first: first}
		if s.gates == nil {
			s.gates = map[string]*hostGate{}
		}
		s.gates[host] = g
	}
	g.join()
	return g
}
