package sqlstore_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func (e *env) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Writer().ExecContext(e.ctx, query, args...); err != nil {
		e.t.Fatal(query, err)
	}
}

func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.Reader().QueryRowContext(e.ctx, query, args...).Scan(&n); err != nil {
		e.t.Fatal(query, err)
	}
	return n
}

func (e *env) rename(lib, from, to string) {
	e.t.Helper()
	if err := os.Rename(filepath.Join(e.dirs[lib], from), filepath.Join(e.dirs[lib], to)); err != nil {
		e.t.Fatal(err)
	}
}

// A file renamed because its name was not understood is read again; one already
// linked keeps its link.
func TestARenamedFileIsNamedAgain(t *testing.T) {
	e := newEnv(t)
	e.write("Séries", "Dark/Saison 1/pilote.mkv", "pilot")
	e.write("Films", "Heat (1995)/Heat-trailer.mkv", "heat")
	e.write("Films", "Dune (2021)/Dune (2021).mkv", "dune")
	e.sync("Séries")
	e.sync("Films")
	e.rename("Séries", "Dark/Saison 1/pilote.mkv", "Dark/Saison 1/Dark S01E01.mkv")
	e.rename("Films", "Heat (1995)/Heat-trailer.mkv", "Heat (1995)/Heat (1995).mkv")
	e.rename("Films", "Dune (2021)/Dune (2021).mkv", "Dune (2021)/Alien (1979).mkv")
	if c := e.sync("Séries"); c.Linked != 1 {
		t.Errorf("series: %+v", c)
	}
	if c := e.sync("Films"); c.Linked != 1 {
		t.Errorf("films: %+v", c)
	}
	got := titles(e.list(e.admin, catalog.Query{Sort: catalog.SortTitle}))
	if !slices.Equal(got, []string{"Dark", "Dune", "Heat"}) {
		t.Fatalf("titles = %v", got)
	}
}

// cutTMDB stops answering at the seasons.
type cutTMDB struct {
	*fakeTMDB
	cut bool
}

func (f *cutTMDB) Season(ctx context.Context, sid string, n int) (metadata.SeasonDetails, error) {
	if f.cut {
		f.calls["season"]++
		return metadata.SeasonDetails{}, metadata.ErrUnavailable
	}
	return f.fakeTMDB.Season(ctx, sid, n)
}

// A series whose seasons did not come is asked again, later, and only until they do.
func TestASeriesCutShortIsFinishedLater(t *testing.T) {
	e := newEnv(t)
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e1")
	e.sync("Séries")
	lib := e.srcs["Séries"].LibraryID
	f := &cutTMDB{&fakeTMDB{calls: map[string]int{}}, true}
	m := catalog.NewMatcher(e.store, nil)
	for i := range 4 { // the job's own attempts, then other scans
		if _, err := m.MatchLibrary(e.ctx, f, lib, nil); (i == 0) != errors.Is(err, metadata.ErrUnavailable) {
			t.Fatalf("pass %d: %v", i, err)
		}
	}
	if f.calls["season"] != 1 {
		t.Fatalf("asked %d times at once", f.calls["season"])
	}
	// It still fails when its time comes: the wait grows.
	e.exec(`UPDATE match_unfinished SET retry_at = 0`)
	_, _ = m.MatchLibrary(e.ctx, f, lib, nil)
	if n := e.count(`SELECT failures FROM match_unfinished WHERE retry_at > (SELECT provider_checked_at + 23 * 3600000 FROM media_items WHERE kind = 'series')`); n != 2 {
		t.Fatalf("failures = %d", n)
	}
	e.exec(`UPDATE match_unfinished SET retry_at = 0`)
	f.cut = false
	if c, err := m.MatchLibrary(e.ctx, f, lib, nil); err != nil || c.Matched != 1 {
		t.Fatalf("finished: %+v %v", c, err)
	}
	if e.count(`SELECT count(*) FROM media_items WHERE kind = 'episode' AND title = 'Dulcinée'`) != 1 {
		t.Fatal("the episode has no title")
	}
	if e.count(`SELECT count(*) FROM match_unfinished`) != 0 {
		t.Fatal("still to finish")
	}
	if c, err := m.MatchLibrary(e.ctx, f, lib, nil); err != nil || c.Matched != 0 {
		t.Fatalf("asked again: %+v %v", c, err)
	}
}

