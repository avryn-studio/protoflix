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

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/modules"
	modsqlstore "protoflix/server/internal/modules/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type purgeModule struct{ purged int }

func (m *purgeModule) Manifest() modules.Manifest {
	return modules.Manifest{ID: "test.mod", Name: "Test", Category: "metadata", Support: "experimental"}
}
func (m *purgeModule) Configure(context.Context, bool, map[string]any) {}
func (m *purgeModule) Check(context.Context) error                     { return nil }
func (m *purgeModule) Unavailable() string                             { return "" }
func (m *purgeModule) Purge(context.Context) error                     { m.purged++; return nil }

func TestPurgeRoute(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "h.db")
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
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	mod := &purgeModule{}
	mods := modules.NewService(modsqlstore.New(db), box, nil, mod)
	e := &idEnv{t: t, h: NewHandler(Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build:          buildinfo.Info{Version: "test"},
		Identity:       ident,
		Modules:        mods,
		LocalNetworks:  []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("10.0.0.0/8")},
		AllowedOrigins: []string{"http://localhost:5173"},
	})}
	cs := e.browserSession()
	call := func(path, confirm string) req {
		h := map[string]string{headerCSRF: csrfOf(cs)}
		if confirm != "" {
			h[headerConfirmPurge] = confirm
		}
		return req{method: "POST", path: path, origin: self, cookies: cs, header: h}
	}
	const route = "/api/v1/admin/modules/test.mod/purge"

	expect(t, e.do(req{method: "POST", path: route, origin: self}), http.StatusUnauthorized, "")
	expect(t, e.do(call("/api/v1/admin/modules/test.none/purge", "test.none")), http.StatusNotFound, "")
	expect(t, e.do(call(route, "")), http.StatusPreconditionRequired, "confirmation_required")
	expect(t, e.do(call(route, "test.other")), http.StatusPreconditionRequired, "confirmation_required")

	patch := req{method: "PATCH", path: "/api/v1/admin/modules/test.mod", body: `{"enabled":true}`, origin: self, cookies: cs,
		header: map[string]string{headerCSRF: csrfOf(cs)}}
	expect(t, e.do(patch), http.StatusOK, "")
	expect(t, e.do(call(route, "test.mod")), http.StatusConflict, "module_enabled")

	patch.body = `{"enabled":false}`
	expect(t, e.do(patch), http.StatusOK, "")
	if mod.purged != 0 {
		t.Fatal("a refused purge went through")
	}
	expect(t, e.do(call(route, "test.mod")), http.StatusNoContent, "")
	if mod.purged != 1 {
		t.Fatalf("purged %d times", mod.purged)
	}

	var details string
	if err := db.Reader().QueryRowContext(ctx, `SELECT details FROM audit_events WHERE action = 'module.purged'`).Scan(&details); err != nil {
		t.Fatalf("no audit line: %v", err)
	}
	if !strings.Contains(details, "test.mod") {
		t.Fatalf("audit details: %s", details)
	}
}
