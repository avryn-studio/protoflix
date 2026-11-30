package downloads

import (
	"context"
	"errors"
	"testing"

	"protoflix/server/internal/debrid"
)

// listingDebrid says which hosts it unlocks, as Mega-Debrid's getHostersList.
type listingDebrid struct {
	fakeDebrid
	calls *int
	err   error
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
		{Name: "turbobit", Domains: []string{"turbobit.net", "TRBT.cc", "turb.to"}},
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
		"https://1fichier.com/?abc":              "debrid", // the fixed list still counts
		"https://cdn.example.cc/Film.mkv":        "direct", // "cc" was refused
		"https://cdn.example.org/Film%20(1).mkv": "direct",
		"https://trbt.cc.evil.example/x":         "direct",
	} {
		if got := e.routeOf(src); got != want {
			t.Errorf("%s: %s, want %s", src, got, want)
		}
	}
	if calls != 1 {
		t.Errorf("the provider was asked %d times, not once for the day", calls)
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
