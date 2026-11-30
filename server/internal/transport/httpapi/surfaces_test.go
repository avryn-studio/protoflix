package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	modsqlstore "protoflix/server/internal/modules/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/surfaces"
	"protoflix/server/migrations"
)

type pageModule struct{}

func (pageModule) Surfaces() []surfaces.Decl {
	return []surfaces.Decl{{Module: "exemple.surfaces", Name: "missing", Placement: "home", Clients: map[string]bool{"tv": false, "web": true},
		Audience: surfaces.Everyone, RefreshS: 60, Icon: "sparkles", Label: map[string]string{"fr": "Ce qu'il me manque"}}}
}
func (pageModule) Render(_ context.Context, r surfaces.Request) (json.RawMessage, error) {
	return json.RawMessage(`{"title":"Manque","blocks":[{"type":"text","text":"` + r.Params["who"] + `"},
		{"type":"cards","shape":"square","items":[{"id":"a","title":"Logo","image":{"asset":"logo.png"},"progress":0.5,"live":true}]},
		{"type":"input","id":"up","clients":["web"],"field":{"key":"torrent","label":"Fichier","type":"file","accept":[".torrent"]},
		 "submit":{"label":"Envoyer","action":{"type":"invoke","action":"upload"}}}]}`), nil
}
func (pageModule) Action(_ context.Context, _ surfaces.Request, action string, v map[string]any) (json.RawMessage, error) {
	if f, ok := v["torrent"].(map[string]any); ok {
		return json.RawMessage(`{"type":"toast","text":"Reçu ` + f["name"].(string) + `"}`), nil
	}
	return json.RawMessage(`{"type":"toast","text":"Reçu"}`), nil
}
func (pageModule) Asset(_ context.Context, name string) ([]byte, string, error) {
	switch name {
	case "logo.png":
		return []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "image/png", nil
	case "fake.png": // says PNG, is a page
		return []byte("<html><script>alert(1)</script>"), "image/png", nil
	}
	return nil, "", surfaces.ErrNoAsset
}

