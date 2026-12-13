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
	domains, list, _ := s.hostersNow(ctx)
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
	if up, ok := listed(domains, h); ok {
		return up
	}
	_, up := mirrorOf(list, h)
	return up
}

// listed finds the machine, or one of its parents, among the provider's domains.
func listed(domains map[string]bool, h string) (up, ok bool) {
	d, ok := listedDomain(domains, h)
	return domains[d], ok
}

// listedDomain is which of them it is.
func listedDomain(domains map[string]bool, h string) (string, bool) {
	for {
		if _, ok := domains[h]; ok {
			return h, true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 || !strings.Contains(h[i+1:], ".") {
			return "", false // never a bare top-level domain
		}
		h = h[i+1:]
	}
}

// mirrorMinName: a shorter name ("mega", "send") is too common to say that
// two domains are the same host.
const mirrorMinName = 6

// mirrorOf is a host's other domain: file hosts move to new top-level domains
// faster than the provider's list (dailyuploads.vip on 2026-12-11, listed only
// as dailyuploads.net and .io, the same file under each). A machine whose name
// before its top-level domain is exactly the name of one listed host's
// two-part domain is that host; the domain returned is the listed one, to give
// the provider. Two hosts with that name: none.
func mirrorOf(list []debrid.Hoster, h string) (string, bool) {
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return "", false
	}
	name := labels[len(labels)-2]
	if len(name) < mirrorMinName {
		return "", false
	}
	var found string
	var up bool
	hosts := 0
	for _, ho := range list {
		for _, d := range ho.Domains {
			if parts := strings.Split(d, "."); len(parts) == 2 && parts[0] == name {
				found, up = d, !ho.Down
				hosts++
				break
			}
		}
	}
	if hosts != 1 {
		return "", false
	}
	return found, up
}

// providerLink is the link to give the debrid provider: a host's unlisted
// domain becomes its listed one (mirrorOf), the rest of the link kept.
func (s *Service) providerLink(ctx context.Context, raw string) string {
	domains, list, _ := s.hostersNow(ctx)
	if domains == nil {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	h := remote.CleanDomain(u.Hostname())
	if h == "" {
		return raw
	}
	if _, ok := listed(domains, h); ok {
		return raw
	}
	d, _ := mirrorOf(list, h)
	if d == "" {
		return raw
	}
	if p := u.Port(); p != "" {
		d += ":" + p
	}
	u.Host = d
	return u.String()
}

// hosterName is how the provider names the host of a domain, else the domain.
// From the list already there: nothing is asked.
func (s *Service) hosterName(domain string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, h := range s.hosterList {
		if slices.Contains(h.Domains, domain) {
			return h.Name
		}
	}
	return domain
}

// hostersNow is the provider's list, asked again after hostersMaxAge: each
// domain, true when its host is served, with the list itself and when it was
// answered. Nil while the provider has never answered; after a failure, the
// last answer stays.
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
			kept = append(kept, debrid.Hoster{Name: h.Name, Domains: ds, Down: h.Down, Quota: h.Quota})
		}
	}
	s.hosters, s.hosterList, s.hostersAt, s.hostersCheckedAt = fresh, kept, now, now
	return fresh, kept, now
}

// HosterView is one host of the debrid provider, for the downloads page.
type HosterView struct {
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
	// Available: the provider's list says it serves it, so its links go to it.
	Available bool        `json:"available"`
	State     HosterState `json:"state"`
	// When this server last received a file from it, and was last refused.
	ServedAt  *time.Time `json:"served_at"`
	RefusedAt *time.Time `json:"refused_at"`
	// Quota: nil when the provider does not say.
	Quota *QuotaView `json:"quota"`
	// UsedToday: bytes this server received from it today; nothing is known of
	// what the account did elsewhere.
	UsedToday int64 `json:"used_today"`
}

// QuotaView is what an account may fetch from a host; BytesPerDay is nil when unlimited.
type QuotaView struct {
	Unlimited   bool   `json:"unlimited"`
	BytesPerDay *int64 `json:"bytes_per_day"`
}

// HostersView is the provider's list of file hosts (DebridHosters): the
// unavailable first, then those that worked lately. CheckedAt is nil while the provider has never answered,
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
	facts := map[string]HosterFact{}
	seen, err := s.o.Store.HosterFacts(ctx, "megadebrid", s.today())
	if err != nil {
		s.log.WarnContext(ctx, "downloads: what was seen of the hosts", "error", err)
	}
	for _, f := range seen {
		facts[f.Domain] = f
	}
	now := s.now()
	for _, h := range list {
		w := HosterView{Name: h.Name, Domains: h.Domains, Available: !h.Down}
		for _, d := range h.Domains {
			f := facts[d]
			w.ServedAt, w.RefusedAt = later(w.ServedAt, f.ServedAt), later(w.RefusedAt, f.RefusedAt)
			w.UsedToday += f.UsedToday
		}
		w.State = hosterState(h.Down, w.ServedAt, w.RefusedAt, now)
		if h.Quota != nil {
			w.Quota = &QuotaView{Unlimited: h.Quota.Unlimited}
			if !h.Quota.Unlimited {
				n := h.Quota.BytesPerDay
				w.Quota.BytesPerDay = &n
			}
		}
		v.Hosters = append(v.Hosters, w)
	}
	order := map[HosterState]int{HosterRefusedState: 0, HosterDown: 1, HosterWorking: 2, HosterAnnounced: 3}
	slices.SortStableFunc(v.Hosters, func(a, b HosterView) int {
		if c := order[a.State] - order[b.State]; c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return v
}
