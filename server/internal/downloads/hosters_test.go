package downloads

import (
	"context"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/debrid"
)

// listingDebrid says which hosts it unlocks, as Mega-Debrid's getHostersList,
// and which it does not serve now.
type listingDebrid struct {
	fakeDebrid
	calls *int
	err   error
	// down: the hosts the provider says are unavailable.
	down map[string]bool
	// A function, as the module's provider has (remote.Provider): such a
	// value cannot be compared, which crashed the first version (2026-11-10).
	_ func()
}

func (l listingDebrid) Hosters(context.Context) ([]debrid.Hoster, error) {
	*l.calls++
	if l.err != nil {
		return nil, l.err
	}
	return []debrid.Hoster{
		{Name: "turbobit", Domains: []string{"turbobit.net", "TRBT.cc", "turb.to"}, Down: l.down["turbobit"]},
		{Name: "1Fichier", Domains: []string{"1fichier.com"}, Down: l.down["1fichier"]},
		{Name: "Rapidgator", Domains: []string{"rapidgator.net", "rg.to"}, Down: l.down["rapidgator"]},
		{Name: "bad", Domains: []string{"cc", "com.", "a b.net", ""}}, // never a whole top-level domain
	}, nil
}

func (e *env) routeOf(src string) string {
	e.t.Helper()
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: src, Library: e.lib.ID})
	if err != nil {
		e.t.Fatal(err)
	}
	return d.Route
}

// turbobit's short links (trbt.cc) are not in the server's fixed list: the
// provider's own list sends them to it (2026-11-10, a trbt.cc link went direct
// and hit the router's DNS block).
func TestTheProvidersHostsGoToIt(t *testing.T) {
	e := newEnv(t)
	calls := 0
	e.s.setProvider(listingDebrid{calls: &calls})
	if _, err := e.s.Connect(e.ctx, e.admin, "a", "b"); err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]string{
		"https://trbt.cc/hpk5u3h7mu01.html":      "debrid",
		"https://www.trbt.cc/x.html":             "debrid",
		"https://dl.turb.to/x":                   "debrid",
		"https://1fichier.com/?abc":              "debrid",
		"https://cdn.example.cc/Film.mkv":        "direct", // "cc" was refused
		"https://cdn.example.org/Film%20(1).mkv": "direct",
		"https://trbt.cc.evil.example/x":         "direct",
	} {
		if got := e.routeOf(src); got != want {
			t.Errorf("%s: %s, want %s", src, got, want)
		}
	}
	if calls != 1 {
		t.Errorf("the provider was asked %d times, not once for the hour", calls)
	}
	// Without the administrator's route for hosters, nothing is asked.
	off, on := false, true
	if _, err := e.s.SetRoutes(e.ctx, e.admin, &on, &off); err != nil {
		t.Fatal(err)
	}
	e.s.setProvider(listingDebrid{calls: &calls})
	calls = 0
	if got := e.routeOf("https://trbt.cc/y.html"); got != "direct" || calls != 0 {
		t.Errorf("route %s, %d calls", got, calls)
	}
}

// Only the hosts the provider lists and serves now go to it (2026-12-10): a
// host it says is down, or does not list, is downloaded directly, even when
// the server's fixed list names it.
func TestOnlyServedHostsGoToTheProvider(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	calls := 0
	e.s.setProvider(listingDebrid{calls: &calls, down: map[string]bool{"rapidgator": true}})
	if _, err := e.s.Connect(e.ctx, e.admin, "a", "b"); err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]string{
		"https://rapidgator.net/file/abc": "direct", // listed, down; in the fixed list too
		"https://rg.to/file/abc":          "direct",
		"https://uptobox.com/abc":         "direct", // fixed list only: not Mega-Debrid's
		"https://nitroflare.com/view/abc": "direct",
		"https://turbobit.net/abc.html":   "debrid", // listed and served
	} {
		if got := e.routeOf(src); got != want {
			t.Errorf("%s: %s, want %s", src, got, want)
		}
	}
	// The page sees the unavailable host first.
	v := e.s.Hosters(e.ctx)
	if v.CheckedAt == nil || !v.CheckedAt.Equal(now) || len(v.Hosters) != 3 {
		t.Fatalf("%+v", v)
	}
	if h := v.Hosters[0]; h.Name != "Rapidgator" || h.Available || len(h.Domains) != 2 {
		t.Errorf("first: %+v", h)
	}
	if h := v.Hosters[1]; h.Name != "1Fichier" || !h.Available {
		t.Errorf("second: %+v", h)
	}
	// An hour later, the provider is asked again and serves it again.
	e.s.mu.Lock() // the same provider, whose answer has changed: the list stays until its age
	e.s.provider = listingDebrid{calls: &calls}
	e.s.mu.Unlock()
	now = now.Add(hostersMaxAge + time.Minute)
	if got := e.routeOf("https://rapidgator.net/file/abc"); got != "debrid" {
		t.Errorf("back up: %s", got)
	}
	if calls != 2 {
		t.Errorf("asked %d times", calls)
	}
}

