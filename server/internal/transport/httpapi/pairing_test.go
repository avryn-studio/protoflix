package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/welcome"
)

func startPairing(t *testing.T, e *idEnv) (code, poll string) {
	t.Helper()
	w := e.do(req{method: "POST", path: "/api/v1/auth/pairings", body: `{"device":{"name":"Salon","client":"protoflix-androidtv"}}`, origin: self})
	expect(t, w, http.StatusCreated, "")
	var p struct {
		Code       string `json:"code"`
		PollToken  string `json:"poll_token"`
		IntervalMs int    `json:"interval_ms"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if len(p.Code) != 9 || p.Code[4] != '-' || p.PollToken == "" || p.IntervalMs <= 0 {
		t.Fatalf("pairing: %s", w.Body)
	}
	return p.Code, p.PollToken
}

func nativeSession(t *testing.T, e *idEnv) map[string]string {
	t.Helper()
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	expect(t, w, http.StatusCreated, "")
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	return map[string]string{"Authorization": "Bearer " + g.Token}
}

func poll(e *idEnv, token string) string { return `{"poll_token":"` + token + `"}` }

func TestPairingGivesTheApprovingAccountToTheDeviceOnce(t *testing.T) {
	e := newIDEnv(t)
	auth := nativeSession(t, e)
	code, token := startPairing(t, e)

	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/pairings/poll", body: poll(e, token), origin: self}), http.StatusAccepted, "")
	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/pairings/poll", body: poll(e, "wrong"), origin: self}), http.StatusNotFound, "not_found")

	// Entering it takes a session; typed in lower case, without its dash, it is the same code.
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/pairings", body: `{"code":"` + code + `"}`, origin: self}), http.StatusUnauthorized, "unauthenticated")
	typed := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	w := e.do(req{method: "POST", path: "/api/v1/me/pairings", body: `{"code":"` + typed + `"}`, header: auth})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"device_name":"Salon"`) {
		t.Fatalf("approval: %s", w.Body)
	}
	// A code gives one account.
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/pairings", body: `{"code":"` + code + `"}`, header: auth}), http.StatusNotFound, "not_found")

	w = e.do(req{method: "POST", path: "/api/v1/auth/pairings/poll", body: poll(e, token), origin: self})
	expect(t, w, http.StatusCreated, "")
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("a device's session must not set cookies")
	}
	var g struct {
		Token        string `json:"token"`
		DeviceSecret string `json:"device_secret"`
		Account      struct {
			DisplayName string `json:"display_name"`
		} `json:"account"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	if g.Token == "" || g.DeviceSecret == "" || g.Account.DisplayName != "Admin" {
		t.Fatalf("session: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", header: map[string]string{"Authorization": "Bearer " + g.Token}}), http.StatusOK, "")

	// The token is spent.
	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/pairings/poll", body: poll(e, token), origin: self}), http.StatusNotFound, "not_found")
}

func TestGuessingPairingCodesIsStopped(t *testing.T) {
	e := newIDEnv(t)
	auth := nativeSession(t, e)
	bad := `{"code":"AAAA-AAAA"}`
	for i := 0; i < 6; i++ {
		expect(t, e.do(req{method: "POST", path: "/api/v1/me/pairings", body: bad, header: auth}), http.StatusNotFound, "not_found")
	}
	w := e.do(req{method: "POST", path: "/api/v1/me/pairings", body: bad, header: auth})
	expect(t, w, http.StatusTooManyRequests, "rate_limited")
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("Retry-After missing")
	}
}

func TestOneAddressCannotFillThePairings(t *testing.T) {
	e := newIDEnv(t)
	for i := 0; i < 8; i++ {
		startPairing(t, e)
	}
	w := e.do(req{method: "POST", path: "/api/v1/auth/pairings", body: `{"device":{"name":"Salon","client":"protoflix-androidtv"}}`, origin: self})
	expect(t, w, http.StatusTooManyRequests, "rate_limited")
}

func TestPairingCodesAreFormattedForReading(t *testing.T) {
	if got := identity.FormatPairingCode("ABCD2345"); got != "ABCD-2345" {
		t.Fatal(got)
	}
}

// A TV shows the address a phone opens from anywhere when the admin gave one; without it, none (the TV's own).
func TestPairingGivesThePublicAddress(t *testing.T) {
	publicURL := func(e *idEnv) (string, bool) {
		w := e.do(req{method: "POST", path: "/api/v1/auth/pairings", body: `{"device":{"name":"Salon","client":"protoflix-androidtv"}}`, origin: self})
		expect(t, w, http.StatusCreated, "")
		var p map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		u, ok := p["public_url"].(string)
		return u, ok
	}
	if u, ok := publicURL(newIDEnv(t)); ok {
		t.Fatalf("no welcome, yet an address: %q", u)
	}
	svc := welcome.New(nil)
	e := newIDEnv(t, func(o *Options) { o.Welcome = svc })
	if u, ok := publicURL(e); ok {
		t.Fatalf("welcome off, yet an address: %q", u)
	}
	(&welcome.Module{S: svc}).Configure(context.Background(), true, map[string]any{"public_url": "https://films.exemple.fr/"})
	if u, _ := publicURL(e); u != "https://films.exemple.fr" {
		t.Fatalf("address: %q", u)
	}
}
