package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/platform/logging"
)

func TestErrorReportRoutes(t *testing.T) {
	recent := logging.NewRecent(0, 0)
	log := logging.New(&bytes.Buffer{}, slog.LevelInfo, recent)
	reports := errorreport.New(errorreport.Options{Recent: recent, Version: "test"})
	e := newIDEnv(t, func(o *Options) { o.Logger, o.RecentErrors, o.ErrorReports = log, recent, reports })
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	expect(t, w, http.StatusCreated, "")
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	log.Error("scanner: walk failed", slog.Any("error", errors.New("open /srv/media/Films/Le Secret: input/output error")),
		slog.String("component", "scanner"))
	log.Warn("slow disk")

	w = e.do(req{method: "GET", path: "/api/v1/admin/error-reports", header: auth})
	expect(t, w, http.StatusOK, "")
	var p struct {
		Mode    string `json:"mode"`
		Sending string `json:"sending"`
		Pending []struct {
			ID     string             `json:"id"`
			Report errorreport.Report `json:"report"`
		} `json:"pending"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Mode != "ask" || p.Sending != "copy" || len(p.Pending) != 1 || p.Pending[0].Report.Message != "scanner: walk failed" {
		t.Fatalf("pending: %s", w.Body)
	}
	if strings.Contains(w.Body.String(), "Secret") || strings.Contains(w.Body.String(), "/srv") {
		t.Fatalf("personal data in the reports: %s", w.Body)
	}
	id := p.Pending[0].ID

	w = e.do(req{method: "GET", path: "/api/v1/admin/errors/" + id + "/report", header: auth})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"fingerprint":"`+id+`"`) {
		t.Fatalf("report: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/errors/nope/report", header: auth}), http.StatusNotFound, "not_found")

	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/error-reports/answers", body: `{"group_ids":["` + id + `"],"decision":"maybe"}`, header: auth}), http.StatusBadRequest, "bad_request")
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/error-reports/answers", body: `{"group_ids":["` + id + `"],"decision":"copied"}`, header: auth}), http.StatusNoContent, "")
	w = e.do(req{method: "GET", path: "/api/v1/admin/error-reports", header: auth})
	if !strings.Contains(w.Body.String(), `"pending":[]`) {
		t.Fatalf("still pending: %s", w.Body)
	}

	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{"mode":"auto"}`, header: auth}), http.StatusConflict, "not_available")
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{"sending":true}`, header: auth}), http.StatusConflict, "not_available")
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{"mode":"never"}`, header: auth}), http.StatusOK, "")
	if reports.Mode() != errorreport.ModeNever {
		t.Fatalf("mode = %s", reports.Mode())
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/error-reports"}), http.StatusUnauthorized, "unauthenticated")
}

func TestTheAdminSwitchesSendingOn(t *testing.T) {
	recent := logging.NewRecent(0, 0)
	log := logging.New(&bytes.Buffer{}, slog.LevelInfo, recent)
	sent := 0
	reports := errorreport.New(errorreport.Options{Recent: recent, Version: "test", Reception: "protoflix.club",
		Send: func(context.Context, errorreport.Report) error { sent++; return nil }})
	e := newIDEnv(t, func(o *Options) { o.Logger, o.RecentErrors, o.ErrorReports = log, recent, reports })
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	w = e.do(req{method: "GET", path: "/api/v1/admin/error-reports", header: auth})
	if !strings.Contains(w.Body.String(), `"reception":"protoflix.club"`) || !strings.Contains(w.Body.String(), `"sending_enabled":false`) || !strings.Contains(w.Body.String(), `"sending":"copy"`) {
		t.Fatalf("off by default: %s", w.Body)
	}
	log.Error("boom")
	id := reports.Pending()[0].ID
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/error-reports/send", body: `{"group_ids":["` + id + `"]}`, header: auth}), http.StatusConflict, "sending_off")
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{"mode":"auto"}`, header: auth}), http.StatusConflict, "sending_off")
	if sent != 0 {
		t.Fatal("a report left before the switch")
	}

	w = e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{"sending":true}`, header: auth})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"sending_enabled":true`) {
		t.Fatalf("switch on: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/error-reports/send", body: `{"group_ids":["` + id + `"]}`, header: auth}), http.StatusOK, "")
	if sent != 1 {
		t.Fatalf("sent %d", sent)
	}
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{"mode":"auto"}`, header: auth}), http.StatusOK, "")
	w = e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{"sending":false}`, header: auth})
	if !strings.Contains(w.Body.String(), `"mode":"ask"`) || !strings.Contains(w.Body.String(), `"sending_enabled":false`) {
		t.Fatalf("switch off: %s", w.Body)
	}
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/error-reports/settings", body: `{}`, header: auth}), http.StatusBadRequest, "bad_request")
}
