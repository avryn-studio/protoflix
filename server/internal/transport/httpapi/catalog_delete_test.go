package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"testing"

	"protoflix/server/internal/catalog"
	catstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// The deletion of a film answers by the rights before anything else: the
// whole of it is tested in the catalogue (catalog/sqlstore/delete_test.go).
func TestDeletingAFilmIsForAdministrators(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "c.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.NewService(catstore.New(db), func(context.Context, identity.Principal) ([]id.ID, error) { return nil, nil })
	h := NewHandler(Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "test"},
		Identity: svc, Catalog: cat,
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("127.0.0.0/8")},
	})
	e := &jobsEnv{idEnv: &idEnv{t: t, h: h}, svc: svc}
	admin, adult, _, _ := e.tokens()
	item := "/api/v1/admin/items/" + id.Encode(id.Item, id.New())
	confirm := func(h map[string]string) map[string]string {
		out := map[string]string{"X-Confirm-Delete": "item"}
		for k, v := range h {
			out[k] = v
		}
		return out
	}
	expect(t, e.do(req{method: "DELETE", path: item, header: confirm(adult)}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "DELETE", path: item, header: confirm(admin)}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/admin/items/nope", header: confirm(admin)}), http.StatusNotFound, "")
}
