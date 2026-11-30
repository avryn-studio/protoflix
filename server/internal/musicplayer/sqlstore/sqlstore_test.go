package sqlstore_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/musicplayer"
	"protoflix/server/internal/musicplayer/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func openDB(t *testing.T) *sqlitedb.DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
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
	t.Cleanup(func() { db.Close() })
	return db
}

func account(t *testing.T, db *sqlitedb.DB) id.ID {
	t.Helper()
	a := id.New()
	if _, err := db.Writer().Exec(`INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, ?, ?, 'x', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, a.Bytes(), a.String()+"@x.test", a.String()+"@x.test"); err != nil {
		t.Fatal(err)
	}
	return a
}

func device(t *testing.T, db *sqlitedb.DB, name string, acc *id.ID) id.ID {
	t.Helper()
	d := id.New()
	secret := append(d.Bytes(), d.Bytes()...) // 32 bytes
	if _, err := db.Writer().Exec(`INSERT INTO devices (id, secret_hash, name, client, created_at, last_seen_at, last_network) VALUES (?, ?, ?, 'web', 0, 0, 'local')`,
		d.Bytes(), secret, name); err != nil {
		t.Fatal(err)
	}
	if acc != nil {
		tok := append(id.New().Bytes(), id.New().Bytes()...)
		if _, err := db.Writer().Exec(`INSERT INTO account_sessions (id, token_hash, account_id, device_id, state, created_at, last_used_at, idle_expires_at, absolute_expires_at)
			VALUES (?, ?, ?, ?, 'active', 0, 0, 0, 0)`, id.New().Bytes(), tok, acc.Bytes(), d.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	s := sqlstore.New(db)
	acc, other := account(t, db), account(t, db)
	phone := device(t, db, "Pixel", &acc)
	tv := device(t, db, "Salon", &acc)
	foreign := device(t, db, "Ailleurs", &other)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

	if _, ok, err := s.Queue(ctx, acc, phone); ok || err != nil {
		t.Fatalf("no queue yet: %v %v", ok, err)
	}
	q := musicplayer.Queue{Context: musicplayer.Context{Kind: "album", ID: "itm_X", Radio: true}, Current: 0, Next: 1,
		Items: []musicplayer.Item{{ID: "1", Part: musicplayer.PartContext, Song: musicplayer.Song{Source: musicplayer.SourceYouTube, VideoID: "abcdefghijk", Title: "Un", Artist: "A"}}}}
	if err := s.SaveQueue(ctx, musicplayer.Stored{Account: acc, Device: phone, Version: 1, Queue: q, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePosition(ctx, acc, phone, "1", 42000, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePosition(ctx, acc, tv, "1", 1, now); err != musicplayer.ErrNoQueue {
		t.Fatalf("position without a queue: %v", err)
	}
	if err := s.SaveQueue(ctx, musicplayer.Stored{Account: acc, Device: tv, Version: 3, Queue: q, UpdatedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	st, ok, err := s.Queue(ctx, acc, phone)
	if err != nil || !ok || st.Version != 1 || st.PositionMs != 42000 || st.Queue.Items[0].Title != "Un" || st.DeviceName != "Pixel" {
		t.Fatalf("queue: %+v %v", st, err)
	}
	all, err := s.Queues(ctx, acc)
	if err != nil || len(all) != 2 || all[0].Device != phone {
		t.Fatalf("queues, latest first: %+v %v", all, err)
	}
	if _, ok, _ := s.AccountDevice(ctx, acc, tv); !ok {
		t.Error("the TV is a device of the account")
	}
	if _, ok, _ := s.AccountDevice(ctx, acc, foreign); ok {
		t.Error("another account's device")
	}

	if _, ok, _ := s.Settings(ctx, acc); ok {
		t.Error("no settings yet")
	}
	set := musicplayer.DefaultSettings()
	set.CrossfadeS = 6
	if err := s.SaveSettings(ctx, acc, set, now); err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := s.Settings(ctx, acc); !ok || got.CrossfadeS != 6 || !got.Autoplay {
		t.Errorf("settings: %+v", got)
	}

	song := musicplayer.Song{Source: musicplayer.SourceYouTube, VideoID: "abcdefghijk", Title: "Un", Artist: "A"}
	if err := s.SetFeedback(ctx, acc, musicplayer.Feedback{Song: song, Kind: musicplayer.FeedbackLike, At: now}); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.FeedbackOf(ctx, acc, []string{song.Key(), "v:zzz"}); f[song.Key()] != "like" || len(f) != 1 {
		t.Errorf("feedback of: %v", f)
	}
	// A refusal replaces the like.
	if err := s.SetFeedback(ctx, acc, musicplayer.Feedback{Song: song, Kind: musicplayer.FeedbackNotThis, At: now}); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Feedback(ctx, acc, musicplayer.FeedbackLike, 10); len(l) != 0 {
		t.Errorf("likes: %+v", l)
	}
	if l, _ := s.Feedback(ctx, acc, musicplayer.FeedbackNotThis, 10); len(l) != 1 || l[0].Song.Title != "Un" {
		t.Errorf("refusals: %+v", l)
	}
	if err := s.DeleteFeedback(ctx, acc, song.Key(), musicplayer.FeedbackNotThis); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Feedback(ctx, acc, musicplayer.FeedbackNotThis, 10); len(l) != 0 {
		t.Errorf("undone: %+v", l)
	}

	if _, ok, _ := s.FirstPlay(ctx, acc); ok {
		t.Error("no play yet")
	}
	plays := []musicplayer.Play{{Song: "v:a", Artist: "A", PlayedMs: 1000, Skipped: true, At: now.Add(-2 * time.Minute)},
		{Song: "v:b", Artist: "B", PlayedMs: 200000, At: now}}
	if err := s.AddPlays(ctx, acc, plays); err != nil {
		t.Fatal(err)
	}
	got, err := s.Plays(ctx, acc, 10)
	if err != nil || len(got) != 2 || got[0].Song != "v:b" || !got[1].Skipped {
		t.Fatalf("plays: %+v %v", got, err)
	}
	if first, ok, _ := s.FirstPlay(ctx, acc); !ok || !first.Equal(now.Add(-2*time.Minute)) {
		t.Errorf("first play: %v", first)
	}
}
