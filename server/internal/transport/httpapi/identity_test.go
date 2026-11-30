package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

const (
	homeAddr   = "192.168.1.20:5000"
	proxyAddr  = "10.0.0.2:5000" // trusted reverse proxy
	serverHost = "pf.example.test"
)

type idEnv struct {
	t   *testing.T
	h   http.Handler
	svc *identity.Service
}

func newIDEnv(t *testing.T, opts ...func(*Options)) *idEnv {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "h.db")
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
	svc, err := identity.NewService(sqlstore.New(db).WithBox(testBox(t)), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2),
	})
	if err != nil {
		t.Fatal(err)
	}
	o := Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build:          buildinfo.Info{Version: "test"},
		Identity:       svc,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.2/32")},
		LocalNetworks:  []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("10.0.0.0/8")},
		AllowedOrigins: []string{"http://localhost:5173"},
	}
	for _, f := range opts {
		f(&o)
	}
	h := NewHandler(o)
	return &idEnv{t: t, h: h, svc: svc}
}

// req describes one HTTP call.
type req struct {
	method, path, body string
	remote             string
	origin             string
	cookies            []*http.Cookie
	header             map[string]string
}

func (e *idEnv) do(q req) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequest(q.method, "http://"+serverHost+q.path, strings.NewReader(q.body))
	r.RemoteAddr = homeAddr
	if q.remote != "" {
		r.RemoteAddr = q.remote
	}
	if q.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if q.origin != "" {
		r.Header.Set("Origin", q.origin)
	}
	for _, c := range q.cookies {
		r.AddCookie(c)
	}
	for k, v := range q.header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func cookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func code(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return p.Code
}

func expect(t *testing.T, w *httptest.ResponseRecorder, status int, errCode string) {
	t.Helper()
	if w.Code != status || (errCode != "" && code(t, w) != errCode) {
		t.Fatalf("status %d code %q, want %d %q; body: %s", w.Code, code(t, w), status, errCode, w.Body)
	}
}

const self = "http://" + serverHost

const setupBody = `{"email":"admin@example.test","password":"correct horse battery","display_name":"Admin","device":{"name":"Firefox","client":"protoflix-web"}}`

// browserSession runs setup as a browser and returns its cookies.
func (e *idEnv) browserSession() []*http.Cookie {
	e.t.Helper()
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: self})
	expect(e.t, w, http.StatusCreated, "")
	return w.Result().Cookies()
}

func csrfOf(cs []*http.Cookie) string {
	for _, c := range cs {
		if strings.HasSuffix(c.Name, cookieCSRF) {
			return c.Value
		}
	}
	return ""
}

