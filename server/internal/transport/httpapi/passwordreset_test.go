package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/identity"
)

func resetBody(code, password string) string {
	return `{"code":"` + code + `","password":"` + password + `","device":{"name":"Firefox","client":"protoflix-web"}}`
}

func lookupReset(e *idEnv, code string) *httptest.ResponseRecorder {
	return e.do(req{method: "POST", path: "/api/v1/auth/password-resets/lookup", body: `{"code":"` + code + `"}`, origin: self})
}

// inviteBob makes a second account, adult, signed in on its own browser.
func inviteBob(t *testing.T, e *idEnv, admin []*http.Cookie) (bobID string, bob []*http.Cookie) {
	t.Helper()
	h := map[string]string{headerCSRF: csrfOf(admin)}
	w := e.do(req{method: "POST", path: "/api/v1/invitations", body: `{"role":"adult"}`, origin: self, cookies: admin, header: h})
	expect(t, w, http.StatusCreated, "")
	var inv struct{ Code string }
	_ = json.Unmarshal(w.Body.Bytes(), &inv)
	w = e.do(req{method: "POST", path: "/api/v1/invitations/by-code/" + inv.Code + "/accept", origin: self,
		body: `{"email":"bob@example.test","password":"another long password","display_name":"Bob","device":{"client":"protoflix-web"}}`})
	expect(t, w, http.StatusCreated, "")
	bob = w.Result().Cookies()
	var me struct{ ID string }
	_ = json.Unmarshal(e.do(req{method: "GET", path: "/api/v1/me", cookies: bob}).Body.Bytes(), &me)
	return me.ID, bob
}

func login(e *idEnv, email, password string) *httptest.ResponseRecorder {
	return e.do(req{method: "POST", path: "/api/v1/auth/login", origin: self,
		body: `{"email":"` + email + `","password":"` + password + `","device":{"client":"protoflix-web"}}`})
}

func TestAnAdministratorGivesAMemberAWayBackIn(t *testing.T) {
	e := newIDEnv(t)
	admin := e.browserSession()
	bobID, bob := inviteBob(t, e, admin)
	path := "/api/v1/accounts/" + bobID + "/password-resets"

	// Only an administrator asks for one.
	expect(t, e.do(req{method: "POST", path: path, origin: self, cookies: bob, header: map[string]string{headerCSRF: csrfOf(bob)}}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "POST", path: "/api/v1/accounts/acc_nope/password-resets", origin: self, cookies: admin, header: map[string]string{headerCSRF: csrfOf(admin)}}), http.StatusNotFound, "")

	w := e.do(req{method: "POST", path: path, origin: self, cookies: admin, header: map[string]string{headerCSRF: csrfOf(admin)}})
	expect(t, w, http.StatusCreated, "")
	var r struct {
		Code      string `json:"code"`
		Path      string `json:"path"`
		ExpiresAt string `json:"expires_at"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &r)
	if len(r.Code) != 14 || r.Path != "/mot-de-passe#"+r.Code || r.ExpiresAt == "" {
		t.Fatalf("reset = %s", w.Body)
	}
	exp, _ := time.Parse(time.RFC3339, r.ExpiresAt)
	if d := time.Until(exp); d < 23*time.Hour || d > 25*time.Hour {
		t.Fatalf("expires in %v", d)
	}

	// The page names the account, whatever case or dashes the code is typed with.
	typed := strings.ToLower(strings.ReplaceAll(r.Code, "-", " "))
	w = lookupReset(e, typed)
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"email":"bob@example.test"`) || !strings.Contains(w.Body.String(), `"display_name":"Bob"`) {
		t.Fatalf("lookup = %s", w.Body)
	}

	// A password too weak is refused, and the code still serves.
	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/password-resets/redeem", body: resetBody(r.Code, "motdepasse"), origin: self}), http.StatusUnprocessableEntity, "validation_failed")
	w = e.do(req{method: "POST", path: "/api/v1/auth/password-resets/redeem", body: resetBody(typed, "a brand new password"), origin: self})
	expect(t, w, http.StatusCreated, "")
	fresh := w.Result().Cookies()
	expect(t, e.do(req{method: "GET", path: "/api/v1/me", cookies: fresh}), http.StatusOK, "")

	// Whoever had the account elsewhere is signed out; the old password no longer works; the code served once.
	if w := e.do(req{method: "GET", path: "/api/v1/me", cookies: bob}); w.Code != http.StatusUnauthorized {
		t.Fatalf("old session still works: %d", w.Code)
	}
	expect(t, login(e, "bob@example.test", "another long password"), http.StatusUnauthorized, "invalid_credentials")
	expect(t, login(e, "bob@example.test", "a brand new password"), http.StatusCreated, "")
	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/password-resets/redeem", body: resetBody(r.Code, "yet another password"), origin: self}), http.StatusGone, "password_reset_invalid")

	// A new code replaces the last one.
	h := map[string]string{headerCSRF: csrfOf(admin)}
	var first, second struct{ Code string }
	_ = json.Unmarshal(e.do(req{method: "POST", path: path, origin: self, cookies: admin, header: h}).Body.Bytes(), &first)
	_ = json.Unmarshal(e.do(req{method: "POST", path: path, origin: self, cookies: admin, header: h}).Body.Bytes(), &second)
	expect(t, lookupReset(e, first.Code), http.StatusGone, "password_reset_invalid")
	expect(t, lookupReset(e, second.Code), http.StatusOK, "")

	// A disabled account gets none until enabled.
	expect(t, e.do(req{method: "PATCH", path: "/api/v1/accounts/" + bobID, body: `{"state":"disabled"}`, origin: self, cookies: admin, header: h}), http.StatusOK, "")
	expect(t, e.do(req{method: "POST", path: path, origin: self, cookies: admin, header: h}), http.StatusForbidden, "forbidden")
}

