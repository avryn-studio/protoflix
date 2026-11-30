package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"protoflix/server/internal/identity"
)

// YouTube Music is for administrators and the adult accounts that may
// download; a child never, a download right or not (ADR 0051).
func TestYouTubeMusicIsForAccountsThatMayDownload(t *testing.T) {
	a := &ytmusicAPI{}
	for _, c := range []struct {
		name string
		p    identity.Principal
		ok   bool
	}{
		{"admin", identity.Principal{Role: identity.RoleAdmin}, true},
		{"adult who may download", identity.Principal{Role: identity.RoleAdult, Policy: identity.Policy{DownloadsAllowed: true}}, true},
		{"adult who may not", identity.Principal{Role: identity.RoleAdult}, false},
		{"child who may download", identity.Principal{Role: identity.RoleChild, Policy: identity.Policy{DownloadsAllowed: true}}, false},
	} {
		reached := false
		h := a.allowed(func(http.ResponseWriter, *http.Request, identity.Principal) { reached = true })
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", "/api/v1/music/youtube", nil), c.p)
		if reached != c.ok || (!c.ok && w.Code != http.StatusForbidden) {
			t.Errorf("%s: reached %v, %d", c.name, reached, w.Code)
		}
	}
}