func TestBrowserFlowWithCookiesAndCSRF(t *testing.T) {
	e := newIDEnv(t)
	w := e.do(req{method: "GET", path: "/api/v1/server/info"})
	if !strings.Contains(w.Body.String(), `"setup_required":true`) {
		t.Fatalf("setup_required missing: %s", w.Body)
	}

	w = e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: self})
	expect(t, w, http.StatusCreated, "")
	if strings.Contains(w.Body.String(), `"token"`) || strings.Contains(w.Body.String(), "device_secret") {
		t.Fatalf("browser response leaks secrets in the body: %s", w.Body)
	}
	sess := cookie(w, cookieSession)
	if sess == nil || !sess.HttpOnly || sess.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", sess)
	}
	if c := cookie(w, cookieCSRF); c == nil || c.HttpOnly {
		t.Fatalf("csrf cookie must be readable by the page: %+v", c)
	}
	cs := w.Result().Cookies()

	expect(t, e.do(req{method: "GET", path: "/api/v1/me", cookies: cs}), http.StatusOK, "")

	patch := req{method: "PATCH", path: "/api/v1/me", body: `{"display_name":"Boss"}`, origin: self, cookies: cs}
	expect(t, e.do(patch), http.StatusForbidden, "csrf_rejected") // no CSRF header
	patch.header = map[string]string{headerCSRF: "wrong"}
	expect(t, e.do(patch), http.StatusForbidden, "csrf_rejected")
	patch.header = map[string]string{headerCSRF: csrfOf(cs)}
	w = e.do(patch)
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"display_name":"Boss"`) {
		t.Fatalf("profile not updated: %s", w.Body)
	}

	// A malicious site cannot use the cookies, even with a guessed token.
	evil := patch
	evil.origin = "https://evil.example"
	expect(t, e.do(evil), http.StatusForbidden, "csrf_rejected")
	// Neither can a request without Origin or Referer.
	noOrigin := patch
	noOrigin.origin = ""
	expect(t, e.do(noOrigin), http.StatusForbidden, "csrf_rejected")
	// The configured dev origin is accepted.
	dev := patch
	dev.origin = "http://localhost:5173"
	expect(t, e.do(dev), http.StatusOK, "")
}

func TestNativeFlowWithBearerToken(t *testing.T) {
	e := newIDEnv(t)
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	expect(t, w, http.StatusCreated, "")
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("token mode must not set cookies")
	}
	var g struct {
		Token        string `json:"token"`
		DeviceSecret string `json:"device_secret"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	if g.Token == "" || g.DeviceSecret == "" {
		t.Fatalf("token mode must return the secrets: %s", w.Body)
	}
	auth := map[string]string{"Authorization": "Bearer " + g.Token}
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", header: auth}), http.StatusOK, "")
	// Bearer requests are not subject to CSRF (no ambient credentials).
	expect(t, e.do(req{method: "PATCH", path: "/api/v1/me", body: `{"locale":"en"}`, header: auth}), http.StatusOK, "")

	// The device secret lists the remembered account.
	w = e.do(req{method: "GET", path: "/api/v1/devices/current/accounts", header: map[string]string{headerDeviceSecret: g.DeviceSecret}})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"display_name":"Admin"`) {
		t.Fatalf("remembered accounts: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", header: map[string]string{"Authorization": "Bearer nope"}}), http.StatusUnauthorized, "unauthenticated")
}

func TestPreferencesAndDefaultLocaleRoutes(t *testing.T) {
	e := newIDEnv(t)
	info := func() string {
		w := e.do(req{method: "GET", path: "/api/v1/server/info"})
		expect(t, w, http.StatusOK, "")
		return w.Body.String()
	}
	if !strings.Contains(info(), `"default_locale":"fr"`) {
		t.Fatalf("before any account: %s", info())
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/me/preferences"}), http.StatusUnauthorized, "")
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	expect(t, w, http.StatusCreated, "")
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	w = e.do(req{method: "GET", path: "/api/v1/me/preferences", header: auth})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"audio_languages":[]`) || !strings.Contains(w.Body.String(), `"subtitle_mode":"forced_only"`) {
		t.Fatalf("defaults: %s", w.Body)
	}
	w = e.do(req{method: "PUT", path: "/api/v1/me/preferences", header: auth,
		body: `{"audio_languages":["fr","en"],"subtitle_languages":["fr"],"subtitle_mode":"always","max_quality_local":"1080p"}`})
	expect(t, w, http.StatusNoContent, "")
	w = e.do(req{method: "GET", path: "/api/v1/me/preferences", header: auth})
	if !strings.Contains(w.Body.String(), `"audio_languages":["fr","en"]`) || !strings.Contains(w.Body.String(), `"max_quality_local":"1080p"`) {
		t.Fatalf("stored: %s", w.Body)
	}
	expect(t, e.do(req{method: "PUT", path: "/api/v1/me/preferences", header: auth, body: `{"subtitle_mode":"sometimes"}`}), http.StatusUnprocessableEntity, "")

	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/server/default-locale", body: `{"default_locale":"en"}`}), http.StatusForbidden, "csrf_rejected")
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/server/default-locale", header: auth, body: `{"default_locale":"<x>"}`}), http.StatusUnprocessableEntity, "")
	w = e.do(req{method: "PUT", path: "/api/v1/admin/server/default-locale", header: auth, body: `{"default_locale":"en"}`})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(info(), `"default_locale":"en"`) {
		t.Fatalf("after the change: %s", info())
	}
}

