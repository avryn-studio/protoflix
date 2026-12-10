package offline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

type rootConverter struct{ root string }

func (c *rootConverter) Convert(_ context.Context, s transcoding.ConvertSpec, dir, name string, _ func(float64)) error {
	c.root = s.Root
	return os.WriteFile(filepath.Join(dir, name), []byte("far mp4"), 0o600)
}

type failedStore struct {
	readyStore
	failed id.ID
}

func (s *failedStore) MarkFailed(_ context.Context, c id.ID, _ string) error {
	s.failed = c
	return nil
}

// On a worker, the conversion reads the source through the worker's own
// folder, sends the file and writes nothing of the copies; on the coordinator,
// the file sent becomes the copy (ADR 0020, V2 step 3a).
func TestARemoteConversionIsSplitInTwo(t *testing.T) {
	defer func(f func(string) (int64, bool)) { FreeBytes = f }(FreeBytes)
	FreeBytes = func(string) (int64, bool) { return 0, false }
	copyID, jobID := id.New(), id.New()
	pl, _ := json.Marshal(payload{Copy: id.Encode(id.OfflineCopy, copyID), Spec: transcoding.ConvertSpec{Root: "/srv/films", RelPath: "a.mkv"}})

	if _, ok := PrepareRemote(context.Background(), pl, []string{"/srv/series", "/srv/films"}); !ok {
		t.Fatal("accept does not follow the roots")
	}
	if _, ok := PrepareRemote(context.Background(), pl, []string{"/srv/series"}); ok {
		t.Fatal("accept does not follow the roots")
	}
	conv := &rootConverter{}
	workerDir, sent := t.TempDir(), filepath.Join(t.TempDir(), "sent")
	h := RemoteHandler(conv, func(r string) (string, bool) { return "/mnt/nas/films", r == "/srv/films" }, workerDir,
		func(_ context.Context, j id.ID, path string) error {
			if j != jobID {
				t.Errorf("sent for job %v", j)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(sent, b, 0o600)
		})
	if _, err := h(context.Background(), jobs.Lease{JobID: jobID, Payload: pl, Attempt: 1, MaxAttempts: 3}, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	if conv.root != "/mnt/nas/films" {
		t.Fatalf("read from %q", conv.root)
	}
	if left, _ := os.ReadDir(workerDir); len(left) != 0 {
		t.Fatalf("left on the worker: %v", left)
	}

	copies := t.TempDir()
	store := &failedStore{}
	res, err := ApplyRemote(store, copies, time.Now)(context.Background(), jobs.Job{Payload: pl}, nil, sent)
	if err != nil || string(res) != `{"size_bytes":7}` || store.size != 7 {
		t.Fatalf("apply: %s %v, size %d", res, err, store.size)
	}
	if b, err := os.ReadFile(filepath.Join(copies, fileName(copyID))); err != nil || string(b) != "far mp4" {
		t.Fatalf("copy: %q %v", b, err)
	}
	FailedRemote(store)(context.Background(), jobs.Job{Payload: pl}, jobs.JobError{})
	if store.failed != copyID {
		t.Fatal("a failure for good does not mark the copy")
	}

	// A worker that does not see the folder fails, to be retried elsewhere.
	other := RemoteHandler(conv, func(string) (string, bool) { return "", false }, workerDir, nil)
	_, err = other(context.Background(), jobs.Lease{JobID: jobID, Payload: pl, Attempt: 1, MaxAttempts: 3}, func(float64) {})
	var je *jobs.JobError
	if !errors.As(err, &je) || !je.Retryable || je.Code != "source_not_here" {
		t.Fatalf("no folder: %v", err)
	}
}