// The images of a folder that does not answer stay those of its works.
func TestImagesOfAnUnreadableFolderStay(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021)/Dune (2021).mkv", "dune")
	e.write("Films", "Dune (2021)/poster.jpg", "image")
	e.sync("Films")
	dune := e.byTitle()["Dune"]
	before := artworkKinds(t, e, dune)
	if before["poster"] == "" {
		t.Fatal("no poster")
	}
	if err := os.Rename(filepath.Join(e.dirs["Films"], "Dune (2021)"), filepath.Join(t.TempDir(), "away")); err != nil {
		t.Fatal(err)
	}
	src := e.srcs["Films"]
	if _, err := e.ident.IdentifySource(e.ctx, catalog.SourceInfo{ID: src.ID, LibraryID: src.LibraryID, LibraryKind: "movies", Root: src.Root}, nil); err != nil {
		t.Fatal(err)
	}
	if after := artworkKinds(t, e, dune); after["poster"] != before["poster"] {
		t.Fatalf("poster %q → %q", before["poster"], after["poster"])
	}
}

// What earlier versions left in a wrong state is tried again once; the rest of
// the library does not move.
func TestWrongStatesAreRepairedOnce(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021).mkv", "dune")
	e.write("Films", "Heat (1995).mkv", "heat")
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e1")
	e.write("Séries", "One Piece/One.Piece.S21E1015.mkv", "op")
	e.sync("Films")
	e.sync("Séries")
	lib := e.srcs["Séries"].LibraryID
	f := &cutTMDB{&fakeTMDB{calls: map[string]int{}}, true}
	m := catalog.NewMatcher(e.store, nil)
	_, _ = m.MatchLibrary(e.ctx, f, lib, nil)

	mig, err := sqlitedb.NewMigrator(e.path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mig.Close()
	if err := mig.DownTo(e.ctx, 76); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE media_analyses SET status = 'unreadable' WHERE file_id = (SELECT id FROM media_files WHERE rel_path LIKE 'Dune%')`)
	e.exec(`UPDATE media_files SET version_id = NULL, identify_state = 'unrecognized' WHERE rel_path LIKE 'One Piece%'`)
	if _, err := mig.Up(e.ctx); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM media_files WHERE analysis_version = 0`:                                                     1,
		`SELECT count(*) FROM media_files WHERE identify_state = 'pending'`:                                               1,
		`SELECT count(*) FROM media_files WHERE identify_state = 'linked'`:                                                3,
		`SELECT count(*) FROM match_unfinished WHERE item_id IN (SELECT id FROM media_items WHERE title = 'The Expanse')`: 1,
		`SELECT count(*) FROM match_unfinished`:                                                                           1,
	} {
		if n := e.count(query); n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}
	f.cut = false
	if c := e.sync("Séries"); c.Linked != 1 {
		t.Errorf("One Piece: %+v", c)
	}
	if _, err := m.MatchLibrary(e.ctx, f, lib, nil); err != nil {
		t.Fatal(err)
	}
	if e.count(`SELECT count(*) FROM media_items WHERE title = 'Dulcinée'`) != 1 {
		t.Error("The Expanse is not finished")
	}
	if r, err := e.an.AnalyseSource(e.ctx, e.srcs["Films"].ID, e.srcs["Films"].Root, nil); err != nil || r.Analysed != 1 {
		t.Errorf("Dune: %+v %v", r, err)
	}
}