func TestUnauthenticatedAndMalformedRequests(t *testing.T) {
	e := newIDEnv(t)
	expect(t, e.do(req{method: "GET", path: "/api/v1/me"}), http.StatusUnauthorized, "unauthenticated")
	expect(t, e.do(req{method: "POST", path: "/api/v1/setup", body: `{"email":`, origin: self}), http.StatusBadRequest, "bad_request")
	expect(t, e.do(req{method: "POST", path: "/api/v1/setup", body: `{"email":"a@b.c","is_admin":true}`, origin: self}), http.StatusBadRequest, "bad_request")
	w := e.do(req{method: "POST", path: "/api/v1/setup", origin: self,
		body: `{"email":"a@b.c","password":"short","display_name":"A","device":{"client":"protoflix-web"}}`})
	expect(t, w, http.StatusUnprocessableEntity, "validation_failed")
	if strings.Contains(w.Body.String(), "short") {
		t.Fatal("the password value is echoed in the error")
	}
	if !strings.Contains(w.Body.String(), `"password"`) {
		t.Fatalf("field errors missing: %s", w.Body)
	}
}

func TestSetupRefusedFromRemoteNetwork(t *testing.T) {
	e := newIDEnv(t)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: self, remote: "203.0.113.7:4000"})
	expect(t, w, http.StatusForbidden, "remote_access_denied")
	// Through the trusted proxy, the real client address counts.
	w = e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: self, remote: proxyAddr,
		header: map[string]string{"X-Forwarded-For": "203.0.113.7"}})
	expect(t, w, http.StatusForbidden, "remote_access_denied")
}

// A stranger behind a proxy nobody declared, or a declared one naming no
// client, must not pass for someone on the home network.
func TestSetupRefusedThroughAProxyThatHidesTheClient(t *testing.T) {
	e := newIDEnv(t)
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Proto"} {
		w := e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: self, remote: "192.168.1.30:5000",
			header: map[string]string{h: "for=203.0.113.7"}})
		expect(t, w, http.StatusForbidden, "remote_access_denied")
	}
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: self, remote: proxyAddr})
	expect(t, w, http.StatusForbidden, "remote_access_denied")
	w = e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: self, remote: proxyAddr,
		header: map[string]string{"X-Forwarded-For": "not an address"}})
	expect(t, w, http.StatusForbidden, "remote_access_denied")
}

func TestLoginRateLimitedWithRetryAfter(t *testing.T) {
	e := newIDEnv(t)
	e.browserSession()
	bad := `{"email":"admin@example.test","password":"wrong password!!","device":{"client":"protoflix-web"}}`
	for i := 0; i < 6; i++ {
		expect(t, e.do(req{method: "POST", path: "/api/v1/auth/login", body: bad, origin: self}), http.StatusUnauthorized, "invalid_credentials")
	}
	w := e.do(req{method: "POST", path: "/api/v1/auth/login", body: bad, origin: self})
	expect(t, w, http.StatusTooManyRequests, "rate_limited")
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("Retry-After missing")
	}
}

func TestHTTPSUsesHostPrefixedSecureCookies(t *testing.T) {
	e := newIDEnv(t)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: setupBody, origin: "https://" + serverHost, remote: proxyAddr,
		header: map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "192.168.1.30"}})
	expect(t, w, http.StatusCreated, "")
	c := cookie(w, "__Host-"+cookieSession)
	if c == nil || !c.Secure || c.Path != "/" || c.Domain != "" {
		t.Fatalf("__Host- session cookie = %+v", c)
	}
}

