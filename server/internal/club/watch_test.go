package club

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/modules/repo"
)

func TestWatch(t *testing.T) {
	s, _, clock := newService(t)
	var relayUp atomic.Bool
	relayUp.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			if relayUp.Load() {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.WriteHeader(http.StatusBadGateway)
		case "/root.json":
			_, _ = w.Write([]byte(`{"payload":"e30=","key_id":"00","signature":"AA=="}`)) // not signed by the key
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	pub, _, _ := ed25519.GenerateKey(nil)
	wt := &Watch{S: s, IndexURL: srv.URL, Key: pub, RelayURL: srv.URL, Every: 5 * time.Minute, HTTP: srv.Client()}

	wt.Once(t.Context())
	list, events, err := s.Services(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ServiceStatus{}
	for _, st := range list {
		got[st.ID] = st
	}
	if len(list) != 3 || list[0].ID != ServiceAccounts || !got[ServiceAccounts].Up || !got[ServiceRelay].Up || got[ServiceRepo].Up {
		t.Fatalf("first round: %+v", list)
	}
	if got[ServiceRepo].Detail != "racine refusée" || len(events) != 3 {
		t.Fatalf("repo %q, %d events", got[ServiceRepo].Detail, len(events))
	}

	// the same state again: no new event, since unchanged
	since := got[ServiceRelay].Since
	clock.add(5 * time.Minute)
	wt.Once(t.Context())
	list, events, _ = s.Services(t.Context())
	if len(events) != 3 || !list[2].Since.Equal(since) || !list[2].Checked.After(since) {
		t.Fatalf("unchanged round: %d events, %+v", len(events), list[2])
	}

	// the relay goes down: one event, a new since
	relayUp.Store(false)
	clock.add(5 * time.Minute)
	wt.Once(t.Context())
	list, events, _ = s.Services(t.Context())
	if list[2].Up || list[2].Detail != "répond 502" || len(events) != 4 || events[0].ID != ServiceRelay || events[0].Up {
		t.Fatalf("relay down: %+v, %+v", list[2], events[0])
	}

	// the accounts service stopped for an hour: recorded as down from its last check
	last := list[0].Checked
	clock.add(time.Hour)
	if err := wt.restarted(t.Context()); err != nil {
		t.Fatal(err)
	}
	wt.Once(t.Context())
	list, events, _ = s.Services(t.Context())
	if !list[0].Up || !list[0].Since.Equal(clock.now()) || events[1].ID != ServiceAccounts || events[1].Up || !events[1].At.Equal(last) {
		t.Fatalf("restart: %+v, %+v", list[0], events[:2])
	}
}

func TestWatchCatalog(t *testing.T) {
	s, _, clock := newService(t)
	rootPub, rootKey, _ := ed25519.GenerateKey(nil)
	relPub, relKey, _ := ed25519.GenerateKey(nil)
	ixPub, ixKey, _ := ed25519.GenerateKey(nil)
	rootDoc, err := repo.SignRoot(repo.Root{Version: 1, ReleaseKeys: []string{repo.FormatKey(relPub)}, IndexKeys: []string{repo.FormatKey(ixPub)}}, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("ab", 32)
	def := `{"protocol":1,"id":"subtitles.demo","version":"1.0.0","name":"Démo","description":"Des sous-titres.","category":"metadata","support":"experimental","program":"demo",` +
		`"capabilities":{"network_hosts":[{"host":"api.example.org","why":"la recherche"}]},"settings":[{"key":"k","label":"Clé","type":"secret","required":true}]}`
	rel, err := repo.SignRelease(repo.Release{ID: "subtitles.demo", Sequence: 3, Version: "1.0.0", Definition: json.RawMessage(def),
		Platforms: map[string]repo.Artifact{"linux/amd64": {Size: 1234, SHA256: digest, Tree: digest}}}, relKey)
	if err != nil {
		t.Fatal(err)
	}
	ixDoc, err := repo.SignIndex(repo.Index{Version: 7, Expires: clock.now().Add(48 * time.Hour), Releases: []json.RawMessage{rel}}, ixKey)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/root.json":
			_, _ = w.Write(rootDoc)
		case "/index.json":
			_, _ = w.Write(ixDoc)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if s.Catalog() != nil {
		t.Fatal("a catalogue before the first round")
	}
	(&Watch{S: s, IndexURL: srv.URL, Key: rootPub, HTTP: srv.Client()}).Once(t.Context())
	c := s.Catalog()
	if c == nil || c.Index != 7 || len(c.Modules) != 1 {
		t.Fatalf("catalogue: %+v", c)
	}
	m := c.Modules[0]
	if m.Name != "Démo" || m.Sequence != 3 || m.Category != "metadata" || len(m.Hosts) != 1 || m.Hosts[0].Why != "la recherche" ||
		len(m.Settings) != 1 || m.Settings[0].Type != "secret" || !m.Settings[0].Required || m.Platforms["linux/amd64"] != 1234 || m.Raw || m.Configured != nil {
		t.Fatalf("module: %+v", m)
	}
	list, _, _ := s.Services(t.Context())
	if len(list) != 2 || !list[1].Up {
		t.Fatalf("repo not up: %+v", list)
	}
}
