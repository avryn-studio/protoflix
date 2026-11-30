package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/downloads"
	dlstore "protoflix/server/internal/downloads/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// A drop over HTTP, on the real database: announced, sent in two pieces with
// a cut between them, then queued for its job (ADR 0047).
func TestDropOverHTTP(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	path := filepath.Join(data, "p.db")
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
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	libs := library.NewService(libstore.New(db), library.Options{DataDir: data})
	q, err := jobs.NewQueue(db, jobs.QueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	dl := downloads.New(downloads.Options{Store: dlstore.New(db), Box: box, Libraries: libs, Queue: q, Incoming: filepath.Join(data, "downloads")})
	(&downloads.Module{S: dl}).Configure(ctx, true, nil)
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"}, Identity: svc, Downloads: dl,
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("127.0.0.0/8")}})
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	g, err := svc.Setup(ctx, identity.NewAccount{Email: "a@example.test", Password: "correct horse battery", DisplayName: "A"}, identity.DeviceInfo{Name: "t", Client: "t"}, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	ap, _ := svc.Authenticate(ctx, g.Token, meta)
	root := filepath.Join(t.TempDir(), "films")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	lib, err := libs.Create(ctx, ap, "Films", library.Movies, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	do := func(method, path string, body io.Reader, headers map[string]string) *http.Response {
		t.Helper()
		r, err := http.NewRequest(method, srv.URL+"/api/v1"+path, body)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+g.Token)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	jsonHdr := map[string]string{"Content-Type": "application/json"}
	libID := id.Encode(id.Library, lib.ID)
	res := do("POST", "/downloads/uploads", strings.NewReader(`{"destination_library_id":"`+libID+`","files":[{"path":"../../etc/x.mkv","size_bytes":3}]}`), jsonHdr)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unsafe: %d", res.StatusCode)
	}
	res = do("POST", "/downloads/uploads", strings.NewReader(`{"destination_library_id":"`+libID+`","files":[{"path":"Film (2020).mkv","size_bytes":10}]}`), jsonHdr)
	if res.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("announce: %d %s", res.StatusCode, b)
	}
	var out struct {
		Download struct {
			ID         string `json:"id"`
			SourceKind string `json:"source_kind"`
			State      string `json:"state"`
		} `json:"download"`
		Files []struct {
			Index int   `json:"index"`
			Size  int64 `json:"size_bytes"`
		} `json:"files"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Download.SourceKind != "upload" || out.Download.State != "downloading" || len(out.Files) != 1 || out.Files[0].Size != 10 {
		t.Fatalf("%+v", out)
	}
	file := fmt.Sprintf("/downloads/%s/files/0", out.Download.ID)
	patch := map[string]string{"Content-Type": "application/offset+octet-stream", "Upload-Offset": "0"}
	res = do("PATCH", file, strings.NewReader("12345"), patch)
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Upload-Offset") != "5" || res.Header.Get("Upload-Complete") != "" {
		t.Fatalf("patch: %d %v", res.StatusCode, res.Header)
	}
	res = do("PATCH", file, strings.NewReader("12345"), patch)
	if res.StatusCode != http.StatusConflict || res.Header.Get("Upload-Offset") != "5" {
		t.Fatalf("wrong offset: %d %v", res.StatusCode, res.Header)
	}
	res = do("HEAD", file, nil, nil)
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Upload-Offset") != "5" || res.Header.Get("Upload-Length") != "10" {
		t.Fatalf("head: %d %v", res.StatusCode, res.Header)
	}
	patch["Upload-Offset"] = "5"
	res = do("PATCH", file, strings.NewReader("67890"), patch)
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Upload-Complete") != "1" {
		t.Fatalf("last piece: %d %v", res.StatusCode, res.Header)
	}
	res = do("GET", "/downloads", nil, nil)
	var raw []map[string]any
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 1 || raw[0]["state"] != "queued" || raw[0]["source_kind"] != "upload" {
		t.Fatalf("list: %v", raw)
	}
	if b, err := os.ReadFile(filepath.Join(root, ".protoflix", rawID(t, out.Download.ID)+".0.up.part")); err != nil || string(b) != "1234567890" {
		t.Fatalf("written: %q %v", b, err)
	}
}

func rawID(t *testing.T, encoded string) string {
	t.Helper()
	v, err := id.Decode(id.Download, encoded)
	if err != nil {
		t.Fatal(err)
	}
	return v.String()
}
