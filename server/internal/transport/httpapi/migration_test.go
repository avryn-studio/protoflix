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
	"protoflix/server/internal/library"
	libsqlstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/migration"
	"protoflix/server/internal/migration/jellyfintest"
	migsqlstore "protoflix/server/internal/migration/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func newMigrationEnv(t *testing.T) *jobsEnv {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "m.db")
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
	libs := library.NewService(libsqlstore.New(db), library.Options{DataDir: data})
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{LibrariesExist: libs.Exist,
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"},
		Identity: svc, Libraries: libs, LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")},
		Migration: migration.NewService(migsqlstore.New(db), migration.Options{})})
	return &jobsEnv{idEnv: &idEnv{t: t, h: h}, svc: svc}
}

func TestMigrationRoutes(t *testing.T) {
	e := newMigrationEnv(t)
	admin, adult, _, _ := e.tokens()
	fake := &jellyfintest.Server{Key: "s3cret-key", Name: "Pixel", Version: "10.11.2",
		Folders: []jellyfintest.Folder{{Name: "Films", Locations: []string{"/media/films"}, CollectionType: "movies", ItemID: "lf"}},
		Items:   []jellyfintest.Item{{ID: "m1", Name: "Alien", Type: "Movie", Path: "/media/films/Alien.mkv"}},
		Users:   []jellyfintest.User{{ID: "u1", Name: "B", Data: map[string]jellyfintest.UserData{"m1": {Played: true}}}},
	}
	url := fake.Start(t).URL
	body := `{"source":"jellyfin","url":"` + url + `","api_key":"s3cret-key"}`

	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/migration/preview", header: adult, body: body}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/migration/preview", header: admin, body: `{"source":"jellyfin","url":"` + url + `","api_key":"nope"}`}),
		http.StatusBadGateway, "source_unauthorized")
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/migration/preview", header: admin, body: `{"source":"jellyfin","unknown":1}`}),
		http.StatusBadRequest, "bad_request")

	w := e.do(req{method: "POST", path: "/api/v1/admin/migration/preview", header: admin, body: body})
	expect(t, w, http.StatusOK, "")
	if strings.Contains(w.Body.String(), "s3cret-key") {
		t.Fatal("the API key came back")
	}
	var rep migration.Report
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	// User B is matched by name with the test's second account; Alien is not in the catalogue.
	if !rep.DryRun || rep.Source.Name != "Pixel" || rep.Items.Unmatched != 1 || len(rep.Users) != 1 || rep.Users[0].AccountName != "B" {
		t.Fatalf("report: %+v", rep)
	}

	w = e.do(req{method: "POST", path: "/api/v1/admin/migration/import", header: admin, body: body})
	expect(t, w, http.StatusOK, "")
	_ = json.Unmarshal(w.Body.Bytes(), &rep)
	if rep.DryRun || rep.Written != (migration.Written{}) {
		t.Fatalf("import: %+v", rep)
	}
}
