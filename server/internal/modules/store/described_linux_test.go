//go:build linux && (amd64 || arm64)

package store

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/surfaces"
)

// The engine and a described module, both from the signed repository: the module
// starts confined, on the engine whose files are checked first.
func TestDescribedModuleFromTheRepositoryRuns(t *testing.T) {
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<rss version="2.0"><channel><title>T</title><item><title>Signé</title><guid>1</guid></item></channel></rss>`)
	}))
	defer feed.Close()
	w := newWorld(t)
	realStore(t, w)
	edir, ed := engineDir(t, program(t, "blueprint", "../../../modules/blueprint"))
	w.publishDir(edir, ed, 1)
	dir, d := describedDir(t, "rss-accueil", "demo.rss", nil)
	w.publishDir(dir, d, 1)
	w.check()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, def := range []external.Definition{ed, d} {
		if err := w.store.Install(ctx, OfficialID, def.ID, 1, capabilityDigest(def), false); err != nil {
			t.Fatal(err)
		}
	}
	// The test feed is on this machine: on the administrator's word only.
	settings := map[string]json.RawMessage{"feed_url": json.RawMessage(`"` + feed.URL + `"`), "count": json.RawMessage(`5`),
		external.LocalNetworkKey: json.RawMessage(`true`)}
	on := true
	if _, err := w.cat.Update(ctx, d.ID, &on, settings, nil); err != nil {
		t.Fatal(err)
	}
	m := w.store.running[d.ID].(*external.Module)
	var raw json.RawMessage
	deadline := time.Now().Add(20 * time.Second)
	for {
		var err error
		raw, err = m.Render(ctx, surfaces.Request{Surface: "row", Subject: "Zm9vYmFyYmF6cXV4", Locale: "fr"})
		if err == nil || time.Now().After(deadline) {
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(string(raw), "Signé") {
		t.Fatalf("row %s", raw)
	}
	// The engine's program changed on disk: the module does not start again.
	e := w.store.Engine(ed.ID, 1)
	if err := writeFile(e.ExecDir+"/"+e.Program, "#!/bin/sh\nexit 0\n"); err != nil {
		t.Fatal(err)
	}
	off := false
	if _, err := w.cat.Update(ctx, d.ID, &off, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.cat.Update(ctx, d.ID, &on, nil, nil); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(20 * time.Second)
	for {
		err := m.Check(ctx)
		if err != nil && strings.Contains(err.Error(), "moteur") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a changed engine started: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// writeFile replaces a file, even one being run.
func writeFile(path, body string) error {
	if err := os.WriteFile(path+".new", []byte(body), 0o755); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
