package privatespace

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// raceStore runs an abort at the moment a write reads its upload: the narrowest window.
type raceStore struct {
	capStore
	during  func()
	deleted bool
}

func (r *raceStore) Upload(_ context.Context, uploadID id.ID) (Upload, error) {
	if r.deleted {
		return Upload{}, ErrNotFound
	}
	u := r.ups[0] // read, then the abort comes before the caller goes on
	if r.during != nil {
		f := r.during
		r.during = nil
		f()
	}
	return u, nil
}

func (r *raceStore) DeleteUpload(context.Context, id.ID) error           { r.deleted = true; return nil }
func (r *raceStore) TouchUpload(context.Context, id.ID, time.Time) error { return nil }

// An abort that comes while a write reads its upload either waits its turn, or wins and the
// write then finds nothing: never a write into an upload whose room was freed, never a .part
// left behind (audit V1, 3.3).
func TestAnAbortDuringAWriteLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	acct := id.New()
	u := Upload{ID: id.New(), Account: acct, Filename: "a.mkv", Size: 10}
	store := &raceStore{capStore: capStore{ups: []Upload{u}}}
	s := &Service{store: store, o: Options{Dir: dir, MinFree: 1, Now: time.Now,
		Free: func(string) (int64, bool) { return 1 << 40, true }}, busy: map[id.ID]bool{}}
	if err := os.MkdirAll(dir+"/.incoming", 0o700); err != nil {
		t.Fatal(err)
	}
	p := identity.Principal{AccountID: acct}
	var abortErr error
	store.during = func() {
		store.during = nil
		abortErr = s.Abort(context.Background(), p, u.ID)
	}
	_, _, err := s.Append(context.Background(), p, u.ID, 0, strings.NewReader("12345"))
	if abortErr == nil {
		if err == nil {
			t.Fatal("the write went on into an aborted upload")
		}
		if _, statErr := os.Stat(s.partPath(u.ID)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("a .part was left for an aborted upload: %v", statErr)
		}
	} else if !errors.Is(abortErr, ErrBusy) {
		t.Fatalf("abort: %v", abortErr)
	}
}
