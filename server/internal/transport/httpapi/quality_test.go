package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/quality"
	qstore "protoflix/server/internal/quality/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func TestQualityOverHTTP(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "q.db")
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
	started := 0
	q := quality.New(quality.Options{Store: qstore.New(db), Start: func(context.Context) (string, error) {
		started++
		return id.Encode(id.Job, id.New()), nil
	}})
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"},
		Identity: svc, LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}, Quality: q})
	e := &jobsEnv{idEnv: &idEnv{t: t, h: h}, svc: svc}
	admin, adult, _, _ := e.tokens()

	finding, file := id.Encode(id.QualityFinding, id.New()), id.Encode(id.File, id.New())
	routes := []req{
		{method: "GET", path: "/api/v1/admin/quality"},
		{method: "GET", path: "/api/v1/admin/quality/findings"},
		{method: "GET", path: "/api/v1/admin/quality/files?q=film"},
		{method: "POST", path: "/api/v1/admin/quality/check"},
		{method: "PUT", path: "/api/v1/admin/quality/findings/" + finding + "/ignored"},
		{method: "DELETE", path: "/api/v1/admin/quality/findings/" + finding + "/ignored"},
		{method: "POST", path: "/api/v1/admin/quality/files/" + file + "/read"},
	}
	for _, r := range routes {
		r.header = adult
		expect(t, e.do(r), http.StatusForbidden, "forbidden")
		r.header = admin
		expect(t, e.do(r), http.StatusForbidden, "module_disabled")
	}
	(&quality.Module{S: q}).Configure(ctx, true, nil)
	if started != 1 {
		t.Fatalf("switched on: %d passes asked", started)
	}
	w := e.do(req{method: "GET", path: "/api/v1/admin/quality", header: admin})
	expect(t, w, http.StatusOK, "")
	var ov quality.Overview
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil || len(ov.Kinds) != len(quality.Kinds) || ov.Reads == nil {
		t.Fatalf("%s %v", w.Body, err)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/quality/findings?kind=duplicate", header: admin}), http.StatusOK, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/quality/findings?kind=nothing", header: admin}), http.StatusBadRequest, "invalid_request")
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/quality/check", header: admin}), http.StatusAccepted, "")
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/quality/findings/" + finding + "/ignored", header: admin}), http.StatusNotFound, "not_found")
	// Without FFmpeg, no file is read whole.
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/quality/files/" + file + "/read", header: admin}), http.StatusServiceUnavailable, "unavailable")
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/quality", header: adult}), http.StatusForbidden, "forbidden")
}
