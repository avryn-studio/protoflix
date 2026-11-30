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

	"protoflix/server/internal/guardian"
	gstore "protoflix/server/internal/guardian/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libsqlstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

func TestGuardianOverHTTP(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "g.db")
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
	g := guardian.New(guardian.Options{Store: gstore.New(db), RateMiB: 25, DataDir: data,
		Sources: func(ctx context.Context) ([]guardian.SourceRef, error) {
			all, err := libs.Sources(ctx)
			var out []guardian.SourceRef
			for _, s := range all {
				out = append(out, guardian.SourceRef{ID: s.ID, Root: s.Root, Online: s.State == storage.Online})
			}
			return out, err
		}})
	verified := 0
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"},
		Identity: svc, Libraries: libs, LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")},
		Guardian: g, GuardianVerify: func(context.Context) (string, error) { verified++; return id.Encode(id.Job, id.New()), nil }})
	e := &jobsEnv{idEnv: &idEnv{t: t, h: h}, svc: svc}
	admin, adult, _, _ := e.tokens()

	films := filepath.Join(t.TempDir(), "films")
	if err := os.MkdirAll(films, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"name": "Films", "kind": "movies", "paths": []string{films}})
	w := e.do(req{method: "POST", path: "/api/v1/libraries", header: admin, body: string(b)})
	expect(t, w, http.StatusCreated, "")
	var l library.View
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	if _, err := g.ProbeDisks(ctx); err != nil {
		t.Fatal(err)
	}

	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/guardian", header: adult}), http.StatusForbidden, "forbidden")
	w = e.do(req{method: "GET", path: "/api/v1/admin/guardian", header: admin})
	expect(t, w, http.StatusOK, "")
	var ov struct {
		Checksums struct {
			Enabled bool `json:"enabled"`
			RateMiB int  `json:"rate_mib"`
		} `json:"checksums"`
		Alerts []any `json:"alerts"`
		Disks  []struct {
			ID         string   `json:"id"`
			Sources    []string `json:"sources"`
			ServerData bool     `json:"server_data"`
		} `json:"disks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if !ov.Checksums.Enabled || ov.Checksums.RateMiB != 25 || ov.Alerts == nil || len(ov.Disks) == 0 {
		t.Fatalf("overview: %s", w.Body)
	}
	// The source and the data folder are on this machine's disk(s).
	var linked bool
	for _, d := range ov.Disks {
		linked = linked || len(d.Sources) == 1
	}
	if !linked {
		t.Fatalf("source not tied to a disk: %s", w.Body)
	}
	w = e.do(req{method: "GET", path: "/api/v1/admin/guardian/disks/" + ov.Disks[0].ID + "/loss", header: admin})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"lost_works":[]`) {
		t.Fatalf("loss: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/guardian/disks/" + id.Encode(id.Disk, id.New()) + "/loss", header: admin}), http.StatusNotFound, "not_found")

	w = e.do(req{method: "POST", path: "/api/v1/admin/guardian/verify", header: admin})
	expect(t, w, http.StatusAccepted, "")
	if verified != 1 || !strings.Contains(w.Body.String(), `"job_id":"job_`) {
		t.Fatalf("verify: %d %s", verified, w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/guardian/verify", header: adult}), http.StatusForbidden, "forbidden")

	w = e.do(req{method: "GET", path: "/api/v1/admin/guardian/files", header: admin})
	expect(t, w, http.StatusOK, "")
	if strings.TrimSpace(w.Body.String()) != `{"items":[]}` {
		t.Fatalf("files: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/guardian/files/" + id.Encode(id.File, id.New()) + "/accept", header: admin}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/guardian/alerts/" + id.Encode(id.GuardianEvent, id.New()) + "/acknowledge", header: admin}), http.StatusNotFound, "not_found")

	w = e.do(req{method: "GET", path: "/api/v1/admin/guardian/sources/" + l.Admin.Sources[0].ID + "/sha256sums", header: admin})
	expect(t, w, http.StatusOK, "")
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("sums type: %q", w.Header().Get("Content-Type"))
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/guardian/sources/" + id.Encode(id.Source, id.New()) + "/sha256sums", header: admin}), http.StatusNotFound, "not_found")
}
