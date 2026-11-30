package offline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

type readyStore struct {
	Store
	size  int64
	known map[id.ID]bool
}

func (s *readyStore) Exists(context.Context, id.ID) (bool, error) { return true, nil }
func (s *readyStore) MarkReady(_ context.Context, _ id.ID, size int64, _ time.Time) error {
	s.size = size
	return nil
}

type dirConverter struct{ dir string }

func (c *dirConverter) Convert(_ context.Context, _ transcoding.ConvertSpec, dir, name string, _ func(float64)) error {
	c.dir = dir
	return os.WriteFile(filepath.Join(dir, name), []byte("mp4"), 0o600)
}

// The engine writes in a folder of this conversion only, not beside the other
// copies (audit V1, zone 12.1); the copy lands in the folder, the job's goes.
func TestConversionWritesInItsOwnFolder(t *testing.T) {
	defer func(f func(string) (int64, bool)) { FreeBytes = f }(FreeBytes)
	FreeBytes = func(string) (int64, bool) { return 0, false }
	dir := t.TempDir()
	copyID := id.New()
	pl, _ := json.Marshal(payload{Copy: id.Encode(id.OfflineCopy, copyID)})
	store, conv := &readyStore{}, &dirConverter{}
	h := Handler(store, conv, dir, time.Now)
	if _, err := h(context.Background(), jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 3}, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(conv.dir) != dir || !strings.HasSuffix(conv.dir, workSuffix) {
		t.Fatalf("engine's folder %s, in %s", conv.dir, dir)
	}
	if _, err := os.Stat(conv.dir); !os.IsNotExist(err) {
		t.Errorf("work folder left: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, fileName(copyID))); err != nil || string(b) != "mp4" || store.size != 3 {
		t.Errorf("copy: %q %v, size %d", b, err, store.size)
	}
}

func (s *readyStore) IDs(context.Context) (map[id.ID]bool, error) { return s.known, nil }

// The daily cleaning keeps the folder of a conversion under way, and removes
// one a crash left, with what is inside.
func TestCleaningRemovesAbandonedConversionFolders(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	live, left := id.New(), id.New()
	store := &readyStore{known: map[id.ID]bool{live: true, left: true}}
	for _, c := range []id.ID{live, left} {
		base := id.Encode(id.OfflineCopy, c)
		if err := os.MkdirAll(filepath.Join(dir, base+workSuffix), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, base+workSuffix, base+".part.mp4"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, id.Encode(id.OfflineCopy, left)+workSuffix, id.Encode(id.OfflineCopy, left)+".part.mp4"), old, old); err != nil {
		t.Fatal(err)
	}
	New(Options{Store: store, Dir: dir, Now: func() time.Time { return now }}).clean(context.Background())
	if _, err := os.Stat(filepath.Join(dir, id.Encode(id.OfflineCopy, live)+workSuffix)); err != nil {
		t.Errorf("conversion under way removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, id.Encode(id.OfflineCopy, left)+workSuffix)); !os.IsNotExist(err) {
		t.Errorf("abandoned conversion kept: %v", err)
	}
}