// The page's list is empty before the provider has answered, and without the
// debrid module.
func TestNoHostersWithoutAList(t *testing.T) {
	e := newEnv(t) // fakeDebrid lists nothing
	if v := e.s.Hosters(e.ctx); v.CheckedAt != nil || v.Hosters == nil || len(v.Hosters) != 0 {
		t.Errorf("%+v", v)
	}
	calls := 0
	e.s.setProvider(listingDebrid{calls: &calls})
	e.s.setDebrid(false)
	if v := e.s.Hosters(e.ctx); len(v.Hosters) != 0 || calls != 0 {
		t.Errorf("module off: %+v, %d calls", v, calls)
	}
}

func TestAProviderWithoutItsListLeavesTheServers(t *testing.T) {
	e := newEnv(t)
	calls := 0
	e.s.setProvider(listingDebrid{calls: &calls, err: errors.New("down")})
	if _, err := e.s.Connect(e.ctx, e.admin, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if got := e.routeOf("https://trbt.cc/x.html"); got != "direct" {
		t.Errorf("trbt.cc: %s", got)
	}
	if got := e.routeOf("https://turbobit.net/x.html"); got != "debrid" {
		t.Errorf("turbobit.net: %s", got)
	}
	if calls != 1 {
		t.Errorf("asked again at once after a failure: %d", calls)
	}
}

// A host's domain missing from the provider's list (dailyuploads.vip, listed
// only as .net and .io, 2026-12-11) goes to the provider under its listed
// domain; a short or shared name does not.
func TestAHostsOtherDomainGoesToTheProvider(t *testing.T) {
	list := []debrid.Hoster{
		{Name: "dailyuploads", Domains: []string{"dailyuploads.net", "dailyuploads.io"}},
		{Name: "Mega", Domains: []string{"mega.nz"}},
		{Name: "uploady", Domains: []string{"uploady.io"}},
		{Name: "uploady2", Domains: []string{"uploady.net"}},
		{Name: "katfile", Domains: []string{"katfile.com"}, Down: true},
	}
	for h, want := range map[string]string{
		"dailyuploads.vip":              "dailyuploads.net",
		"dl.dailyuploads.vip":           "dailyuploads.net",
		"mega.io":                       "", // too short a name
		"uploady.vip":                   "", // two hosts by that name
		"dailyuploads.vip.evil.example": "",
	} {
		got, _ := mirrorOf(list, h)
		if got != want {
			t.Errorf("%s: %q, want %q", h, got, want)
		}
	}
	if _, up := mirrorOf(list, "katfile.vip"); up {
		t.Error("a host the provider says is down went to it")
	}

	e := newEnv(t)
	calls := 0
	e.s.setProvider(listingDebrid{calls: &calls})
	if _, err := e.s.Connect(e.ctx, e.admin, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if got := e.routeOf("https://turbobit.vip/abc.html"); got != "debrid" {
		t.Errorf("turbobit.vip: %s", got)
	}
	if got, want := e.s.providerLink(e.ctx, "https://www.turbobit.vip/abc.html?x=1"), "https://turbobit.net/abc.html?x=1"; got != want {
		t.Errorf("link %s, want %s", got, want)
	}
	if got := e.s.providerLink(e.ctx, "https://trbt.cc/abc"); got != "https://trbt.cc/abc" {
		t.Errorf("a listed domain was changed: %s", got)
	}
}
