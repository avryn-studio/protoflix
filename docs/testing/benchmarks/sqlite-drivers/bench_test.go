package bench

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3" // driver "sqlite3" (cgo)
	_ "modernc.org/sqlite"          // driver "sqlite" (pure Go)
)

var drivers = []struct{ name, driver string }{{"modernc", "sqlite"}, {"mattn-cgo", "sqlite3"}}

func dsn(path string, ro bool) string {
	q := "?_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL&_foreign_keys=1"
	if ro {
		return path + q + "&_query_only=1"
	}
	return path + q + "&_txlock=immediate"
}

func setup(b *testing.B, driver string) (w, r *sql.DB) {
	p := filepath.Join(b.TempDir(), "b.db")
	w, err := sql.Open(driver, dsn(p, false))
	if err != nil {
		b.Fatal(err)
	}
	w.SetMaxOpenConns(1)
	if _, err := w.Exec(`CREATE TABLE progress (account BLOB NOT NULL, item BLOB NOT NULL, position INTEGER NOT NULL, updated INTEGER NOT NULL, PRIMARY KEY (account, item)) STRICT`); err != nil {
		b.Fatal(err)
	}
	tx, _ := w.Begin()
	for i := 0; i < 100000; i++ {
		if _, err := tx.Exec("INSERT INTO progress VALUES (?, ?, ?, ?)", key(i%20), key(i), i, i); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	r, err = sql.Open(driver, dsn(p, true))
	if err != nil {
		b.Fatal(err)
	}
	r.SetMaxOpenConns(8)
	b.Cleanup(func() { r.Close(); w.Close() })
	return w, r
}

func key(i int) []byte { return []byte(fmt.Sprintf("%016d", i)) }

// One upsert per transaction: a playback progress update.
func BenchmarkUpsertPerTx(b *testing.B) {
	for _, d := range drivers {
		b.Run(d.name, func(b *testing.B) {
			w, _ := setup(b, d.driver)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tx, err := w.Begin()
				if err != nil {
					b.Fatal(err)
				}
				if _, err := tx.Exec(`INSERT INTO progress VALUES (?, ?, ?, ?) ON CONFLICT (account, item) DO UPDATE SET position = excluded.position, updated = excluded.updated`, key(i%20), key(i%5000), i, i); err != nil {
					b.Fatal(err)
				}
				if err := tx.Commit(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// 1000 inserts per transaction: a scan batch. Reported per row.
func BenchmarkBatchInsertPerRow(b *testing.B) {
	for _, d := range drivers {
		b.Run(d.name, func(b *testing.B) {
			w, _ := setup(b, d.driver)
			b.ResetTimer()
			n := 0
			for n < b.N {
				tx, _ := w.Begin()
				stmt, _ := tx.Prepare("INSERT INTO progress VALUES (?, ?, ?, ?)")
				for j := 0; j < 1000 && n < b.N; j++ {
					if _, err := stmt.Exec(key(1000+n%7), key(1_000_000+n), n, n); err != nil {
						b.Fatal(err)
					}
					n++
				}
				stmt.Close()
				if err := tx.Commit(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// Point reads by primary key from 8 parallel readers.
func BenchmarkPointReadParallel(b *testing.B) {
	for _, d := range drivers {
		b.Run(d.name, func(b *testing.B) {
			_, r := setup(b, d.driver)
			b.SetParallelism(1)
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				i := 0
				for pb.Next() {
					var pos int64
					if err := r.QueryRow("SELECT position FROM progress WHERE account = ? AND item = ?", key(i%20), key(i%100000)).Scan(&pos); err != nil && err != sql.ErrNoRows {
						b.Fatal(err)
					}
					i += 7919
				}
			})
		})
	}
}

// Range read: one account's 5000 rows, the shape of a "continue watching" scan.
func BenchmarkRangeRead(b *testing.B) {
	for _, d := range drivers {
		b.Run(d.name, func(b *testing.B) {
			_, r := setup(b, d.driver)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rows, err := r.Query("SELECT item, position FROM progress WHERE account = ? ORDER BY updated DESC LIMIT 5000", key(i%20))
				if err != nil {
					b.Fatal(err)
				}
				for rows.Next() {
					var it []byte
					var p int64
					rows.Scan(&it, &p)
				}
				rows.Close()
			}
		})
	}
}
