package sqlstore_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/downloads/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// A follow keeps its songs asked for until it is unfollowed, and they count
// toward the account's day; an account deleted takes its follows with it.
func TestFollows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "d.db")
	mg, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mg.Up(ctx); err != nil {
		t.Fatal(err)
	}
	mg.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	acc := id.New()
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, 'a@x.test', 'a@x.test', 'x', 'admin', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, acc.Bytes()); err != nil {
		t.Fatal(err)
	}
	s := sqlstore.New(db)
	now := time.Now().UTC().Truncate(time.Millisecond)
	r := downloads.FollowRow{Account: acc, Follow: downloads.Follow{PageID: "VLPLx", Title: "Liste", Since: now}}
	if err := s.PutFollow(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.SyncedAt, r.Added, r.Waiting, r.Error = &now, 2, 3, "oups"
	if err := s.PutFollow(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, err := s.Follows(ctx, &acc)
	if err != nil || len(got) != 1 || got[0].Added != 2 || got[0].Waiting != 3 || got[0].SyncedAt == nil || !got[0].SyncedAt.Equal(now) || got[0].Error != "oups" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, v := range []string{"aaaaaaaaaaa", "bbbbbbbbbbb", "aaaaaaaaaaa"} {
		if err := s.MarkSeen(ctx, acc, "VLPLx", v, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MarkSeen(ctx, acc, "VLPLx", "ccccccccccc", now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	seen, _ := s.SeenVideos(ctx, acc, "VLPLx")
	n, _ := s.AskedSince(ctx, acc, now.Add(-24*time.Hour))
	if len(seen) != 3 || n != 2 {
		t.Fatalf("seen %v, asked today %d", seen, n)
	}
	if err := s.DeleteFollow(ctx, acc, "VLPLx"); err != nil {
		t.Fatal(err)
	}
	if seen, _ := s.SeenVideos(ctx, acc, "VLPLx"); len(seen) != 0 {
		t.Fatalf("unfollowed, its songs stay: %v", seen)
	}
	if err := s.PutFollow(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Writer().ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, acc.Bytes()); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.Follows(ctx, nil); len(all) != 0 {
		t.Fatalf("an account gone, its follows stay: %+v", all)
	}
}
