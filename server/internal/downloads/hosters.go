package downloads

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/debrid/remote"
)

const (
	// hostersMaxAge: the provider's list barely changes, but a host's state
	// does within the day; asking is one call out of the server, without the
	// account.
	hostersMaxAge = time.Hour
	// hostersRetry: after a failure, asked again a little later, not at once.
	hostersRetry = 10 * time.Minute
	// hostersWait bounds the question: a person is adding a link.
	hostersWait = 5 * time.Second
)

// hosterOf says whether a link goes to the debrid provider: its machine, or
// one of its parents (www.trbt.cc is trbt.cc's), is a domain of a file host
// the provider lists and serves now. A host it lists as down, or does not
// list, is fetched directly. Only while the provider has never given its list
// does the server's fixed one stand in.
func (s *Service) hosterOf(ctx context.Context, raw string) bool {
	domains := s.hosterDomains(ctx)
	if domains == nil {
		return hosterLink(raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := remote.CleanDomain(u.Hostname())
	if h == "" {
		return false
	}
	for {
		if up, ok := domains[h]; ok {
			return up
		}
		i := strings.IndexByte(h, '.')
		if i < 0 || !strings.Contains(h[i+1:], ".") {
			return false // never a bare top-level domain
		}
		h = h[i+1:]
	}
}

// hosterDomains is the provider's list, asked again after hostersMaxAge: each
// domain, true when its host is served. Nil while the provider has never
// answered; after a failure, the last answer stays.
func (s *Service) hosterDomains(ctx context.Context) map[string]bool {
	m, _, _ := s.hostersNow(ctx)
	return m
}

// hostersNow is hosterDomains with the list itself and when it was answered.
func (s *Service) hostersNow(ctx context.Context) (map[string]bool, []debrid.Hoster, time.Time) {
	s.mu.RLock()
	m, list, at, checked, p, gen := s.hosters, s.hosterList, s.hostersAt, s.hostersCheckedAt, s.provider, s.providerGen
	s.mu.RUnlock()
	now := s.now()
	if !at.IsZero() && now.Sub(at) < hostersMaxAge {
		return m, list, checked
	}
	l, ok := p.(debrid.HosterLister)
	if !ok {
		return m, list, checked
	}
	limited, cancel := context.WithTimeout(ctx, hostersWait)
	defer cancel()
	answer, err := l.Hosters(limited)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.providerGen != gen { // changed meanwhile: its list is not this one
		return s.hosters, s.hosterList, s.hostersAt
	}
	if err != nil {
		s.log.WarnContext(ctx, "downloads: the debrid provider did not list its hosts; the last list stays", "error", err)
		s.hostersAt = now.Add(hostersRetry - hostersMaxAge) // asked again in hostersRetry
		return s.hosters, s.hosterList, s.hostersCheckedAt
	}
	fresh := map[string]bool{}
	kept := make([]debrid.Hoster, 0, len(answer))
	for _, h := range answer {
		var ds []string
		for _, d := range h.Domains {
			if d = remote.CleanDomain(d); d != "" {
				// A domain two hosts share is served if either is.
				fresh[d] = fresh[d] || !h.Down
				ds = append(ds, d)
			}
		}
		if len(ds) > 0 {
			kept = append(kept, debrid.Hoster{Name: h.Name, Domains: ds, Down: h.Down})
		}
	}
	s.hosters, s.hosterList, s.hostersAt, s.hostersCheckedAt = fresh, kept, now, now
	return fresh, kept, now
}

// HosterView is one host of the debrid provider, for the downloads page.
type HosterView struct {
	Name      string   `json:"name"`
	Domains   []string `json:"domains"`
	Available bool     `json:"available"`
}

// HostersView is the provider's list of file hosts (DebridHosters): the
// unavailable first. CheckedAt is nil while the provider has never answered,
// and then the list is empty.
type HostersView struct {
	Provider  string       `json:"provider"`
	CheckedAt *time.Time   `json:"checked_at"`
	Hosters   []HosterView `json:"hosters"`
}

// Hosters is the debrid provider's list of file hosts and their state, for
// the downloads page: a link whose host is down goes direct, and the page says
// so before it is pasted. Public facts, the account is not needed. Empty
// without the debrid module.
func (s *Service) Hosters(ctx context.Context) HostersView {
	v := HostersView{Provider: "megadebrid", Hosters: []HosterView{}}
	if !s.isDebridOn() {
		return v
	}
	_, list, at := s.hostersNow(ctx)
	if list == nil {
		return v
	}
	t := at
	v.CheckedAt = &t
	for _, h := range list {
		v.Hosters = append(v.Hosters, HosterView{Name: h.Name, Domains: h.Domains, Available: !h.Down})
	}
	slices.SortStableFunc(v.Hosters, func(a, b HosterView) int {
		if a.Available != b.Available {
			if a.Available {
				return 1
			}
			return -1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return v
}
