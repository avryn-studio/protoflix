package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/buildinfo"
)

func testHandler(checks ...Check) http.Handler {
	return NewHandler(Options{
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build:       buildinfo.Info{Version: "1.2.3", Commit: "abc"},
		Roles:       []string{"api"},
		ReadyChecks: checks,
	})
}

func do(h http.Handler, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) apierror.Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != apierror.ContentType {
		t.Fatalf("Content-Type = %q, want %q", ct, apierror.ContentType)
	}
	var p apierror.Problem
	if err := json.NewDecoder(rec.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLive(t *testing.T) {
	rec := do(testHandler(), "GET", "/livez", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "alive") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestReady(t *testing.T) {
	ok := Check{Name: "db", Func: func(context.Context) error { return nil }}
	if rec := do(testHandler(ok), "GET", "/readyz", nil); rec.Code != http.StatusOK {
		t.Fatalf("ready: got %d", rec.Code)
	}
	bad := Check{Name: "db", Func: func(context.Context) error { return errors.New("dial tcp 10.0.0.5: refused") }}
	rec := do(testHandler(ok, bad), "GET", "/readyz", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("not ready: got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Error("readiness body leaks the check error")
	}
}

func TestServerInfo(t *testing.T) {
	rec := do(testHandler(), "GET", "/api/v1/server/info", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	var info serverInfo
	if err := json.NewDecoder(rec.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Version != "1.2.3" || info.APIVersion != "v1" || len(info.Roles) != 1 {
		t.Fatalf("info = %+v", info)
	}
}

func TestNotFoundIsStructured(t *testing.T) {
	rec := do(testHandler(), "GET", "/api/v1/nope", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p.Code != apierror.CodeNotFound || p.CorrelationID == "" {
		t.Fatalf("problem = %+v", p)
	}
}

func TestMethodNotAllowedIsStructured(t *testing.T) {
	rec := do(testHandler(), "POST", "/livez", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got %d", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Errorf("Allow = %q", allow)
	}
	if p := decodeProblem(t, rec); p.Code != apierror.CodeMethodNotAllowed {
		t.Fatalf("problem = %+v", p)
	}
}

func TestCorrelationID(t *testing.T) {
	h := testHandler()
	rec := do(h, "GET", "/livez", map[string]string{RequestIDHeader: "client-trace-0001"})
	if got := rec.Header().Get(RequestIDHeader); got != "client-trace-0001" {
		t.Errorf("valid id not reused: %q", got)
	}
	for _, bad := range []string{"short", "has space in it", strings.Repeat("x", 65), "inject\nnewline-0001"} {
		rec := do(h, "GET", "/livez", map[string]string{RequestIDHeader: bad})
		got := rec.Header().Get(RequestIDHeader)
		if got == bad || !validRequestID(got) {
			t.Errorf("invalid id %q: response id %q", bad, got)
		}
	}
}

func TestPanicBecomesStructured500(t *testing.T) {
	h := withCorrelationID(withRecover(slog.New(slog.NewTextHandler(io.Discard, nil)),
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("secret /mnt/media/x.mkv") })))
	rec := do(h, "GET", "/", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "/mnt/media") {
		t.Error("panic value leaked to client")
	}
	if p := decodeProblem(t, rec); p.Code != apierror.CodeInternal {
		t.Fatalf("problem = %+v", p)
	}
}

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.2:5000"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.7")
	if got := clientIP(req, proxies); got != "203.0.113.9" {
		t.Errorf("trusted proxy: got %s", got)
	}
	req.RemoteAddr = "198.51.100.4:5000"
	if got := clientIP(req, proxies); got != "198.51.100.4" {
		t.Errorf("untrusted peer must not be able to spoof: got %s", got)
	}
	// A proxy may append its own line after the one the client sent.
	req.RemoteAddr = "10.0.0.2:5000"
	req.Header.Set("X-Forwarded-For", "192.168.1.2")
	req.Header.Add("X-Forwarded-For", "203.0.113.9")
	if got := clientIP(req, proxies); got != "203.0.113.9" {
		t.Errorf("spoofed first header line: got %s", got)
	}
	req.Header.Del("X-Forwarded-For")
	if _, known := resolveClient(req, proxies); known {
		t.Error("a trusted proxy naming no client must not count as a known client")
	}
}