func TestTheServerCommandGivesALockedOutAdministratorACode(t *testing.T) {
	e := newIDEnv(t)
	_ = e.browserSession()
	dir := t.TempDir()
	file := filepath.Join(dir, identity.LocalResetFile)
	e.svc.SetLocalResetFile(file)

	// The command is told the email in any case; the code is checked by the server, file and all.
	res, err := identity.WriteLocalReset(dir, " Admin@Example.test ", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(res.ExpiresAt); d < 29*time.Minute || d > 31*time.Minute {
		t.Fatalf("expires in %v", d)
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), res.Code) || strings.Contains(string(b), strings.ReplaceAll(res.Code, "-", "")) {
		t.Fatalf("the file holds the code itself: %s", b)
	}
	w := lookupReset(e, res.Code)
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"email":"admin@example.test"`) {
		t.Fatalf("lookup = %s", w.Body)
	}
	w = e.do(req{method: "POST", path: "/api/v1/auth/password-resets/redeem", body: resetBody(res.Code, "the admin remembers now"), origin: self})
	expect(t, w, http.StatusCreated, "")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the used code's file stays: %v", err)
	}
	expect(t, login(e, "admin@example.test", "the admin remembers now"), http.StatusCreated, "")
	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/password-resets/redeem", body: resetBody(res.Code, "and once more please"), origin: self}), http.StatusGone, "password_reset_invalid")

	// An email nobody uses is said so when the code is given.
	res, _ = identity.WriteLocalReset(dir, "nobody@example.test", time.Now())
	w = lookupReset(e, res.Code)
	expect(t, w, http.StatusGone, "password_reset_invalid")
	if !strings.Contains(w.Body.String(), "no account uses the email") {
		t.Fatalf("lookup = %s", w.Body)
	}

	// An expired code is refused, and its file goes.
	res, _ = identity.WriteLocalReset(dir, "admin@example.test", time.Now().Add(-time.Hour))
	expect(t, lookupReset(e, res.Code), http.StatusGone, "password_reset_invalid")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the expired code's file stays: %v", err)
	}
}

func TestGuessedResetCodesAreCounted(t *testing.T) {
	e := newIDEnv(t)
	_ = e.browserSession()
	for i := 0; i < 6; i++ {
		expect(t, lookupReset(e, "ABCD-EFGH-JKMN"), http.StatusGone, "password_reset_invalid")
	}
	expect(t, lookupReset(e, "ABCD-EFGH-JKMN"), http.StatusTooManyRequests, "rate_limited")
}
