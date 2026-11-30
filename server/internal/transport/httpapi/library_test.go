package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libsqlstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func newLibraryEnv(t *testing.T) (*jobsEnv, string) {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "l.db")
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
		Identity: svc, Libraries: libs, LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}})
	return &jobsEnv{idEnv: &idEnv{t: t, h: h}, svc: svc}, data
}

func TestDownloadDestinationIsTheAdministrators(t *testing.T) {
	e, _ := newLibraryEnv(t)
	admin, adult, _, _ := e.tokens()
	dir := filepath.Join(t.TempDir(), "films")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"name": "Films", "kind": "movies", "paths": []string{dir}})
	w := e.do(req{method: "POST", path: "/api/v1/libraries", header: admin, body: string(b)})
	expect(t, w, http.StatusCreated, "")
	var l library.View
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	if l.AcceptsDownloads {
		t.Fatal("a new library accepts downloads")
	}
	path := "/api/v1/libraries/" + l.ID
	expect(t, e.do(req{method: "PATCH", path: path, header: adult, body: `{"accepts_downloads":true}`}), http.StatusForbidden, "forbidden")
	w = e.do(req{method: "PATCH", path: path, header: admin, body: `{"accepts_downloads":true}`})
	expect(t, w, http.StatusOK, "")
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	if !l.AcceptsDownloads || l.Name != "Films" {
		t.Fatalf("after opening: %+v", l)
	}
	// Other accounts can tell where they may send files, and nothing else.
	w = e.do(req{method: "GET", path: path, header: adult})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"accepts_downloads":true`) {
		t.Fatalf("adult view: %s", w.Body)
	}
	// Renaming leaves it alone; an empty request is still refused.
	w = e.do(req{method: "PATCH", path: path, header: admin, body: `{"name":"Cinéma"}`})
	expect(t, w, http.StatusOK, "")
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	if !l.AcceptsDownloads || l.Name != "Cinéma" {
		t.Fatalf("after renaming: %+v", l)
	}
	if w = e.do(req{method: "PATCH", path: path, header: admin, body: `{}`}); w.Code == http.StatusOK {
		t.Fatalf("empty request: %d", w.Code)
	}
}

func TestLibrariesOverHTTP(t *testing.T) {
	e, data := newLibraryEnv(t)
	admin, adult, _, adultID := e.tokens()
	films := filepath.Join(t.TempDir(), "films")
	kids := filepath.Join(t.TempDir(), "kids")
	for _, d := range []string{films, kids} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	body := func(v any) string { b, _ := json.Marshal(v); return string(b) }

	w := e.do(req{method: "POST", path: "/api/v1/libraries/test-path", header: admin, body: body(map[string]string{"path": data})})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"usable":false`) {
		t.Fatalf("data directory accepted: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/libraries/test-path", header: adult, body: body(map[string]string{"path": films})}), http.StatusForbidden, "forbidden")

	w = e.do(req{method: "POST", path: "/api/v1/libraries", header: admin, body: body(map[string]any{"name": "Films", "kind": "movies", "paths": []string{films}})})
	expect(t, w, http.StatusCreated, "")
	var lf library.View
	_ = json.Unmarshal(w.Body.Bytes(), &lf)
	w = e.do(req{method: "POST", path: "/api/v1/libraries", header: admin, body: body(map[string]any{"name": "Enfants", "kind": "movies", "paths": []string{kids}})})
	var lk library.View
	_ = json.Unmarshal(w.Body.Bytes(), &lk)
	expect(t, e.do(req{method: "POST", path: "/api/v1/libraries", header: adult, body: body(map[string]any{"name": "X", "kind": "movies", "paths": []string{t.TempDir()}})}), http.StatusForbidden, "forbidden")

	w = e.do(req{method: "GET", path: "/api/v1/libraries", header: adult})
	expect(t, w, http.StatusOK, "")
	if strings.Contains(w.Body.String(), films) || strings.Contains(w.Body.String(), `"admin"`) {
		t.Fatalf("paths leaked to a non-admin: %s", w.Body)
	}

	// Restrict the adult to the kids library: the policy now validates IDs.
	accID := id.Encode(id.Account, adultID)
	w = e.do(req{method: "PUT", path: "/api/v1/accounts/" + accID + "/policy", header: admin, body: body(map[string]any{
		"all_libraries": false, "library_ids": []string{lk.ID}, "age_limit": "none", "remote_access": true,
		"remote_max_quality": "original", "quick_code_allowed": true, "quick_code_remote": false,
		"private_quota_bytes": 0, "downloads_allowed": false})})
	expect(t, w, http.StatusOK, "")
	var list []library.View
	_ = json.Unmarshal(e.do(req{method: "GET", path: "/api/v1/libraries", header: adult}).Body.Bytes(), &list)
	if len(list) != 1 || list[0].ID != lk.ID {
		t.Fatalf("restricted adult sees %+v", list)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/libraries/" + lf.ID, header: adult}), http.StatusNotFound, "not_found")

	expect(t, e.do(req{method: "DELETE", path: "/api/v1/libraries/" + lf.ID, header: admin}), http.StatusPreconditionRequired, "confirmation_required")
	h := map[string]string{"Authorization": admin["Authorization"], headerConfirmDelete: lf.ID}
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/libraries/" + lf.ID, header: h}), http.StatusNoContent, "")
	if _, err := os.Stat(films); err != nil {
		t.Fatal("deleting the library removed the folder")
	}
}
