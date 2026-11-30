package federation

import (
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// How a link's server was reached last (ADR 0050, §10): the page says it, so
// that a VPN, a Docker or a box that blocks shows where it does.

// Ways to the other server.
const (
	ViaDirect  = "direct"  // one of its addresses answered
	ViaReverse = "reverse" // through the connections it opened here
)

// LinkRoute is what is known of the way to a link's server since this
// server started.
type LinkRoute struct {
	Via      string     // ViaDirect or ViaReverse; empty: not reached yet
	Address  string     // the address that answered, for ViaDirect
	At       *time.Time // when it last answered
	FailedAt *time.Time // when a way to it last failed
	// Back: this server keeps connections open at the other one, which
	// reaches this server through them, whatever its own addresses.
	Back bool
}

type routeLog struct {
	mu sync.Mutex
	m  map[id.ID]LinkRoute
}

func (rl *routeLog) set(linkID id.ID, f func(*LinkRoute)) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if rl.m == nil {
		rl.m = map[id.ID]LinkRoute{}
	}
	r := rl.m[linkID]
	f(&r)
	rl.m[linkID] = r
}

func (rl *routeLog) get(linkID id.ID) LinkRoute {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return rl.m[linkID]
}

// Route says how a link's server is reached.
func (s *Service) Route(linkID id.ID) LinkRoute {
	r := s.routeLog.get(linkID)
	s.mu.Lock()
	o := s.out[linkID]
	s.mu.Unlock()
	if o != nil {
		o.mu.Lock()
		r.Back = o.spare > 0 || o.total > 0
		o.mu.Unlock()
	}
	return r
}

func (s *Service) routeWorked(linkID id.ID, via, addr string) {
	now := s.o.Now().UTC()
	s.routeLog.set(linkID, func(r *LinkRoute) {
		r.Via, r.Address, r.At = via, addr, &now
		if via == ViaReverse {
			r.Address = ""
		}
	})
}

func (s *Service) routeFailed(linkID id.ID) {
	now := s.o.Now().UTC()
	s.routeLog.set(linkID, func(r *LinkRoute) { r.FailedAt = &now })
}
