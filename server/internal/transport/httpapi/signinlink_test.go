package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func createSignInLink(t *testing.T, e *idEnv, auth map[string]string) (linkID, token string) {
	t.Helper()
	w := e.do(req{method: "POST", path: "/api/v1/me/sign-in-links", header: auth})
	expect(t, w, http.StatusCreated, "")
	var l struct {
		ID        string   `json:"id"`
		Token     string   `json:"token"`
		ExpiresAt string   `json:"expires_at"`
		LANURLs   []string `json:"lan_urls"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	if !strings.HasPrefix(l.ID, "sil_") || len(l.Token) < 40 || l.ExpiresAt == "" || l.LANURLs == nil {
		t.Fatalf("link: %s", w.Body)
	}
	return l.ID, l.Token
}

func redeem(token string) string {
	return `{"token":"` + token + `","device":{"name":"Pixel 9 Pro","client":"protoflix-mobile"}}`
}

func TestASignInLinkGivesItsAccountToOnePhone(t *testing.T) {
	e := newIDEnv(t)
	auth := nativeSession(t, e)
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/sign-in-links", origin: self}), http.StatusUnauthorized, "unauthenticated")
	linkID, token := createSignInLink(t, e, auth)

	w := e.do(req{method: "GET", path: "/api/v1/me/sign-in-links/" + linkID, header: auth})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"state":"pending"`) {
		t.Fatalf("state: %s", w.Body)
	}

	w = e.do(req{method: "POST", path: "/api/v1/auth/sign-in-links/redeem", body: redeem(token), origin: self})
	expect(t, w, http.StatusCreated, "")
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("a phone's session must not set cookies")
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

	// The web hears which phone used it; the phone that scans it again is told so.
	w = e.do(req{method: "GET", path: "/api/v1/me/sign-in-links/" + linkID, header: auth})
	if !strings.Contains(w.Body.String(), `"state":"used"`) || !strings.Contains(w.Body.String(), `"device_name":"Pixel 9 Pro"`) {
		t.Fatalf("state: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/auth/sign-in-links/redeem", body: redeem(token), origin: self}), http.StatusGone, "sign_in_link_used")
}

func TestUnknownSignInLinksAreRefusedAndCounted(t *testing.T) {
	e := newIDEnv(t)
	auth := nativeSession(t, e)
	expect(t, e.do(req{method: "GET", path: "/api/v1/me/sign-in-links/sil_nope", header: auth}), http.StatusNotFound, "not_found")
	for i := 0; i < 6; i++ {
		expect(t, e.do(req{method: "POST", path: "/api/v1/auth/sign-in-links/redeem", body: redeem("guess"), origin: self}), http.StatusGone, "sign_in_link_expired")
	}
	w := e.do(req{method: "POST", path: "/api/v1/auth/sign-in-links/redeem", body: redeem("guess"), origin: self})
	expect(t, w, http.StatusTooManyRequests, "rate_limited")
}
