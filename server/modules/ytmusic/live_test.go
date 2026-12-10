package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
)

// TestLive fetches a real link through YouTube: YTM_LIVE=<link>, YTM_LIVE_DIR
// keeps the files. Never in CI.
func TestLive(t *testing.T) {
	link := os.Getenv("YTM_LIVE")
	if link == "" {
		t.Skip("YTM_LIVE not set")
	}
	dir := os.Getenv("YTM_LIVE_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	e := newEngine(dir)
	serverNet(t, e.c)
	e.log = func(level, msg string) { t.Logf("%s: %s", level, msg) }
	defer e.close()
	start := time.Now()
	st, err := e.add(ytmusicwire.AddRequest{Link: link})
	if err != nil {
		t.Fatal(err)
	}
	for !st.Complete {
		time.Sleep(time.Second)
		if st, err = e.status(st.Ref); err != nil {
			t.Fatalf("after %v: %v", time.Since(start).Round(time.Second), err)
		}
	}
	t.Logf("%q: %d files, %d bytes, in %v", st.Name, len(st.Files), st.Size, time.Since(start).Round(100*time.Millisecond))
	for _, f := range st.Files {
		fi, err := os.Stat(filepath.Join(dir, "ytmusic", filepath.FromSlash(f.Path)))
		if err != nil || fi.Size() != f.Size {
			t.Errorf("%s: %v", f.Path, err)
		}
		t.Logf("  %s (%d)", f.Path, f.Size)
	}
}
