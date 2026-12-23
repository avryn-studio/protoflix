package sqlstore

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// A wish and a request are looked up by their id, not by reading every id of the server: with 50,000 films
// and 400 of them, each page took more than 25 s (audit 2026-12).
func TestWishesAndRequestsAreLookedUpByTheirID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(t.Context(), path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for query, want := range map[string]int{wishesQuery: 2, heldQuery: 1} {
		seen := 0
		for _, step := range plan(t, db, query) {
			if f := strings.Fields(step); len(f) > 1 && f[1] == "x" {
				seen++
				if !strings.Contains(step, "external_id=?") {
					t.Errorf("reads more than the id asked: %s", step)
				}
			}
		}
		if seen != want {
			t.Errorf("%d look-ups, want %d", seen, want)
		}
	}
}

func plan(t *testing.T, db *sqlitedb.DB, query string) (steps []string) {
	t.Helper()
	var args []any
	for name, v := range map[string]any{"account": []byte{1}, "refs": `[]`, "libs": `[]`, "age": 99, "hidden": `[]`} {
		if strings.Contains(query, "@"+name) {
			args = append(args, sql.Named(name, v))
		}
	}
	rows, err := db.Reader().QueryContext(t.Context(), `EXPLAIN QUERY PLAN `+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var a, b, c int
		var step string
		if err := rows.Scan(&a, &b, &c, &step); err != nil {
			t.Fatal(err)
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return steps
}
