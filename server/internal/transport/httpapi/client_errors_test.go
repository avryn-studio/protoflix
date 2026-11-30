package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"protoflix/server/internal/platform/logging"
)

func TestAppsReportTheirErrors(t *testing.T) {
	recent := logging.NewRecent(0, 0)
	var logs bytes.Buffer
	log := logging.New(&logs, slog.LevelInfo, recent)
	e := newIDEnv(t, func(o *Options) { o.Logger, o.RecentErrors = log, recent })
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	report := `{"client":"tv","version":"0.9.3","kind":"java.lang.IllegalStateException","message":"player gone\nfake line","where":"PlayerScreen","stack":"at dev.protoflix.tv.Player.play(Player.kt:12)","fatal":true}`
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: report, header: auth}), http.StatusNoContent, "")
	s := recent.Snapshot(slog.LevelError)
	if len(s.Groups) != 1 || s.Groups[0].Component != "app.tv" || s.Groups[0].Message != "app error: java.lang.IllegalStateException" {
		t.Fatalf("groups: %+v", s.Groups)
	}
	if !strings.Contains(s.Groups[0].Source, "PlayerScreen") || s.Groups[0].Samples[0].Attrs["client_version"] != "0.9.3" {
		t.Fatalf("group: %+v", s.Groups[0])
	}
	if strings.Count(strings.TrimSpace(logs.String()), "\n") != strings.Count(strings.TrimSpace(logs.String()), "}\n{") {
		t.Fatalf("a client message broke a line: %q", logs.String())
	}
	// The place in the app's code becomes the line's source, and the report's.
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: `{"client":"web","kind":"RangeError","where":"/titre/{x}","frame":"assets/index-Bx9_k.js:1:23456","fatal":true}`, header: auth}), http.StatusNoContent, "")
	var site string
	for _, g := range recent.Snapshot(slog.LevelError).Groups {
		if g.Message == "app error: RangeError" {
			site = g.Source
		}
	}
	if site != "/titre/{x} (assets/index-Bx9_k.js:1:23456)" {
		t.Fatalf("source = %q", site)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: `{"client":"web","kind":"E","frame":"https://pf.example.home/assets/x.js:1:2"}`, header: auth}), http.StatusBadRequest, "bad_request")

	// A problem the app got past is a warning.
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: `{"client":"web","kind":"TypeError","where":"/titre/{id}"}`, header: auth}), http.StatusNoContent, "")
	if n := len(recent.Snapshot(slog.LevelWarn).Groups); n != 3 {
		t.Fatalf("warning not kept: %d", n)
	}
	for _, bad := range []string{
		`{"client":"car","kind":"TypeError"}`,
		`{"client":"web","kind":"Le Secret de Famille"}`,
		`{"client":"web","kind":"TypeError","where":"/titre/Le Secret?x=1"}`,
	} {
		expect(t, e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: bad, header: auth}), http.StatusBadRequest, "bad_request")
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: `{"client":"web","kind":"E"}`, origin: self}), http.StatusUnauthorized, "unauthenticated")
	for i := 0; i < clientErrorsPerMinute; i++ {
		e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: `{"client":"web","kind":"E"}`, header: auth})
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/client-errors", body: `{"client":"web","kind":"E"}`, header: auth}), http.StatusTooManyRequests, "rate_limited")
}
