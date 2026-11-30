package sqlstore_test

import (
	"context"
	"strings"
	"testing"

	"protoflix/server/internal/federation/sqlstore"
	"protoflix/server/internal/platform/id"
)

// A series is copied whole, by season, or by episode: always under the
// series' name, each episode in its season's folder.
func TestCopyFilesOfAPart(t *testing.T) {
	db := openDB(t, "copy")
	fillLibrary(t, db, 0, 1, 2, 3)
	ctx := context.Background()
	var series, season, episode []byte
	q := db.Reader()
	if err := q.QueryRowContext(ctx, `SELECT id FROM media_items WHERE kind = 'series'`).Scan(&series); err != nil {
		t.Fatal(err)
	}
	if err := q.QueryRowContext(ctx, `SELECT id FROM media_items WHERE kind = 'season' AND index_number = 2`).Scan(&season); err != nil {
		t.Fatal(err)
	}
	if err := q.QueryRowContext(ctx, `SELECT e.id FROM media_items e JOIN media_items s ON s.id = e.parent_id WHERE s.index_number = 2 AND e.index_number = 3`).Scan(&episode); err != nil {
		t.Fatal(err)
	}
	st := sqlstore.New(db)
	for _, c := range []struct {
		item  []byte
		want  int
		label string // after the title, in the list of copies
	}{{series, 6, ""}, {season, 3, " · S02"}, {episode, 1, " · S02E03"}} {
		it, _ := id.FromBytes(c.item)
		files, man, err := st.CopyFiles(ctx, it)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != c.want || man.Kind != "series" || !strings.HasPrefix(man.Title, "Titre series") {
			t.Fatalf("%d files, manifest %+v; want %d", len(files), man, c.want)
		}
		if (c.label == "") != (man.Label == "") || !strings.HasSuffix(man.Label, c.label) || (man.Label != "" && !strings.HasPrefix(man.Label, man.Title)) {
			t.Fatalf("label %q, want title + %q", man.Label, c.label)
		}
		for _, f := range man.Files {
			if !strings.HasPrefix(f.Path, "Saison 0") {
				t.Fatalf("path %s", f.Path)
			}
		}
	}
}
