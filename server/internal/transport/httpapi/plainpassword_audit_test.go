package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"protoflix/server/internal/platform/id"
)

// A password from outside the home over plain HTTP is refused before it is read,
// unless the administrator allows it; from home, or over HTTPS through a
// declared proxy, it goes (audit V1, 10.3, the owner's choice of 2026-12-10).
func TestNoPasswordFromOutsideOverPlainHTTP(t *testing.T) {
	login := `{"email":"owner@example.org","password":"wrong-password-x","device":{"name":"Firefox","client":"protoflix-web"}}`
	outside := "198.51.100.7:5000"

	e := newIDEnv(t)
	e.browserSession()
	for _, path := range []string{"/api/v1/auth/login", "/api/v1/auth/password-resets/redeem", "/api/v1/invitations/by-code/ABCD/accept"} {
		w := e.do(req{method: "POST", path: path, body: login, origin: self, remote: outside})
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"https_required"`) {
			t.Errorf("%s from outside over HTTP: %d %s", path, w.Code, w.Body)
		}
	}
	// Unlocking a remembered account with its password: the same rule (the quick code keeps its own).
	unlock := "/api/v1/devices/current/accounts/" + id.Encode(id.Account, id.New()) + "/unlock"
	if w := e.do(req{method: "POST", path: unlock, body: `{"method":"password","secret":"wrong-password-x"}`, origin: self, remote: outside}); !strings.Contains(w.Body.String(), `"https_required"`) {
		t.Errorf("unlock with a password from outside over HTTP: %d %s", w.Code, w.Body)
	}
	if w := e.do(req{method: "POST", path: unlock, body: `{"method":"quick_code","secret":"1234"}`, origin: self, remote: outside}); strings.Contains(w.Body.String(), "https_required") {
		t.Errorf("unlock with a quick code refused by the password rule: %s", w.Body)
	}
	// From home: the password is read (and is wrong).
	if w := e.do(req{method: "POST", path: "/api/v1/auth/login", body: login, origin: self}); w.Code != http.StatusUnauthorized {
		t.Errorf("from home, the password was not read: %d %s", w.Code, w.Body)
	}
	// Over HTTPS, through the declared proxy.
	w := e.do(req{method: "POST", path: "/api/v1/auth/login", body: login, origin: "https://" + serverHost, remote: "10.0.0.2:4000",
		header: map[string]string{"X-Forwarded-For": "198.51.100.7", "X-Forwarded-Proto": "https"}})
	if w.Code != http.StatusUnauthorized {
		t.Errorf("over HTTPS, the password was not read: %d %s", w.Code, w.Body)
	}
	// The same through the proxy, but plain HTTP: refused.
	w = e.do(req{method: "POST", path: "/api/v1/auth/login", body: login, origin: self, remote: "10.0.0.2:4000",
		header: map[string]string{"X-Forwarded-For": "198.51.100.7", "X-Forwarded-Proto": "http"}})
	if !strings.Contains(w.Body.String(), "https_required") {
		t.Errorf("accepted over plain HTTP through the proxy: %d %s", w.Code, w.Body)
	}

	// Allowed by the administrator.
	e = newIDEnv(t, func(o *Options) { o.PlainPasswordFromOutside = true })
	e.browserSession()
	if w := e.do(req{method: "POST", path: "/api/v1/auth/login", body: login, origin: self, remote: outside}); w.Code != http.StatusUnauthorized {
		t.Errorf("allowed, the password was not read: %d %s", w.Code, w.Body)
	}
}