func TestSurfaceRoutes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "s.db")
	mg, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mg.Up(ctx); err != nil {
		t.Fatal(err)
	}
	mg.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ident, err := identity.NewService(sqlstore.New(db), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2),
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := surfaces.New(surfaces.Options{Store: modsqlstore.New(db)})
	reg.Add(pageModule{})
	e := &idEnv{t: t, h: NewHandler(Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build:          buildinfo.Info{Version: "test"},
		Identity:       ident,
		Surfaces:       reg,
		LocalNetworks:  []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("10.0.0.0/8")},
		AllowedOrigins: []string{"http://localhost:5173"},
	})}
	cs := e.browserSession()
	get := func(path string, hdr ...string) *http.Response {
		h := map[string]string{}
		for i := 0; i+1 < len(hdr); i += 2 {
			h[hdr[i]] = hdr[i+1]
		}
		return e.do(req{method: "GET", path: path, origin: self, cookies: cs, header: h}).Result()
	}
	send := func(method, path, body string) *http.Response {
		return e.do(req{method: method, path: path, body: body, origin: self, cookies: cs, header: map[string]string{headerCSRF: csrfOf(cs)}}).Result()
	}
	body := func(r *http.Response, want int) string {
		t.Helper()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != want {
			t.Fatalf("status %d, want %d: %s", r.StatusCode, want, b)
		}
		return string(b)
	}

	expect(t, e.do(req{method: "GET", path: "/api/v1/surfaces?client=web", origin: self}), http.StatusUnauthorized, "")
	body(get("/api/v1/surfaces"), 400)
	body(get("/api/v1/surfaces?client=web&blocks=0"), 400)
	if b := body(get("/api/v1/surfaces?client=tv"), 200); !strings.Contains(b, `"surfaces":[]`) {
		t.Fatalf("off on the TV by default: %s", b)
	}
	if b := body(get("/api/v1/surfaces?client=web&blocks=1"), 200); !strings.Contains(b, `"label":"Ce qu'il me manque"`) {
		t.Fatalf("list: %s", b)
	}

	// The page: parameters as p.*, an ETag, 304 when unchanged; the module's
	// file became a path of this server.
	r := get("/api/v1/surfaces/exemple.surfaces/missing?client=web&p.who=Valentin")
	page := body(r, 200)
	if !strings.Contains(page, `"text":"Valentin"`) || !strings.Contains(page, `"/api/v1/surface-assets/exemple.surfaces/logo.png"`) ||
		!strings.Contains(page, `"refresh_s":60`) {
		t.Fatalf("page: %s", page)
	}
	etag := r.Header.Get("ETag")
	body(get("/api/v1/surfaces/exemple.surfaces/missing?client=web&p.who=Valentin", "If-None-Match", etag), 304)
	body(get("/api/v1/surfaces/exemple.surfaces/missing?client=tv"), 404)
	body(get("/api/v1/surfaces/exemple.surfaces/nothing?client=web"), 404)
	body(get("/api/v1/surfaces/exemple.surfaces/missing?client=web&position_ms=-1"), 400)

	// Version 2: the direct, the file field only on the site.
	if b := body(get("/api/v1/surfaces/exemple.surfaces/missing?client=web&blocks=2&p.who=V"), 200); !strings.Contains(b, `"type":"input"`) || !strings.Contains(b, `"live_s":2`) {
		t.Fatalf("v2 page: %s", b)
	}
	if b := body(get("/api/v1/surfaces/exemple.surfaces/missing?client=web&blocks=1&p.who=V"), 200); strings.Contains(b, `"input"`) || strings.Contains(b, `"live`) {
		t.Fatalf("v1 page: %s", b)
	}
	r = get("/api/v1/surfaces/exemple.surfaces/missing/live?client=web&blocks=2&p.who=V")
	if b := body(r, 200); !strings.Contains(b, `"patches":[{"id":"a","progress":0.5}]`) {
		t.Fatalf("live: %s", b)
	}
	body(get("/api/v1/surfaces/exemple.surfaces/missing/live?client=web&blocks=2&p.who=V", "If-None-Match", r.Header.Get("ETag")), 304)
	body(get("/api/v1/surfaces/exemple.surfaces/missing/live?client=web&blocks=1&p.who=V"), 404)
	file := `{"values":{"torrent":{"name":"ubuntu.torrent","data_base64":"ZDg6YW5ub3VuY2U="}}}`
	if b := body(send("POST", "/api/v1/surfaces/exemple.surfaces/missing/actions/upload?client=web&blocks=2", file), 200); !strings.Contains(b, "Reçu ubuntu.torrent") {
		t.Fatalf("file: %s", b)
	}
	huge := `{"values":{"torrent":{"name":"a.torrent","data_base64":"` + strings.Repeat("A", 3<<20) + `"}}}`
	body(send("POST", "/api/v1/surfaces/exemple.surfaces/missing/actions/upload?client=web&blocks=2", huge), 413)

	// Its files: a picture, checked on its bytes.
	if r := get("/api/v1/surface-assets/exemple.surfaces/logo.png"); r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("asset: %d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}
	body(get("/api/v1/surface-assets/exemple.surfaces/fake.png"), 404)
	body(get("/api/v1/surface-assets/exemple.surfaces/none.png"), 404)

	// An action, with CSRF.
	if b := body(send("POST", "/api/v1/surfaces/exemple.surfaces/missing/actions/send?client=web", `{"values":{"title":"Dune"}}`), 200); !strings.Contains(b, `"toast"`) {
		t.Fatalf("action: %s", b)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/surfaces/exemple.surfaces/missing/actions/send?client=web", body: `{}`, origin: self, cookies: cs}),
		http.StatusForbidden, "")

	// The administrator turns the TV on; the TV then lists it.
	if b := body(get("/api/v1/admin/surfaces?module=exemple.surfaces"), 200); !strings.Contains(b, `"tv":{"enabled":false`) {
		t.Fatalf("admin list: %s", b)
	}
	body(send("PATCH", "/api/v1/admin/surfaces/exemple.surfaces/missing", `{"client":"tv","enabled":true,"extra":1}`), 400)
	body(send("PATCH", "/api/v1/admin/surfaces/exemple.surfaces/missing", `{"client":"radio","enabled":true}`), 400)
	body(send("PATCH", "/api/v1/admin/surfaces/exemple.surfaces/missing", `{"client":"tv","audience":"nobody"}`), 422)
	if b := body(send("PATCH", "/api/v1/admin/surfaces/exemple.surfaces/missing", `{"client":"tv","enabled":true}`), 200); !strings.Contains(b, `"tv":{"enabled":true`) {
		t.Fatalf("patch: %s", b)
	}
	if b := body(get("/api/v1/surfaces?client=tv"), 200); !strings.Contains(b, `"name":"missing"`) {
		t.Fatalf("turned on: %s", b)
	}
	body(send("PATCH", "/api/v1/admin/surfaces/exemple.surfaces/missing", `{"client":"tv","enabled":null}`), 200)
	if b := body(get("/api/v1/surfaces?client=tv"), 200); !strings.Contains(b, `"surfaces":[]`) {
		t.Fatalf("back to the default: %s", b)
	}
}
