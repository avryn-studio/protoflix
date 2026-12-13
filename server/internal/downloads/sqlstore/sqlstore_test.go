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

// Every state the service writes must pass the table's CHECK: an in-memory store
// does not see it (extracting was refused on a real server, 2026-11-08).
func TestEveryStateIsStored(t *testing.T) {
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
	owner, lib := id.New(), id.New()
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, 'a@x.test', 'a@x.test', 'x', 'admin', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, owner.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Films', 'movies', 0, 0)`, lib.Bytes()); err != nil {
		t.Fatal(err)
	}
	s := sqlstore.New(db)
	now := time.Now().UTC().Truncate(time.Millisecond)
	d := downloads.Download{ID: id.New(), Owner: owner, Library: lib, Name: "a.zip", SourceKind: "url", Route: "direct",
		State: downloads.Queued, CreatedAt: now, UpdatedAt: now, RouteChosen: true}
	if err := s.Insert(ctx, d, []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	for _, st := range []downloads.State{downloads.Caching, downloads.Downloading, downloads.Paused, downloads.Extracting,
		downloads.Importing, downloads.Completed, downloads.Failed} {
		d.State, d.ImportDone, d.TMDB, d.DestinationAuto = st, 3, 10378, true
		if err := s.Update(ctx, d); err != nil {
			t.Fatalf("%s: %v", st, err)
		}
		got, _, err := s.Get(ctx, d.ID)
		if err != nil || got.State != st || got.ImportDone != 3 || got.TMDB != 10378 || !got.DestinationAuto || !got.RouteChosen {
			t.Fatalf("%s: %+v, %v", st, got, err)
		}
	}
	// The guess is written apart: the job's saves, from an older copy, leave it.
	g := downloads.Guess{From: "a.zip", Kind: "movie", Title: "Big Buck Bunny", Year: 2008, Poster: "tmdb:/x.jpg", HintAlbum: "Lova"}
	if err := s.SetGuess(ctx, d.ID, g); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, d); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.Get(ctx, d.ID); err != nil || got.Guess != g {
		t.Fatalf("%+v, %v", got.Guess, err)
	}
	if list, err := s.List(ctx, &owner); err != nil || len(list) != 1 || list[0].Guess != g {
		t.Fatalf("%+v, %v", list, err)
	}
	// The host and the wait survive a save; what was seen of a host adds up
	// by day, and goes with the account.
	at := now.Add(time.Hour)
	d.Hoster, d.RetryAt = "turbobit.net", &at
	if err := s.Update(ctx, d); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.Get(ctx, d.ID); err != nil || got.Hoster != "turbobit.net" || got.RetryAt == nil || !got.RetryAt.Equal(at) {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, day := range []string{"2026-12-11", "2026-12-12", "2026-12-12"} {
		if err := s.HosterServed(ctx, "megadebrid", "turbobit.net", day, 10, time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.HosterRefused(ctx, "megadebrid", "turbobit.net", now); err != nil {
		t.Fatal(err)
	}
	f, err := s.HosterFacts(ctx, "megadebrid", "2026-12-12")
	if err != nil || len(f) != 1 || f[0].UsedToday != 20 || f[0].ServedAt == nil || f[0].RefusedAt == nil || !f[0].RefusedAt.Equal(now) {
		t.Fatalf("%+v, %v", f, err)
	}
	if err := s.DeleteAccount(ctx, "megadebrid"); err != nil {
		t.Fatal(err)
	}
	if f, err := s.HosterFacts(ctx, "megadebrid", "2026-12-12"); err != nil || len(f) != 0 {
		t.Fatalf("%+v, %v", f, err)
	}
}
