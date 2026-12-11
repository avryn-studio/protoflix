package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/platform/buildinfo"
)

func TestWebInterfaceIsServed(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "web")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<!doctype html>page", "assets/app-abc.js": "code", "assets/app-abc.js.map": "{\"mappings\":\"\"}", "logo.svg": "<svg/>"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"}, WebDir: dir})
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	for _, c := range []struct {
		path, body string
		status     int
	}{
		{"/", "page", 200},
		{"/films/itm_123", "page", 200}, // the interface's own routes
		{"/assets/app-abc.js", "code", 200},
		{"/logo.svg", "<svg/>", 200},
		{"/assets/absent.js", "", 404},
		{"/assets/app-abc.js.map", "", 404}, // a source map, even left by a build (ADR 0053)
		{"/../secret.txt", "", 404},
		{"/assets/../../secret.txt", "", 404},
	} {
		w := get(c.path)
		if w.Code != c.status || (c.body != "" && !strings.Contains(w.Body.String(), c.body)) || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s: %d %q", c.path, w.Code, w.Body.String())
		}
	}
	// The API keeps its own answers, never a page.
	if w := get("/api/v1/nothing"); w.Code != 404 || strings.Contains(w.Body.String(), "page") || !strings.Contains(w.Header().Get("Content-Type"), "problem+json") {
		t.Errorf("api: %d %s %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if w := get("/livez"); w.Code != 200 || strings.Contains(w.Body.String(), "page") {
		t.Errorf("livez: %d %q", w.Code, w.Body.String())
	}
	if w := get("/api/v1/server/info"); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "json") {
		t.Errorf("info: %d", w.Code)
	}
	// Headers, and a page never stored for long; hashed assets are.
	if w := get("/"); w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("headers: %v", w.Header())
	}
	if w := get("/assets/app-abc.js"); !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset headers: %v", w.Header())
	}
	r := httptest.NewRequest("POST", "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code == http.StatusOK {
		t.Errorf("POST /: %d", w.Code)
	}
}
