package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/workerapi"
	"protoflix/server/migrations"
)

// Enrolled, found by its token's hash only, seen, listed, revoked.
func TestWorkersKept(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "protoflix.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	now := time.Now()
	w, token, err := workerapi.Enroll(ctx, s, "gpu", make([]byte, 32), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := workerapi.Enroll(ctx, s, "gpu", make([]byte, 32), now); !errors.Is(err, workerapi.ErrNameTaken) {
		t.Fatalf("taken: %v", err)
	}
	got, err := s.ByTokenHash(ctx, workerapi.HashToken(token))
	if err != nil || got.ID != w.ID || got.Name != "gpu" {
		t.Fatalf("%+v %v", got, err)
	}
	var stored []byte
	_ = db.Reader().QueryRowContext(ctx, `SELECT token_hash FROM workers`).Scan(&stored)
	if string(stored) == token || len(stored) != 32 {
		t.Fatal("the token itself is kept")
	}
	if err := s.Seen(ctx, w.ID, "1.2.0", []string{"offline_convert"}, now); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || list[0].Version != "1.2.0" || list[0].LastSeenAt == nil || len(list[0].Types) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if err := s.Revoke(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ByTokenHash(ctx, workerapi.HashToken(token)); !errors.Is(err, workerapi.ErrNotFound) {
		t.Fatalf("revoked: %v", err)
	}
	if err := s.Revoke(ctx, w.ID); !errors.Is(err, workerapi.ErrNotFound) {
		t.Fatalf("twice: %v", err)
	}
}
