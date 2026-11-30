package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/outbound"
)

func client(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	hc := outbound.New(outbound.Options{Hosts: []string{u.Host}, AllowHTTP: true, AllowPrivate: true, UserAgent: "essai"})
	files := outbound.New(outbound.Options{AnyHost: true, AllowHTTP: true, AllowPrivate: true, MaxBody: maxCover, Stream: true})
	return New(Options{Agent: "essai", APIBase: srv.URL + "/ws/2", CoverBase: srv.URL, HTTP: hc, Files: files})
}

func TestSearch(t *testing.T) {
	var query string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("query")
		w.Write([]byte(`{"count":1,"releases":[{"id":"r1","score":100,"title":"Discovery","date":"2001-03-12","track-count":14,
			"artist-credit":[{"name":"Daft Punk"}],"release-group":{"id":"g1"}}]}`))
	})
	got, err := c.Search(context.Background(), `Mon "album": (bis)`, "AC/DC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "r1" || got[0].GroupID != "g1" || got[0].Artist != "Daft Punk" || got[0].Tracks != 14 || got[0].Date != "2001-03-12" || got[0].Score != 100 {
		t.Errorf("%+v", got)
	}
	if want := `release:"Mon \"album\"\: \(bis\)" AND artist:"AC\/DC"`; query != want {
		t.Errorf("query %s, want %s", query, want)
	}
	// No artist (a downloaded album named only by its folder): every album of that name.
	if _, err := c.Search(context.Background(), "Lova", " "); err != nil || query != `release:"Lova"` {
		t.Errorf("query %s, %v", query, err)
	}
}

func TestBusyIsNotAFailureOfTheAlbum(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":"busy"}`))
	})
	if _, err := c.Search(context.Background(), "a", "b"); !errors.Is(err, metadata.ErrUnavailable) {
		t.Errorf("%v", err)
	}
}

func TestCover(t *testing.T) {
	const good = "01234567-89ab-cdef-0123-456789abcdef"
	const none = "11111111-89ab-cdef-0123-456789abcdef"
	var asked []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if strings.Contains(r.URL.Path, none) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte("image"))
	})
	ctx := context.Background()
	b, err := c.Cover(ctx, "release-group", good)
	if err != nil || string(b) != "image" {
		t.Fatalf("%q %v", b, err)
	}
	if asked[0] != "/release-group/"+good+"/front-500" {
		t.Errorf("%v", asked)
	}
	if _, err := c.Cover(ctx, "release", none); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("no picture: %v", err)
	}
	n := len(asked)
	for _, bad := range []string{"../../etc/passwd", "x", good + "/../../secret"} {
		if _, err := c.Cover(ctx, "release", bad); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if _, err := c.Cover(ctx, "autre", good); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("kind: %v", err)
	}
	if len(asked) != n {
		t.Errorf("asked anyway: %v", asked[n:])
	}
}

func TestModuleIsOffUntilEnabled(t *testing.T) {
	m := &Module{Version: "1.0.0"}
	if m.Source() != nil {
		t.Error("off by default")
	}
	calls := 0
	m.OnConfigured = func(bool) { calls++ }
	m.Configure(context.Background(), true, map[string]any{"contact": "a@b.test"})
	if m.Source() == nil || calls != 1 || !strings.Contains(m.client.o.Agent, "ProtoFlix/1.0.0 ( a@b.test )") {
		t.Errorf("%+v", m.client)
	}
	m.Configure(context.Background(), true, nil)
	if strings.Contains(m.client.o.Agent, "@") {
		t.Errorf("no contact given: %s", m.client.o.Agent)
	}
	m.Configure(context.Background(), false, nil)
	if m.Source() != nil {
		t.Error("off again")
	}
}
