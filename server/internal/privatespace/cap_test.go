package privatespace

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type capStore struct {
	Store
	ups []Upload
}

func (c *capStore) Uploads(_ context.Context, account id.ID) ([]Upload, error) {
	var out []Upload
	for _, u := range c.ups {
		if u.Account == account {
			out = append(out, u)
		}
	}
	return out, nil
}

func (c *capStore) ExpiredUploads(context.Context, time.Time) ([]Upload, error) { return c.ups, nil }

func (c *capStore) CreateUpload(_ context.Context, u Upload) error {
	c.ups = append(c.ups, u)
	return nil
}

func TestCapOnAllSpaces(t *testing.T) {
	dir := t.TempDir()
	store := &capStore{}
	s := &Service{store: store, o: Options{Dir: dir, MaxTotal: 10000, MinFree: 1, Now: time.Now,
		Free: func(string) (int64, bool) { return 1 << 40, true }}, busy: map[id.ID]bool{}}
	a, b := id.New(), id.New()
	if err := os.MkdirAll(s.accountDir(a), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.accountDir(a), "film.mkv"), make([]byte, 6000), 0o600); err != nil {
		t.Fatal(err)
	}
	// What is on its way is not counted as files, but its reservation is.
	if err := os.MkdirAll(filepath.Join(dir, ".incoming"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".incoming", "x.part"), make([]byte, 500), 0o600); err != nil {
		t.Fatal(err)
	}
	store.ups = []Upload{{ID: id.New(), Account: a, Size: 1000}}
	pb := identity.Principal{AccountID: b, Policy: identity.Policy{PrivateQuotaBytes: 1 << 30}}

	if room, err := s.Room(context.Background(), b, 1<<30); err != nil || room != 3000 {
		t.Fatalf("room %d, %v", room, err)
	}
	if _, err := s.Create(context.Background(), pb, "b.mkv", 3001); !errors.Is(err, ErrStorageFull) {
		t.Errorf("beyond the cap: %v", err)
	}
	if _, err := s.Create(context.Background(), pb, "b.mkv", 3000); err != nil {
		t.Errorf("within the cap: %v", err)
	}
	// An account's own quota still comes first.
	if room, err := s.Room(context.Background(), b, 100); err != nil || room > 100 {
		t.Errorf("room %d, %v", room, err)
	}
	s.o.MaxTotal = 0
	if left, err := s.totalLeft(context.Background()); err != nil || left < 1<<40 {
		t.Errorf("no cap: %d, %v", left, err)
	}
}

// Audit V1, 3.3: without a cap on all spaces, the free disk still holds for every account's uploads at
// once, not only the caller's; and a write stops once the disk falls to its reserve.
func TestFreeDiskCountsEveryAccountsUploads(t *testing.T) {
	dir := t.TempDir()
	store := &capStore{}
	free := int64(60 << 30)
	s := &Service{store: store, o: Options{Dir: dir, MinFree: 5 << 30, Now: time.Now,
		Free: func(string) (int64, bool) { return free, true }}, busy: map[id.ID]bool{}}
	a, b := id.New(), id.New()
	quota := identity.Policy{PrivateQuotaBytes: 1 << 40}
	if _, err := s.Create(context.Background(), identity.Principal{AccountID: a, Policy: quota}, "a.mkv", 50<<30); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(context.Background(), identity.Principal{AccountID: b, Policy: quota}, "b.mkv", 50<<30); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("a second account's upload past the free disk: %v", err)
	}

	var sink bytes.Buffer
	g := &guardedWriter{w: &sink, enough: func() bool { return free >= 5<<30 }}
	chunk := make([]byte, 1<<20)
	for range 80 { // 80 MiB, past one check
		if _, err := g.Write(chunk); err != nil {
			t.Fatalf("stopped with room left: %v", err)
		}
	}
	free = 1 << 30
	var err error
	for range 80 {
		if _, err = g.Write(chunk); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrStorageFull) {
		t.Fatalf("a write went on past the reserve: %v", err)
	}
}
