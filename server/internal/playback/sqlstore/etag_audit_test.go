package sqlstore_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/playback"
)

// The ETag of a Direct Play file comes from the file opened, not from the catalogue: a file
// replaced since the last scan gets another, so that no player resumes the new file's bytes
// into what it kept of the old one (audit V1, 11.2).
func TestDirectPlayETagFollowsTheFileOpened(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, AudioTrackID: "a1"})
	first := e.serve(v.Delivery.URL, nil).Header().Get("ETag")
	if first == "" {
		t.Fatal("no ETag")
	}
	p := filepath.Join(e.dir, "Heat (1995).mp4")
	if err := os.WriteFile(p, []byte(e.content+"plus"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	_ = os.Chtimes(p, later, later)
	if second := e.serve(v.Delivery.URL, nil).Header().Get("ETag"); second == first {
		t.Fatalf("same ETag %s after the file was replaced", second)
	}
}
