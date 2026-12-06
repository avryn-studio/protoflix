package sqlstore_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/livetv"
	"protoflix/server/internal/livetv/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

const secret = "s3cr3t-pass"

func xtream(path string) string { return "http://iptv.example:8080/" + path + "/alice/" + secret }

// An Xtream subscription's name and password never reach the database file in clear: the
// playlist, guide and channel addresses are sealed, and read back whole (audit V1, 7.1).
// What was saved in clear before is sealed at the next start.
func TestIPTVAddressesAreSealed(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tv.db")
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
	key := bytes.Repeat([]byte{7}, 32)
	box, err := secretbox.New(key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	src := livetv.Source{ID: id.New(), Kind: livetv.KindM3U, Name: "Abonnement", URL: xtream("get.php"),
		XMLTVURL: xtream("xmltv.php"), State: livetv.StateActive, Scope: "all", MaxStreams: 1, CreatedAt: now, UpdatedAt: now}
	ch := livetv.Channel{ID: id.New(), SourceID: src.ID, Number: 1, Name: "Une", UpdatedAt: now,
		Variants: []livetv.Variant{{Quality: "HD", URL: xtream("live") + "/1.ts"}}}

	// Saved in clear, as before 00061.
	clear := sqlstore.New(db)
	if err := clear.SaveSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	if err := clear.ReplaceChannels(ctx, src.ID, []livetv.Channel{ch}); err != nil {
		t.Fatal(err)
	}

	s := sqlstore.New(db).Sealed(box)
	n, c, err := s.SealExisting(ctx)
	if err != nil || n != 1 || c != 1 {
		t.Fatalf("sealed %d sources, %d channels: %v", n, c, err)
	}
	if n, c, _ := s.SealExisting(ctx); n+c != 0 {
		t.Fatalf("sealed again: %d, %d", n, c)
	}

	got, ok, err := s.Source(ctx, src.ID)
	if err != nil || !ok || got.URL != src.URL || got.XMLTVURL != src.XMLTVURL {
		t.Fatalf("source read back: %+v %v", got, err)
	}
	all, err := s.Sources(ctx)
	if err != nil || len(all) != 1 || all[0].URL != src.URL {
		t.Fatalf("sources read back: %+v %v", all, err)
	}
	gc, ok, err := s.Channel(ctx, ch.ID)
	if err != nil || !ok || len(gc.Variants) != 1 || gc.Variants[0].URL != ch.Variants[0].URL {
		t.Fatalf("channel read back: %+v %v", gc, err)
	}

	// The same through a new import and save.
	if err := s.ReplaceChannels(ctx, src.ID, []livetv.Channel{ch}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSource(ctx, src); err != nil {
		t.Fatal(err)
	}

	// Nothing of the password in the file, its log or a copy of it.
	if _, err := db.Writer().ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Log(err)
	}
	for _, f := range []string{path, path + "-wal"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if bytes.Contains(b, []byte(secret)) {
			t.Fatalf("%s holds the password in clear", filepath.Base(f))
		}
	}

	// Another key reads nothing, and says nothing either: the address is to be entered again.
	other, _ := secretbox.New(bytes.Repeat([]byte{9}, 32))
	lost := sqlstore.New(db).Sealed(other)
	if got, _, _ := lost.Source(ctx, src.ID); got.URL != "" {
		t.Fatalf("read with another key: %q", got.URL)
	}
	if gc, _, err := lost.Channel(ctx, ch.ID); err != nil || len(gc.Variants) != 0 {
		t.Fatalf("channel with another key: %+v %v", gc, err)
	}
}
