package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/logging"
)

type stubDetailed struct{}

func (stubDetailed) Error() string { return "engine failed" }
func (stubDetailed) LogDetail() []slog.Attr {
	return []slog.Attr{slog.String("command", "ffmpeg -i fd:"), slog.String("stderr", "Conversion failed!")}
}

// A user who sees an internal error is shown a correlation_id; the admin
// finds the same id in one log line that says where, for whom and why.
func TestInternalErrorLineMatchesTheAnswer(t *testing.T) {
	var logs bytes.Buffer
	recent := logging.NewRecent(0, 0)
	log := logging.New(&logs, slog.LevelInfo, recent)
	account := id.New()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/items/{itemId}/media/{token}", func(w http.ResponseWriter, r *http.Request) {
		ctx := withPrincipalLog(r.Context(), identity.Principal{AccountID: account, SessionID: id.New()})
		writeDomainError(w, r.WithContext(ctx), log, fmt.Errorf("playback: %w", stubDetailed{}))
	})
	h := withCorrelationID(mux)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/items/itm_42/media/secret-token", nil))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", w.Code)
	}
	var p struct {
		CorrelationID string `json:"correlation_id"`
		Detail        string `json:"detail"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if p.CorrelationID == "" || strings.Contains(w.Body.String(), "engine failed") || strings.Contains(w.Body.String(), "ffmpeg") {
		t.Fatalf("answer: %s", w.Body)
	}

	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line); err != nil {
		t.Fatalf("log: %q", logs.String())
	}
	want := map[string]any{
		"level": "ERROR", "msg": "request failed", "correlation_id": p.CorrelationID,
		"account_id": id.Encode(id.Account, account), "route": "/api/v1/items/{itemId}/media/{token}",
		"route.itemId": "itm_42", "code": "internal", "error": "playback: engine failed",
	}
	for k, v := range want {
		if line[k] != v {
			t.Errorf("%s = %v, want %v", k, line[k], v)
		}
	}
	if strings.Contains(logs.String(), "secret-token") {
		t.Error("a route parameter that is not an id reached the log")
	}
	if d, _ := line["error_detail"].(map[string]any); d["stderr"] != "Conversion failed!" {
		t.Errorf("error_detail = %v", line["error_detail"])
	}
	if src, _ := line["source"].(map[string]any); !strings.Contains(fmt.Sprint(src["function"]), "TestInternalErrorLineMatchesTheAnswer") {
		t.Errorf("source = %v, want the handler", line["source"])
	}
	if !strings.Contains(fmt.Sprint(line["error_types"]), "stubDetailed") {
		t.Errorf("error_types = %v", line["error_types"])
	}

	s := recent.Snapshot(slog.LevelWarn)
	if len(s.Groups) != 1 || s.Groups[0].Samples[0].CorrelationID != p.CorrelationID {
		t.Fatalf("recent: %+v", s)
	}
}

// Coded errors on the server's side (5xx) were not logged at all.
type unavailableErr struct{}

func (unavailableErr) Error() string     { return "no transcoder" }
func (unavailableErr) ErrorCode() string { return "transcoder_unavailable" }
func (unavailableErr) HTTPStatus() int   { return http.StatusServiceUnavailable }

func TestCodedServerErrorsAreLogged(t *testing.T) {
	var logs bytes.Buffer
	log := logging.New(&logs, slog.LevelInfo)
	w := httptest.NewRecorder()
	writeDomainError(w, httptest.NewRequest("GET", "/x", nil), log, unavailableErr{})
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(logs.String(), `"code":"transcoder_unavailable"`) || !strings.Contains(logs.String(), `"level":"WARN"`) {
		t.Fatalf("%d %s", w.Code, logs.String())
	}
	logs.Reset()
	writeDomainError(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil), log, &identity.Error{Code: "not_found", Message: "no"})
	if logs.Len() != 0 {
		t.Fatalf("a client error was logged: %s", logs.String())
	}
}

// A library folder the service may not write (ProtectSystem=strict without
// ReadWritePaths=) answered 500 internal on a film's deletion (Zetta,
// 2026-12-11): it is a 409 with its own code, the path in the log only.
func TestReadOnlyFolderIsSaid(t *testing.T) {
	var logs bytes.Buffer
	log := logging.New(&logs, slog.LevelInfo)
	w := httptest.NewRecorder()
	err := &fs.PathError{Op: "removeat", Path: "Film (1979)/Film (1979).mkv", Err: syscall.EROFS}
	writeDomainError(w, httptest.NewRequest("DELETE", "/api/v1/admin/items/itm_1", nil), log, fmt.Errorf("delete: %w", err))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"library_read_only"`) || strings.Contains(w.Body.String(), "Film (1979)") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if !strings.Contains(logs.String(), `"level":"WARN"`) || !strings.Contains(logs.String(), "read-only file system") {
		t.Fatalf("log: %s", logs.String())
	}
}

