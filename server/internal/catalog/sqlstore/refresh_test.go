package sqlstore_test

import (
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// What TMDB said of a work is asked again before six months; what it said of
// a person or a saga nobody opened since is forgotten.
func TestWhatTheProviderSaidIsNotKeptForever(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune.2021.mkv", "dune")
	e.sync("Films")
	f := &fakeTMDB{calls: map[string]int{}}
	m, films := catalog.NewMatcher(e.store, nil), e.srcs["Films"].LibraryID
	match := func(want int) {
		t.Helper()
		if _, err := m.MatchLibrary(e.ctx, f, films, nil); err != nil {
			t.Fatal(err)
		}
		if got := f.calls["details:438631"]; got != want {
			t.Fatalf("asked %d times, want %d", got, want)
		}
	}
	checked := func(age time.Duration) {
		t.Helper()
		if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET provider_checked_at = ?`, time.Now().Add(-age).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	match(1)
	checked(catalog.RefreshAfter - time.Hour)
	match(1)
	checked(catalog.RefreshAfter + time.Hour)
	match(2)
	match(2)

	for _, q := range []string{
		`INSERT INTO people (id, source, external_id, name) VALUES (randomblob(16), 'provider:tmdb', '1', 'Old'), (randomblob(16), 'provider:tmdb', '2', 'New')`,
		`INSERT INTO item_credits (item_id, person_id, role, position) SELECT i.id, p.id, 'actor', 0 FROM media_items i, people p`,
	} {
		if _, err := e.db.Writer().ExecContext(e.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	people, err := e.store.SearchPeople(e.ctx, catalog.Query{Libraries: []id.ID{films}, AgeLimit: 18}, "Old", 1)
	if err != nil || len(people) != 1 {
		t.Fatalf("people: %+v, %v", people, err)
	}
	recent, _ := e.store.SearchPeople(e.ctx, catalog.Query{Libraries: []id.ID{films}, AgeLimit: 18}, "New", 1)
	d := &metadata.PersonDetails{Biography: "A life."}
	if err := e.store.SetPersonDetails(e.ctx, people[0].ID, d, time.Now().Add(-catalog.KeptAtMost-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := e.store.SetPersonDetails(e.ctx, recent[0].ID, d, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := m.PurgeUnused(e.ctx); err != nil {
		t.Fatal(err)
	}
	var old, kept string
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT (SELECT biography FROM people WHERE name = 'Old'), (SELECT biography FROM people WHERE name = 'New')`).Scan(&old, &kept); err != nil {
		t.Fatal(err)
	}
	if old != "" || kept != "A life." {
		t.Fatalf("old %q, recent %q", old, kept)
	}
}
