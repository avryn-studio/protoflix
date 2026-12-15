package sqlstore_test

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// twoNames finds the same series under the two names its files carry.
type twoNames struct{ *fakeTMDB }

func (f twoNames) Search(ctx context.Context, k metadata.Kind, title string, year int) ([]metadata.Candidate, error) {
	if k == metadata.Series && title == "The Expanse Les Etendues" {
		return []metadata.Candidate{{ID: "63639", Title: title, Year: 2015}}, nil
	}
	if k == metadata.Movie && title == "Dune Premiere Partie" {
		return []metadata.Candidate{{ID: "438631", Title: title, Year: 2021}}, nil
	}
	return f.fakeTMDB.Search(ctx, k, title, year)
}

func TestASeasonUnderAnotherNameJoinsItsSeries(t *testing.T) {
	e := newEnv(t)
	f := twoNames{&fakeTMDB{calls: map[string]int{}}}
	m := catalog.NewMatcher(e.store, nil)
	match := func() {
		t.Helper()
		e.sync("Séries")
		if _, err := m.MatchLibrary(e.ctx, f, e.srcs["Séries"].LibraryID, nil); err != nil {
			t.Fatal(err)
		}
	}
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e1")
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E02.mkv", "e2")
	match()
	expanse := decode(t, id.Item, e.list(e.admin, catalog.Query{Kind: catalog.Series})[0].ID)

	// Season 2 whole, and episode 2 of season 1 again, under the other name.
	e.write("Séries", "The Expanse Les Etendues/Saison 2/The Expanse Les Etendues - S02E01.mkv", "e3")
	e.write("Séries", "The Expanse Les Etendues/Saison 1/The Expanse Les Etendues - S01E02.mkv", "other copy")
	e.sync("Séries")
	if n := len(e.list(e.admin, catalog.Query{Kind: catalog.Series})); n != 2 {
		t.Fatalf("%d series before matching, want 2", n)
	}
	s1e2 := e.episodes(expanse)[1]
	var other id.ID
	for _, s := range e.list(e.admin, catalog.Query{Kind: catalog.Series}) {
		if sid := decode(t, id.Item, s.ID); sid != expanse {
			other = sid
		}
	}
	theirs := e.episodes(other) // S01E02, S02E01
	// Positions on both copies: the latest wins. History and the list follow.
	viewer := e.account(identity.AgeNone)
	e.progress(viewer, s1e2, 1000, false, 10)
	e.progress(viewer, theirs[0], 5000, false, 20)
	e.watched(viewer, theirs[1], 30)
	e.sql(`INSERT INTO account_lists (account_id, item_id, added_at) VALUES (?, ?, 1)`, viewer.AccountID.Bytes(), other.Bytes())
	match()

	got := e.list(e.admin, catalog.Query{Kind: catalog.Series})
	if len(got) != 1 || decode(t, id.Item, got[0].ID) != expanse {
		t.Fatalf("series after matching: %+v", got)
	}
	if eps := e.episodes(expanse); len(eps) != 3 || eps[1] != s1e2 || eps[2] != theirs[1] {
		t.Fatalf("episodes: %v", eps)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM media_files f JOIN media_versions v ON v.id = f.version_id JOIN editions e ON e.id = v.edition_id JOIN media_items i ON i.id = e.item_id`: 4,
		`SELECT count(*) FROM media_items WHERE parent_id IS NOT NULL AND root_id NOT IN (SELECT id FROM media_items WHERE parent_id IS NULL)`:                          0,
		`SELECT count(*) FROM search_keys`:                                                                    1,
		`SELECT position_ms FROM playback_progress WHERE completed = 0`:                                       5000,
		`SELECT count(*) FROM playback_progress WHERE position_ms = 1000`:                                     0,
		`SELECT count(*) FROM watch_history`:                                                                  1,
		`SELECT count(*) FROM account_lists l JOIN media_items i ON i.id = l.item_id AND i.parent_id IS NULL`: 1,
	} {
		if n := e.count(q); n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}

	// The next episode under that name joins too.
	e.write("Séries", "The Expanse Les Etendues/Saison 2/The Expanse Les Etendues - S02E02.mkv", "e4")
	match()
	if n := len(e.list(e.admin, catalog.Query{Kind: catalog.Series})); n != 1 || len(e.episodes(expanse)) != 4 {
		t.Fatalf("%d series, %d episodes", n, len(e.episodes(expanse)))
	}
}

func TestSeriesLeftApartBeforeAreAskedAgainOnce(t *testing.T) {
	e := newEnv(t)
	f := twoNames{&fakeTMDB{calls: map[string]int{}}}
	m := catalog.NewMatcher(e.store, nil)
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e1")
	e.write("Séries", "The Expanse Les Etendues/Saison 2/The Expanse Les Etendues - S02E01.mkv", "e3")
	e.sync("Séries")
	// As the versions before left it: recognised, checked, without an id.
	e.sql(`INSERT INTO external_ids (item_id, library_id, provider, external_id) SELECT id, library_id, 'tmdb', '63639' FROM media_items WHERE kind = 'series' AND match_key LIKE '%expanse|'`)
	e.sql(`UPDATE media_items SET match_state = 'auto', provider_checked_at = 1 WHERE kind = 'series'`)
	if n, err := e.store.AskAgainSplit(e.ctx, time.Now()); n != 1 || err != nil {
		t.Fatalf("asked again: %d, %v", n, err)
	}
	if _, err := m.MatchLibrary(e.ctx, f, e.srcs["Séries"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.list(e.admin, catalog.Query{Kind: catalog.Series}); len(got) != 1 {
		t.Fatalf("series: %+v", got)
	}
	if n, err := e.store.AskAgainSplit(e.ctx, time.Now()); n != 0 || err != nil {
		t.Fatalf("the second time: %d, %v", n, err)
	}
}

func TestASeriesCorrectedByHandStaysApart(t *testing.T) {
	e := newEnv(t)
	f := twoNames{&fakeTMDB{calls: map[string]int{}}}
	m := catalog.NewMatcher(e.store, nil)
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e1")
	e.write("Séries", "The Expanse Les Etendues/Saison 2/The Expanse Les Etendues - S02E01.mkv", "e3")
	e.sync("Séries")
	e.sql(`INSERT INTO metadata_values (item_id, field, source, value, is_locked, collected_at)
SELECT id, 'synopsis', 'manual', '"À moi"', 1, 1 FROM media_items WHERE kind = 'series'`)
	if _, err := m.MatchLibrary(e.ctx, f, e.srcs["Séries"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.list(e.admin, catalog.Query{Kind: catalog.Series}); len(got) != 2 {
		t.Fatalf("series: %+v", got)
	}
}

func TestAFilmUnderAnotherNameBecomesAVersion(t *testing.T) {
	for _, c := range []struct {
		name   string
		length int // of the second file, in minutes; the first lasts 155
		want   int
	}{{"same film", 155, 1}, {"longer cut", 180, 1}, {"another film", 90, 2}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			m := catalog.NewMatcher(e.store, nil)
			e.write("Films", "Dune.2021.1080p.mkv", "dune")
			e.write("Films", "Dune Premiere Partie (2021).mkv", "dune in French")
			e.sync("Films")
			e.sql(`INSERT OR REPLACE INTO media_analyses (file_id, status, error, container, duration_ms, bit_rate, parser_version, engine, analyzed_at)
SELECT id, 'ok', '', 'matroska', CASE WHEN rel_path LIKE '%Premiere%' THEN ? ELSE 155 END * 60000, 0, 1, 'test', 1 FROM media_files`, c.length)
			if _, err := m.MatchLibrary(e.ctx, twoNames{&fakeTMDB{calls: map[string]int{}}}, e.srcs["Films"].LibraryID, nil); err != nil {
				t.Fatal(err)
			}
			got := e.list(e.admin, catalog.Query{Kind: catalog.Movie})
			if len(got) != c.want {
				t.Fatalf("films: %+v", got)
			}
			if n := e.count(`SELECT count(*) FROM media_files f JOIN media_versions v ON v.id = f.version_id JOIN editions e ON e.id = v.edition_id JOIN media_items i ON i.id = e.item_id`); n != 2 {
				t.Fatalf("%d files linked, want 2", n)
			}
		})
	}
}
