package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/screensaver"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func TestScreensaverRoute(t *testing.T) {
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
	svc := screensaver.New(screensaver.Options{Sources: screensaver.Sources{
		Library: func(context.Context, identity.Principal, catalog.Query) (catalog.Page, error) {
			return catalog.Page{Items: []catalog.Summary{{ID: "itm_1", Title: "Interstellar",
				Artwork: []catalog.ArtworkView{{Kind: "backdrop", URL: "/api/v1/artwork/art_1"}}}}}, nil
		}}})
	mod := &screensaver.Module{S: svc}
	e := &idEnv{t: t, h: NewHandler(Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build:          buildinfo.Info{Version: "test"},
		Identity:       ident,
		Screensaver:    svc,
		LocalNetworks:  []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("10.0.0.0/8")},
		AllowedOrigins: []string{"http://localhost:5173"},
	})}
	cs := e.browserSession()
	get := func(path string) (int, string) {
		r := e.do(req{method: "GET", path: path, origin: self, cookies: cs}).Result()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}

	expect(t, e.do(req{method: "GET", path: "/api/v1/screensaver/scene?client=tv", origin: self}), http.StatusUnauthorized, "")
	if code, b := get("/api/v1/screensaver/scene?client=tv"); code != 404 || !strings.Contains(b, "module_disabled") {
		t.Fatalf("off: %d %s", code, b)
	}
	mod.Configure(ctx, true, map[string]any{"tonight": false})
	if code, _ := get("/api/v1/screensaver/scene"); code != 400 {
		t.Fatalf("no client: %d", code)
	}
	code, b := get("/api/v1/screensaver/scene?client=tv")
	if code != 200 || !strings.Contains(b, `"version":1`) || !strings.Contains(b, `"url":"/api/v1/artwork/art_1","source":"library","title":"Interstellar"`) {
		t.Fatalf("on: %d %s", code, b)
	}
}