func TestAdminReadsRecentErrors(t *testing.T) {
	recent := logging.NewRecent(0, 0)
	log := logging.New(&bytes.Buffer{}, slog.LevelInfo, recent)
	e := newIDEnv(t, func(o *Options) { o.Logger, o.RecentErrors = log, recent })
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	expect(t, w, http.StatusCreated, "")
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	log.Error("scanner: walk failed", slog.Any("error", errors.New("input/output error")), slog.String("component", "scanner"))
	log.Warn("slow disk", slog.String("component", "guardian"))

	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/errors"}), http.StatusUnauthorized, "unauthenticated")
	w = e.do(req{method: "GET", path: "/api/v1/admin/errors?level=error", header: auth})
	expect(t, w, http.StatusOK, "")
	var s logging.Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Groups) != 1 || s.Groups[0].Component != "scanner" || s.Groups[0].Samples[0].Error != "input/output error" {
		t.Fatalf("errors: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/errors?level=debug", header: auth}), http.StatusBadRequest, "bad_request")
	w = e.do(req{method: "GET", path: "/api/v1/admin/errors?correlation_id=0000ffff0000", header: auth})
	if !strings.Contains(w.Body.String(), `"groups":[]`) {
		t.Fatalf("filter by request: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/errors?correlation_id=4f2a", header: auth}), http.StatusBadRequest, "bad_request")
	// The reference a person was shown: the id's first 12 characters, any case.
	log.ErrorContext(logging.WithCorrelationID(context.Background(), "4f2a1c9e0b7d55aa66bb77cc88dd99ee"), "playback: request failed")
	w = e.do(req{method: "GET", path: "/api/v1/admin/errors?correlation_id=4F2A1C9E0B7D", header: auth})
	if !strings.Contains(w.Body.String(), `"message":"playback: request failed"`) || strings.Contains(w.Body.String(), "scanner") {
		t.Fatalf("filter by reference: %s", w.Body)
	}
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/admin/errors", header: auth}), http.StatusNoContent, "")
	if n := len(recent.Snapshot(slog.LevelWarn).Groups); n != 0 {
		t.Fatalf("%d groups left", n)
	}
}

func TestAdminChangesTheLogLevelForAWhile(t *testing.T) {
	recent := logging.NewRecent(0, 0)
	lv := logging.NewLevel(slog.LevelInfo)
	log := logging.NewWith(&bytes.Buffer{}, logging.Options{Level: lv, Recent: recent})
	e := newIDEnv(t, func(o *Options) { o.Logger, o.RecentErrors, o.LogLevel = log, recent, lv })
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	w = e.do(req{method: "PUT", path: "/api/v1/admin/logging", body: `{"level":"debug","minutes":5}`, header: auth})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"level":"debug"`) || !strings.Contains(w.Body.String(), `"base":"info"`) || !strings.Contains(w.Body.String(), `"until"`) {
		t.Fatalf("state: %s", w.Body)
	}
	if l, _ := lv.Get(); l != slog.LevelDebug {
		t.Fatalf("level = %v", l)
	}
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/logging", body: `{"level":"loud"}`, header: auth}), http.StatusBadRequest, "bad_request")
	expect(t, e.do(req{method: "PUT", path: "/api/v1/admin/logging", body: `{"level":"info"}`, header: auth}), http.StatusOK, "")
	w = e.do(req{method: "GET", path: "/api/v1/admin/logging", header: auth})
	if strings.Contains(w.Body.String(), "until") {
		t.Fatalf("back to the base level, still temporary: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/logging"}), http.StatusUnauthorized, "unauthenticated")
}
