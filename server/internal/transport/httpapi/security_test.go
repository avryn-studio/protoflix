package httpapi

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func TestEventStreamEndsWithTheAccount(t *testing.T) {
	ssePing = 20 * time.Millisecond
	t.Cleanup(func() { ssePing = 25 * time.Second })
	e := newJobsEnv(t)
	admin, adult, _, adultID := e.tokens()
	srv := httptest.NewServer(e.h)
	t.Cleanup(srv.Close) // after the bodies: it waits for open streams
	open := func(h map[string]string) <-chan struct{} {
		r, err := http.NewRequest("GET", srv.URL+"/api/v1/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range h {
			r.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		done := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, res.Body); close(done) }()
		return done
	}
	guest := open(adult)
	boss := open(admin)

	ctx := context.Background()
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	token := strings.TrimPrefix(admin["Authorization"], "Bearer ")
	ap, err := e.svc.Authenticate(ctx, token, meta)
	if err != nil {
		t.Fatal(err)
	}
	disabled := identity.StateDisabled
	if _, err := e.svc.UpdateAccount(ctx, ap, adultID, identity.AccountChange{State: &disabled}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-guest:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived the account")
	}
	select {
	case <-boss:
		t.Fatal("the stream of an account still valid was closed")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWebPagesCarryAContentSecurityPolicy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"}, WebDir: dir})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "script-src 'self' 'unsafe") {
		t.Fatalf("CSP = %q", csp)
	}
}

// A page address may hold an invitation code: it stays out of the logs.
func TestPageAddressesStayOutOfTheLogs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(&logs, nil)), Build: buildinfo.Info{Version: "t"}, WebDir: dir})
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/invitation/SECRETCODE", nil))
	if strings.Contains(logs.String(), "SECRETCODE") {
		t.Fatalf("invitation code logged: %s", logs.String())
	}
}

func TestSetupThroughTheAPINeedsTheCode(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "s.db")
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
	defer db.Close()
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{SetupToken: "ABCD-EFGH",
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"}, Identity: svc,
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}})
	e := &idEnv{t: t, h: h}
	body := func(code string) string {
		return `{"email":"admin@example.test","password":"correct horse battery","display_name":"A","device":{"client":"protoflix-web"},"setup_token":"` + code + `"}`
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/setup", body: body("nope"), origin: self}), http.StatusForbidden, "setup_token_invalid")
	expect(t, e.do(req{method: "POST", path: "/api/v1/setup", body: body("abcd efgh"), origin: self}), http.StatusCreated, "")
}

func TestAnAdministratorOpenedByCodeConfirmsThePassword(t *testing.T) {
	e := newJobsEnv(t)
	admin, _, adminID, _ := e.tokens()
	ctx := context.Background()
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	dev := identity.DeviceInfo{Name: "tv", Client: "test"}
	g, err := e.svc.Login(ctx, "a@example.test", "correct horse battery", dev, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.Authenticate(ctx, g.Token, meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetQuickCode(ctx, p, "2468"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(ctx, p, false); err != nil {
		t.Fatal(err)
	}
	u, err := e.svc.Unlock(ctx, g.DeviceSecret, adminID, "quick_code", "2468", meta)
	if err != nil {
		t.Fatal(err)
	}
	h := map[string]string{"Authorization": "Bearer " + u.Token}
	w := e.do(req{method: "GET", path: "/api/v1/me", header: h})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"admin_password_required":true`) {
		t.Fatalf("me: %d %s", w.Code, w.Body.String())
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: h}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/confirm-password", header: h, body: `{"password":"nope"}`}), http.StatusUnauthorized, "invalid_credentials")
	if w := e.do(req{method: "POST", path: "/api/v1/auth/confirm-password", header: h, body: `{"password":"correct horse battery"}`}); w.Code != http.StatusNoContent {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: h}), http.StatusOK, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: admin}), http.StatusOK, "")
}

func TestAnOlderClientDoesNotChangeTheLiveTVRight(t *testing.T) {
	e := newJobsEnv(t)
	admin, _, _, adultID := e.tokens()
	path := "/api/v1/accounts/" + id.Encode(id.Account, adultID) + "/policy"
	w := e.do(req{method: "PUT", path: path, header: admin, body: `{"all_libraries":true,"age_limit":"none","remote_access":true,"remote_max_quality":"original","quick_code_allowed":true,"live_tv_allowed":false}`})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"live_tv_allowed":false`) {
		t.Fatalf("closed: %d %s", w.Code, w.Body.String())
	}
	w = e.do(req{method: "PUT", path: path, header: admin, body: `{"all_libraries":true,"age_limit":"none","remote_access":true,"remote_max_quality":"original","quick_code_allowed":true}`})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"live_tv_allowed":false`) {
		t.Fatalf("after a write without the field: %d %s", w.Code, w.Body.String())
	}
}
