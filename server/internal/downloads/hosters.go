package downloads

import (
	"context"
	"net/url"
	"strings"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/debrid/remote"
)

const (
	// hostersMaxAge: the provider's list changes slowly, and asking is a call
	// out of the server.
	hostersMaxAge = 24 * time.Hour
	// hostersRetry: after a failure, asked again a little later, not at once.
	hostersRetry = 10 * time.Minute
	// hostersWait bounds the question: a person is adding a link.
	hostersWait = 5 * time.Second
)

// hosterOf says whether a link is a file host's: the fixed list, or the
// domains the debrid provider says it unlocks, the link's machine or any of
// its parents (www.trbt.cc is trbt.cc's).
func (s *Service) hosterOf(ctx context.Context, raw string) bool {
	if hosterLink(raw) {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := remote.CleanDomain(u.Hostname())
	if h == "" {
		return false
	}
	domains := s.hosterDomains(ctx)
	for {
		if domains[h] {
			return true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 || !strings.Contains(h[i+1:], ".") {
			return false // never a bare top-level domain
		}
		h = h[i+1:]
	}
}

// hosterDomains is the provider's list, asked again once a day.
func (s *Service) hosterDomains(ctx context.Context) map[string]bool {
	s.mu.RLock()
	m, at, p, gen := s.hosters, s.hostersAt, s.provider, s.providerGen
	s.mu.RUnlock()
	now := s.now()
	if !at.IsZero() && now.Sub(at) < hostersMaxAge {
		return m
	}
	l, ok := p.(debrid.HosterLister)
	if !ok {
		return m
	}
	limited, cancel := context.WithTimeout(ctx, hostersWait)
	defer cancel()
	list, err := l.Hosters(limited)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.providerGen != gen { // changed meanwhile: its list is not this one
		return s.hosters
	}
	if err != nil {
		s.log.WarnContext(ctx, "downloads: the debrid provider did not list its hosts; the server's own list stays", "error", err)
		s.hostersAt = now.Add(hostersRetry - hostersMaxAge)
		return s.hosters
	}
	fresh := map[string]bool{}
	for _, h := range list {
		for _, d := range h.Domains {
			if d = remote.CleanDomain(d); d != "" {
				fresh[d] = true
			}
		}
	}
	s.hosters, s.hostersAt = fresh, now
	return fresh
}
