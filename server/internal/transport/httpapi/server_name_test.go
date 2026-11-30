package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The server's name: asked at install, changed by an admin, shown by
// /server/info and invitations (V1 review, 1.11 and 5.8).
func TestServerNameRoutes(t *testing.T) {
	e := newIDEnv(t)
	name := func() string {
		t.Helper()
		w := e.do(req{method: "GET", path: "/api/v1/server/info"})
		expect(t, w, http.StatusOK, "")
		var info struct{ Name string }
		_ = json.Unmarshal(w.Body.Bytes(), &info)
		return info.Name
	}
	if n := name(); n != "ProtoFlix" {
		t.Fatalf("before install: %q", n)
	}
	// A name that cannot be kept refuses the install, and creates no account.
	bad := strings.Replace(setupBody, `"device"`, `"server_name":"   ","session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: bad, origin: self})
	expect(t, w, http.StatusUnprocessableEntity, "validation_failed")
	if !strings.Contains(w.Body.String(), `"server_name":"must not be empty"`) {
		t.Fatalf("field error: %s", w.Body)
	}
	body := strings.Replace(setupBody, `"device"`, `"server_name":"  Salon de Lou ","session_mode":"token","device"`, 1)
	w = e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	expect(t, w, http.StatusCreated, "")
	if n := name(); n != "Salon de Lou" {
		t.Fatalf("after install: %q", n)
	}
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	put := func(v string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"name": v})
		return e.do(req{method: "PUT", path: "/api/v1/admin/server/name", header: auth, body: string(b)})
	}
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/server/name", body: `{"name":"X"}`}), http.StatusForbidden, "csrf_rejected")
	for v, msg := range map[string]string{
		"":                      "must not be empty",
		" \t ":                  "must not be empty",
		strings.Repeat("é", 61): "at most 60 characters",
		"Salon\nCuisine":        "must not contain control characters",
	} {
		w := put(v)
		expect(t, w, http.StatusUnprocessableEntity, "validation_failed")
		if !strings.Contains(w.Body.String(), `"server_name":"`+msg+`"`) {
			t.Errorf("%q: %s", v, w.Body)
		}
	}
	w = put(" " + strings.Repeat("é", 60) + " ")
	expect(t, w, http.StatusOK, "")
	w = put(" Maison ")
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"name":"Maison"`) || name() != "Maison" {
		t.Fatalf("renamed: %s, %q", w.Body, name())
	}

	w = e.do(req{method: "POST", path: "/api/v1/invitations", header: auth, body: `{"role":"adult"}`})
	expect(t, w, http.StatusCreated, "")
	var inv struct{ Code string }
	_ = json.Unmarshal(w.Body.Bytes(), &inv)
	w = e.do(req{method: "GET", path: "/api/v1/invitations/by-code/" + inv.Code})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"server_name":"Maison"`) {
		t.Fatalf("invitation: %s", w.Body)
	}
}
