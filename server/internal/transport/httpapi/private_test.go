package httpapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/privatespace"
	privstore "protoflix/server/internal/privatespace/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func TestUploadsOverHTTP(t *testing.T) {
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
	spaces, err := privatespace.New(privstore.New(db), libs, privatespace.Options{Dir: filepath.Join(data, "private"),
		Free: func(string) (int64, bool) { return 1 << 50, true }})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"}, Identity: svc, Private: spaces,
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("127.0.0.0/8")}})
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	dev := identity.DeviceInfo{Name: "t", Client: "t"}
	g, err := svc.Setup(ctx, identity.NewAccount{Email: "a@example.test", Password: "correct horse battery", DisplayName: "A"}, dev, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	ap, _ := svc.Authenticate(ctx, g.Token, meta)
	pol := identity.DefaultPolicy(identity.RoleAdmin)
	pol.PrivateQuotaBytes = 1 << 20
	if _, err := svc.PutAccountPolicy(ctx, ap, ap.AccountID, pol); err != nil {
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
	res := do("POST", "/me/library/uploads", bytes.NewBufferString(`{"filename":"f.mkv","size_bytes":10}`), map[string]string{"Content-Type": "application/json"})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d", res.StatusCode)
	}
	var st struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	patch := map[string]string{"Content-Type": "application/offset+octet-stream", "Upload-Offset": "0"}
	res = do("PATCH", "/me/library/uploads/"+st.ID, bytes.NewBufferString("12345"), patch)
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Upload-Offset") != "5" {
		t.Fatalf("patch: %d %s", res.StatusCode, res.Header.Get("Upload-Offset"))
	}
	res = do("HEAD", "/me/library/uploads/"+st.ID, nil, nil)
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Upload-Offset") != "5" || res.Header.Get("Upload-Length") != "10" {
		t.Fatalf("head: %d %v", res.StatusCode, res.Header)
	}
	res = do("PATCH", "/me/library/uploads/"+st.ID, bytes.NewBufferString("x"), patch)
	if res.StatusCode != http.StatusConflict || res.Header.Get("Upload-Offset") != "5" {
		t.Fatalf("wrong offset: %d %s", res.StatusCode, res.Header.Get("Upload-Offset"))
	}
	res = do("GET", "/me/library", nil, nil)
	var sp privatespace.Space
	if err := json.NewDecoder(res.Body).Decode(&sp); err != nil {
		t.Fatal(err)
	}
	if sp.QuotaBytes != 1<<20 || sp.ReservedBytes != 10 || len(sp.Uploads) != 1 || sp.Uploads[0].Offset != 5 {
		t.Fatalf("space: %+v", sp)
	}
	// A phone that loses the network in the middle: what arrived is kept, and it is no error of the server.
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "PATCH /api/v1/me/library/uploads/%s HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Type: application/offset+octet-stream\r\nUpload-Offset: 5\r\nContent-Length: 5\r\n\r\n67", st.ID, g.Token)
	_ = conn.(*net.TCPConn).CloseWrite()
	cut, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cut.Body.Close()
	if cut.StatusCode != http.StatusRequestTimeout || cut.Header.Get("Upload-Offset") != "7" {
		t.Fatalf("cut: %d %s", cut.StatusCode, cut.Header.Get("Upload-Offset"))
	}
	res = do("DELETE", "/me/library/uploads/"+st.ID, nil, nil)
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("abort: %d", res.StatusCode)
	}
	res = do("POST", "/me/library/uploads", bytes.NewBufferString(`{"filename":"f.mkv","size_bytes":99999999}`), map[string]string{"Content-Type": "application/json"})
	if res.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("over quota: %d", res.StatusCode)
	}
	// A browser without its CSRF proof, or anybody without a session.
	r, _ := http.NewRequest("POST", srv.URL+"/api/v1/me/library/uploads", bytes.NewBufferString(`{}`))
	anon, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer anon.Body.Close()
	if anon.StatusCode != http.StatusForbidden && anon.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", anon.StatusCode)
	}
}