func TestAdminRoutesAndObjectAccess(t *testing.T) {
	e := newIDEnv(t)
	admin := e.browserSession()
	h := map[string]string{headerCSRF: csrfOf(admin)}

	w := e.do(req{method: "POST", path: "/api/v1/invitations", body: `{"role":"adult"}`, origin: self, cookies: admin, header: h})
	expect(t, w, http.StatusCreated, "")
	var inv struct {
		ID, Code, URL string
	}
	_ = json.Unmarshal(w.Body.Bytes(), &inv)
	if inv.Code == "" || inv.URL != "/invitation/"+inv.Code || !strings.HasPrefix(inv.ID, "inv_") {
		t.Fatalf("invitation = %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/invitations/by-code/" + inv.Code}), http.StatusOK, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/invitations/by-code/not-a-code"}), http.StatusGone, "invitation_expired")

	// A second browser accepts it.
	w = e.do(req{method: "POST", path: "/api/v1/invitations/by-code/" + inv.Code + "/accept", origin: self,
		body: `{"email":"bob@example.test","password":"another long password","display_name":"Bob","device":{"client":"protoflix-web"}}`})
	expect(t, w, http.StatusCreated, "")
	bob := w.Result().Cookies()
	var me struct {
		ID   string `json:"id"`
		Role string `json:"role"`
	}
	_ = json.Unmarshal(e.do(req{method: "GET", path: "/api/v1/me", cookies: bob}).Body.Bytes(), &me)
	if me.Role != "adult" {
		t.Fatalf("bob = %+v", me)
	}
	bh := map[string]string{headerCSRF: csrfOf(bob)}

	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", cookies: bob}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "PATCH", path: "/api/v1/accounts/" + me.ID, body: `{"role":"admin"}`, origin: self, cookies: bob, header: bh}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "POST", path: "/api/v1/invitations", body: `{"role":"admin"}`, origin: self, cookies: bob, header: bh}), http.StatusForbidden, "forbidden")

	w = e.do(req{method: "GET", path: "/api/v1/accounts", cookies: admin})
	expect(t, w, http.StatusOK, "")
	if strings.Contains(w.Body.String(), "password") {
		t.Fatalf("account list leaks password data: %s", w.Body)
	}
	// A wrongly typed ID is a 404, never a confusion between objects.
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts/" + strings.Replace(me.ID, "acc_", "inv_", 1) + "/policy", cookies: admin}), http.StatusNotFound, "not_found")

	// Remote access off for bob: from outside the home network he is refused.
	expect(t, e.do(req{method: "PUT", path: "/api/v1/accounts/" + me.ID + "/policy", origin: self, cookies: admin, header: h,
		body: `{"all_libraries":true,"library_ids":[],"age_limit":"none","remote_access":false,"remote_max_quality":"original","quick_code_allowed":true,"quick_code_remote":false,"private_quota_bytes":0,"downloads_allowed":false}`}), http.StatusOK, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", cookies: bob, remote: "203.0.113.7:4000"}), http.StatusForbidden, "remote_access_denied")
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", cookies: bob}), http.StatusOK, "")
}

func TestLogoutLocksAndForgetRevokes(t *testing.T) {
	e := newIDEnv(t)
	cs := e.browserSession()
	h := map[string]string{headerCSRF: csrfOf(cs)}
	w := e.do(req{method: "POST", path: "/api/v1/auth/logout", origin: self, cookies: cs, header: h})
	expect(t, w, http.StatusNoContent, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", cookies: cs}), http.StatusUnauthorized, "session_locked")

	var dev *http.Cookie
	for _, c := range cs {
		if c.Name == cookieDevice {
			dev = c
		}
	}
	w = e.do(req{method: "GET", path: "/api/v1/devices/current/accounts", cookies: []*http.Cookie{dev}})
	var list []struct {
		AccountID string `json:"account_id"`
		Locked    bool   `json:"locked"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list) != 1 || !list[0].Locked {
		t.Fatalf("remembered = %s", w.Body)
	}
	w = e.do(req{method: "POST", path: "/api/v1/devices/current/accounts/" + list[0].AccountID + "/unlock", origin: self,
		cookies: []*http.Cookie{dev}, body: `{"method":"password","secret":"correct horse battery"}`})
	expect(t, w, http.StatusOK, "")
	fresh := append(w.Result().Cookies(), dev)
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", cookies: fresh}), http.StatusOK, "")
}
