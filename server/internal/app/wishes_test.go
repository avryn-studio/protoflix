package app

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/arrivalwatch"
	"protoflix/server/internal/catalog"
	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	idsqlstore "protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libsqlstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/notify"
	notifysqlstore "protoflix/server/internal/notify/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// A wished film arrives: its account is told once, in what it reads and by an
// event; not a child whose limit hides it, nor an account that wished nothing.
func TestAWishedFilmIsTold(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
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
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Writer().ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	account := func(role identity.Role, age string) id.ID {
		a := id.New()
		exec(`INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
VALUES (?, ?, ?, 'x', ?, '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, a.Bytes(), a.String()+"@x.test", a.String()+"@x.test", string(role))
		exec(`INSERT INTO account_policies (account_id, all_libraries, age_limit, updated_at) VALUES (?, 1, ?, 0)`, a.Bytes(), age)
		return a
	}
	wisher, child, other := account(identity.RoleAdult, "none"), account(identity.RoleChild, "10"), account(identity.RoleAdult, "none")
	for _, a := range []id.ID{wisher, child} {
		exec(`INSERT INTO account_wishes (account_id, provider, external_id, title, added_at) VALUES (?, 'tmdb', '42', 'Le Film voulu', 1)`, a.Bytes())
	}

	bus := events.NewBus(64)
	libs := library.NewService(libsqlstore.New(db), library.Options{DataDir: t.TempDir(), Bus: bus})
	cat := catalog.NewService(catsqlstore.New(db), libs.VisibleIDs)
	store := notifysqlstore.New(db)
	notes := notify.New(notify.Options{Store: store, Bus: bus})
	w := arrivalwatch.New(bus)
	w.Add(lookForWishes(db, cat, notes, slog.New(slog.DiscardHandler)))
	go w.Run(ctx)
	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()

	lib, item := id.New(), id.New()
	exec(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Films', 'movies', 0, 0)`, lib.Bytes())
	exec(`INSERT INTO media_items (id, library_id, kind, root_id, title, sort_title, match_key, match_state, added_at, created_at, updated_at)
VALUES (?, ?, 'movie', ?, 't', 't', 'k', 'auto', 1, 1, 1)`, item.Bytes(), lib.Bytes(), item.Bytes())
	src, ed, ver := id.New(), id.New(), id.New()
	exec(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, '/films', 'online', 0, 0)`, src.Bytes(), lib.Bytes())
	exec(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', 0)`, ed.Bytes(), item.Bytes())
	exec(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, 0)`, ver.Bytes(), ed.Bytes())
	exec(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id)
VALUES (?, ?, 'f.mkv', 1, 0, 'settling', 0, 0, 0, 0, 0, ?)`, id.New().Bytes(), src.Bytes(), ver.Bytes())
	exec(`INSERT INTO external_ids (item_id, library_id, provider, external_id) VALUES (?, ?, 'tmdb', '42')`, item.Bytes(), lib.Bytes())
	// Still being downloaded: shown in the lists, but nobody is told (audit 2026-12).
	if err := lookAtWishes(ctx, fedAccounts{idsqlstore.New(db)}, cat, notes); err != nil {
		t.Fatal(err)
	}
	if early, err := store.List(ctx, wisher, false, id.Nil, 10); err != nil || len(early) != 0 {
		t.Fatalf("told before the film is there: %+v %v", early, err)
	}
	exec(`UPDATE media_files SET presence = 'present'`)
	deadline := time.After(20 * time.Second)
	libs.CatalogChanged(lib)
	for told := false; !told; {
		select {
		case ev := <-sub.C():
			if ev.Topic == "notifications" {
				if ev.Audience.Account == nil || *ev.Audience.Account != wisher {
					t.Fatalf("told to %+v", ev.Audience)
				}
				told = true
			}
		case <-deadline:
			t.Fatal("nobody told")
		}
	}
	list := func(a id.ID) []notify.Notification {
		l, err := store.List(ctx, a, false, id.Nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	got := list(wisher)
	if len(got) != 1 || got[0].Kind != notify.WishArrived || got[0].Params["name"] != "Le Film voulu" || got[0].Params["item"] != id.Encode(id.Item, item) {
		t.Fatalf("wisher: %+v", got)
	}
	if err := lookAtWishes(ctx, fedAccounts{idsqlstore.New(db)}, cat, notes); err != nil {
		t.Fatal(err)
	}
	if len(list(wisher)) != 1 || len(list(child)) != 0 || len(list(other)) != 0 {
		t.Fatalf("again: %d, child %d, other %d", len(list(wisher)), len(list(child)), len(list(other)))
	}
}
