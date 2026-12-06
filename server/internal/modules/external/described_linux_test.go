//go:build linux && (amd64 || arm64)

package external

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/surfaces"
)

func buildEngine(t *testing.T) []byte {
	t.Helper()
	path := os.Getenv("EXTERNAL_ENGINE")
	if path == "" {
		path = filepath.Join(t.TempDir(), "blueprint")
		cmd := exec.Command("go", "build", "-o", path, "../../../modules/blueprint")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, b)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func launcher(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrap := filepath.Join(t.TempDir(), "launcher.sh")
	body := fmt.Sprintf("#!/bin/sh\nEXTERNAL_TEST_LAUNCHER=1 exec %q \"$@\"\n", self)
	if err := os.WriteFile(wrap, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return wrap
}

const testFeed = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Journal</title>
<entry><title>Bonjour</title><link href="https://example.org/a"/><id>urn:a</id><updated>2026-11-08T09:00:00Z</updated><summary>Premier</summary></entry>
</feed>`

// A described module from a development folder: the real engine, started by the
// confining launcher, reaches only the address the administrator set, through the
// broker, and fills its surfaces (ADR 0038, lots 3 and 4).
func TestDescribedModuleRunsConfined(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, testFeed)
	}))
	defer srv.Close()
	root := t.TempDir()
	engineLayout(t, root, buildEngine(t))
	layout(t, root, "rss-accueil", nil)
	layout(t, root, "exemple-surfaces", nil)
	mods, errs := Discover(root, nil, Options{DataDir: filepath.Join(t.TempDir(), "data"), Launcher: launcher(t), Development: true,
		MinBackoff: 10 * time.Millisecond, MaxBackoff: 40 * time.Millisecond})
	if len(errs) > 0 || len(mods) != 2 {
		t.Fatalf("%v", errs)
	}
	byID := map[string]*Module{}
	for _, m := range mods {
		byID[m.def.ID] = m
		t.Cleanup(m.Close)
	}
	rss, demo := byID["x.rss_accueil"], byID["exemple.decrit"]
	if u := rss.Unavailable(); u != "" {
		t.Fatal(u)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The test feed is on this machine: on the administrator's word only (LocalNetworkKey).
	rss.Configure(ctx, true, map[string]any{"feed_url": srv.URL + "/feed", "count": 10.0, LocalNetworkKey: true})
	waitUntil(t, "the module is ready", func() bool { return rss.Check(ctx) == nil })
	raw, err := rss.Render(ctx, surfaces.Request{Surface: "row", Subject: "Zm9vYmFyYmF6cXV4", Locale: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"title":"Bonjour"`) || !strings.Contains(string(raw), `"subtitle":"2026-11-08"`) {
		t.Errorf("row %s", raw)
	}
	// Another address than the one set is refused by the broker: the row says so.
	rss.Configure(ctx, true, map[string]any{"feed_url": "http://127.0.0.1:1/feed", "count": 10.0, LocalNetworkKey: true})
	waitUntil(t, "the new address is taken", func() bool {
		raw, err = rss.Render(ctx, surfaces.Request{Surface: "row", Subject: "Zm9vYmFyYmF6cXV4", Locale: "en"})
		return err == nil && strings.Contains(string(raw), "The feed does not answer")
	})

	// The demo keeps its values in its own data folder, per person.
	demo.Configure(ctx, true, map[string]any{})
	waitUntil(t, "the demo is ready", func() bool { return demo.Check(ctx) == nil })
	who := "Zm9vYmFyYmF6cXV4"
	if _, err := demo.Action(ctx, surfaces.Request{Surface: "page", Subject: who, Locale: "fr"}, "count", nil); err != nil {
		t.Fatal(err)
	}
	raw, err = demo.Render(ctx, surfaces.Request{Surface: "page", Subject: who, Locale: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Blocks []struct {
			Items []struct{ Value string } `json:"items"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &page); err != nil || page.Blocks[0].Items[0].Value != "1" {
		t.Fatalf("page %s %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(demo.DataDir(), "blueprint", "subjects", who+".json")); err != nil {
		t.Errorf("kept values: %v", err)
	}
}
