package sqlstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// peopleBase migrates a base, then goes back to version (0: stays at the last).
func peopleBase(t *testing.T, version int64) (*sqlitedb.DB, string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "people.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if version > 0 {
		if err := m.DownTo(ctx, version); err != nil {
			t.Fatal(err)
		}
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return db, path
}

func addPeople(t *testing.T, db *sqlitedb.DB, n int) [][]byte {
	t.Helper()
	ctx := context.Background()
	ids := make([][]byte, n)
	err := db.WithTx(ctx, func(tx *sql.Tx) error {
		for i := range n {
			ids[i] = id.New().Bytes()
			if _, err := tx.ExecContext(ctx, `INSERT INTO people (id, source, external_id, name) VALUES (?, 'tmdb', ?, ?)`,
				ids[i], fmt.Sprintf("%x", ids[i]), fmt.Sprintf("Personne Numéro%d", i)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func peopleFound(t *testing.T, db *sqlitedb.DB, table, match string) int {
	t.Helper()
	var n int
	if err := db.Reader().QueryRowContext(context.Background(), `SELECT count(*) FROM `+table+` WHERE `+table+` MATCH ?`, match).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// People are reached in their indexes by a stable number (migration 00071, audit V1
// 13.1), as works are: the entries written before keep being found, and a rename or a
// removal changes exactly that person's entries.
func TestPeopleIndexByNumber(t *testing.T) {
	ctx := context.Background()
	db, path := peopleBase(t, 70)
	ids := addPeople(t, db, 3) // written by the old triggers
	db.Close()
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err = sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ids = append(ids, addPeople(t, db, 1)...) // a fourth, by the new triggers (same names: Numéro0)

	var keyed, wrong int
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE w.rowid <> k.rid OR t.rowid <> k.rid)
FROM people_keys k JOIN people_words w ON w.person_id = k.person_id JOIN people_trigrams t ON t.person_id = k.person_id`).Scan(&keyed, &wrong); err != nil {
		t.Fatal(err)
	}
	if keyed != 4 || wrong != 0 {
		t.Fatalf("%d people keyed, %d entries off their number", keyed, wrong)
	}
	if n := peopleFound(t, db, "people_words", "numéro1"); n != 1 {
		t.Fatalf("Numéro1 found %d times by words", n)
	}

	// A rename: the old name gone from both indexes, the new one there.
	if _, err := db.Writer().ExecContext(ctx, `UPDATE people SET name = 'Scarlett Johansson' WHERE id = ?`, ids[1]); err != nil {
		t.Fatal(err)
	}
	if peopleFound(t, db, "people_words", "numéro1") != 0 || peopleFound(t, db, "people_trigrams", "méro1") != 0 {
		t.Fatal("the old name is still found")
	}
	if peopleFound(t, db, "people_words", "johansson") != 1 || peopleFound(t, db, "people_trigrams", "ohans") != 1 {
		t.Fatal("the new name is not found")
	}

	// A removal: that person alone leaves, with their number.
	if _, err := db.Writer().ExecContext(ctx, `DELETE FROM people WHERE id = ?`, ids[0]); err != nil {
		t.Fatal(err)
	}
	if n := peopleFound(t, db, "people_words", "numéro0"); n != 1 {
		t.Fatalf("Numéro0 found %d times after one of two left, want 1", n)
	}
	var keys, words, tris int
	_ = db.Reader().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM people_keys), (SELECT count(*) FROM people_words), (SELECT count(*) FROM people_trigrams)`).Scan(&keys, &words, &tris)
	if keys != 3 || words != 3 || tris != 3 {
		t.Fatalf("after a removal: %d keys, %d words, %d trigrams", keys, words, tris)
	}
}

// TestPeopleIndex50k measures, on 50 000 people, forgetting 1 000 of them (as after an
// identification, PurgeUnusedPeople) and renaming 200: by their person_id (before 00071)
// and by their number. Opt-in: PROTOFLIX_BENCH=1. Results: engine/ffmpeg/README.md.
func TestPeopleIndex50k(t *testing.T) {
	if os.Getenv("PROTOFLIX_BENCH") == "" {
		t.Skip("set PROTOFLIX_BENCH=1 to measure")
	}
	ctx := context.Background()
	for _, c := range []struct {
		label   string
		version int64
	}{{"by person_id (before)", 70}, {"by number (now)", 0}} {
		db, _ := peopleBase(t, c.version)
		ids := addPeople(t, db, 50000)
		t0 := time.Now()
		for i := range 200 {
			if _, err := db.Writer().ExecContext(ctx, `UPDATE people SET name = ? WHERE id = ?`, fmt.Sprint("Renommée ", i), ids[i]); err != nil {
				t.Fatal(err)
			}
		}
		rename := time.Since(t0)
		t0 = time.Now()
		err := db.WithTx(ctx, func(tx *sql.Tx) error {
			for _, p := range ids[1000:2000] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE id = ?`, p); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("50 000 people, %s: 200 renames in %s (%s each), 1 000 removals in %s (%s each)", c.label,
			rename.Round(time.Millisecond), (rename / 200).Round(time.Microsecond), time.Since(t0).Round(time.Millisecond), (time.Since(t0) / 1000).Round(time.Microsecond))
		db.Close()
	}
}
