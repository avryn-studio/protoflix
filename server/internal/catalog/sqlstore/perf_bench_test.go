package sqlstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// TestBrowseAndIndex50k measures, on 50 000 films, what the audit V1 (zone 13) changed: the grid's
// pages, walking the whole catalogue as the web did, an update of the search index, "continue
// watching" and deleting a work with history; each time as before and as now, on the same base. Opt-in:
// PROTOFLIX_BENCH=1. Results: engine/ffmpeg/README.md.
func TestBrowseAndIndex50k(t *testing.T) {
	if os.Getenv("PROTOFLIX_BENCH") == "" {
		t.Skip("set PROTOFLIX_BENCH=1 to measure")
	}
	ctx := context.Background()
	db, lib, acc, items := seed50k(t, filepath.Join(t.TempDir(), "bench.db"))
	defer db.Close()
	const works = 50000
	benchBrowse(t, ctx, db, lib, acc, items, works)
}

// seed50k makes the base: 50 000 films, 100 000 views on the first 1 000, 20 000 progress rows.
func seed50k(t *testing.T, path string) (*sqlitedb.DB, id.ID, id.ID, [][]byte) {
	t.Helper()
	ctx := context.Background()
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

	const works = 50000
	rng := rand.New(rand.NewPCG(3, 4))
	lib, src, acc := id.New(), id.New(), id.New()
	items := make([][]byte, works)
	start := time.Now()
	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		ex := func(q string, args ...any) {
			if err == nil {
				_, err = tx.ExecContext(ctx, q, args...)
			}
		}
		ex(`INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
			VALUES (?, 'a@x.test', 'a@x.test', 'A', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, acc.Bytes())
		ex(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Films', 'movies', ?, ?)`, lib.Bytes(), now, now)
		ex(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, '/films', 'online', ?, ?)`,
			src.Bytes(), lib.Bytes(), now, now)
		for i := 0; i < works && err == nil; i++ {
			title := fmt.Sprintf("film %d %d", rng.IntN(1000), i)
			item, ed, ver, file := id.New().Bytes(), id.New().Bytes(), id.New().Bytes(), id.New().Bytes()
			items[i] = item
			ex(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, year, age_min, genres, match_state, added_at, created_at, updated_at)
			    VALUES (?, ?, 'movie', ?, ?, ?, ?, ?, 0, '["Drame"]', 'unmatched', ?, ?, ?)`,
				item, lib.Bytes(), item, fmt.Sprint(i), title, catalog.SortKey(title), 1950+rng.IntN(75), now+int64(i), now, now)
			ex(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', ?)`, ed, item, now)
			ex(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, ?)`, ver, ed, now)
			ex(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
			    VALUES (?, ?, ?, 1, 1, 'present', ?, ?, ?, ?, ?, ?, 'linked')`, file, src.Bytes(), fmt.Sprintf("f%d.mkv", i), now, now, now, now, now, ver)
			ex(sqlitedb.SearchKey, item)
			ex(sqlitedb.SearchWords, item, title, "", "Drame", "")
			ex(sqlitedb.SearchTrigrams, item, title)
		}
		// History and progress: 100 000 views on the first 1 000 works, 20 000 progress rows.
		for i := 0; i < 100000 && err == nil; i++ {
			ex(`INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, ?)`, id.New().Bytes(), acc.Bytes(), items[i%1000], now-int64(i))
		}
		for i := 0; i < 20000 && err == nil; i++ {
			ex(`INSERT INTO playback_progress (account_id, item_id, position_ms, duration_ms, completed, client_event_at, updated_at) VALUES (?, ?, ?, 7200000, 0, ?5, ?5)`,
				acc.Bytes(), items[works-1-i], 60000+i, nil, now-int64(i))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("base of %d films, 100 000 views, 20 000 progress rows made in %s", works, time.Since(start).Round(time.Millisecond))
	return db, lib, acc, items
}

func benchBrowse(t *testing.T, ctx context.Context, db *sqlitedb.DB, lib, acc id.ID, items [][]byte, works int) {
	w := db.Writer()
	timed := func(what string, n int, call func(i int) error) time.Duration {
		t.Helper()
		var d []time.Duration
		for i := range n {
			t0 := time.Now()
			if err := call(i); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			d = append(d, time.Since(t0))
		}
		slices.Sort(d)
		t.Logf("%s: median %s, max %s (%d runs)", what, d[len(d)/2].Round(time.Microsecond), d[len(d)-1].Round(time.Microsecond), n)
		return d[len(d)/2]
	}
	libs := `["` + fmt.Sprintf("%X", lib.Bytes()) + `"]`

	// The grid's first page, by date added: the old plan (by the library's index, then a sort) and the new one.
	page := func(hint string) func(int) error {
		q := `SELECT i.id FROM media_items i WHERE i.parent_id IS NULL AND i.kind <> 'album' AND ` + hint + `i.library_id IN (SELECT unhex(value) FROM json_each(?))
			AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
			JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
			ORDER BY i.added_at DESC, i.id DESC LIMIT 200`
		return func(int) error {
			rows, err := db.Reader().QueryContext(ctx, q, libs)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
			}
			return rows.Err()
		}
	}
	timed("grid page of 200, by the library's index (before)", 10, page(""))
	timed("grid page of 200, by the order's index (now)", 10, page("+"))

	// Walking the whole catalogue page by page, as the web's home did, through the store as it is now.
	store := sqlstore.New(db)
	timed("whole catalogue, 250 pages of 200 (now)", 3, func(int) error {
		q := catalog.Query{Libraries: []id.ID{lib}, AgeLimit: 99, Sort: catalog.SortAdded, Limit: 200}
		for {
			_, next, err := store.ListTop(ctx, q)
			if err != nil || next == "" {
				return err
			}
			q.Cursor = next
		}
	})

	// One work's search entry written again: by its id (before) and by its number (now).
	timed("search entry rewritten, by the work's id (before)", 50, func(i int) error {
		it := items[i]
		for _, q := range []string{`DELETE FROM search_words WHERE item_id = ?`, `DELETE FROM search_trigrams WHERE item_id = ?`} {
			if _, err := w.ExecContext(ctx, q, it); err != nil {
				return err
			}
		}
		if _, err := w.ExecContext(ctx, sqlitedb.SearchWords, it, "film", "", "Drame", ""); err != nil {
			return err
		}
		_, err := w.ExecContext(ctx, sqlitedb.SearchTrigrams, it, "film")
		return err
	})
	timed("search entry rewritten, by the work's number (now)", 50, func(i int) error {
		it := items[100+i]
		for _, q := range []string{sqlitedb.SearchForgetWords, sqlitedb.SearchForgetTrigrams, sqlitedb.SearchKey} {
			if _, err := w.ExecContext(ctx, q, it); err != nil {
				return err
			}
		}
		if _, err := w.ExecContext(ctx, sqlitedb.SearchWords, it, "film", "", "Drame", ""); err != nil {
			return err
		}
		_, err := w.ExecContext(ctx, sqlitedb.SearchTrigrams, it, "film")
		return err
	})

	// "Continue watching" over 20 000 progress rows, with its index, then without it (before).
	resume := func(int) error {
		_, err := store.ResumePoints(ctx, acc, catalog.Query{Libraries: []id.ID{lib}, AgeLimit: 99, Limit: 50})
		return err
	}
	timed("continue watching, 20 000 progress rows (now)", 10, resume)
	if _, err := w.ExecContext(ctx, `DROP INDEX playback_progress_latest`); err != nil {
		t.Fatal(err)
	}
	timed("continue watching, without its index (before)", 10, resume)

	// Deleting a work with 100 views: with the item_id index, then without it (before).
	del := func(off int) func(int) error {
		return func(i int) error {
			_, err := w.ExecContext(ctx, `DELETE FROM media_items WHERE id = ?`, items[off+i])
			return err
		}
	}
	timed("work with 100 views deleted (now)", 20, del(0))
	if _, err := w.ExecContext(ctx, `DROP INDEX watch_history_item`); err != nil {
		t.Fatal(err)
	}
	timed("work with 100 views deleted, without the item_id index (before)", 20, del(20))
}

// TestPragmas50k measures, on the same 50 000 films, what PRAGMA optimize and larger caches change
// (audit V1, 13.1): the default connection, then a 16 MiB cache with 256 MiB of mmap, then after
// optimize. Cold reads first (the base just reopened), then warm. Opt-in: PROTOFLIX_BENCH=1.
func TestPragmas50k(t *testing.T) {
	if os.Getenv("PROTOFLIX_BENCH") == "" {
		t.Skip("set PROTOFLIX_BENCH=1 to measure")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bench.db")
	db, lib, acc, _ := seed50k(t, path)
	db.Close()
	libs := `["` + fmt.Sprintf("%X", lib.Bytes()) + `"]`
	queries := map[string]string{
		"count of the grid (every work checked)": `SELECT count(*) FROM media_items i WHERE i.parent_id IS NULL AND i.library_id IN (SELECT unhex(value) FROM json_each(?1))
			AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
			JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))`,
		"grid page 250 of 200, by date added": `SELECT i.id FROM media_items i WHERE i.parent_id IS NULL AND +i.library_id IN (SELECT unhex(value) FROM json_each(?1))
			AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
			JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
			ORDER BY i.added_at DESC, i.id DESC LIMIT 200 OFFSET 49800`,
		"search « film 42 »": `SELECT item_id FROM search_words WHERE search_words MATCH '"film" "42"*' LIMIT 50`,
		"continue watching": `SELECT p.item_id FROM playback_progress p JOIN media_items i ON i.id = p.item_id
			WHERE p.account_id = ?2 AND (p.completed = 1 OR p.position_ms > 0) ORDER BY p.updated_at DESC, p.item_id DESC LIMIT 50`,
	}
	names := slices.Sorted(maps.Keys(queries))
	run := func(label, extra string) {
		conn, err := sql.Open("sqlite", sqlitedb.DSN(path, true, 5*time.Second)+extra)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetMaxOpenConns(1)
		for _, n := range names {
			var d []time.Duration
			for i := 0; i < 6; i++ {
				t0 := time.Now()
				rows, err := conn.QueryContext(ctx, queries[n], libs, acc.Bytes())
				if err != nil {
					t.Fatalf("%s: %v", n, err)
				}
				for rows.Next() {
				}
				rows.Close()
				d = append(d, time.Since(t0))
			}
			warm := slices.Clone(d[1:])
			slices.Sort(warm)
			t.Logf("%s, %s: first %s, then median %s", label, n, d[0].Round(time.Microsecond), warm[len(warm)/2].Round(time.Microsecond))
		}
	}
	dropCache := func() { _ = exec.Command("sh", "-c", "sync; echo 1 > /proc/sys/vm/drop_caches").Run() }
	dropCache()
	run("default", "")
	dropCache()
	run("cache 16 MiB, mmap 256 MiB", "&_pragma=cache_size(-16384)&_pragma=mmap_size(268435456)")
	w, err := sql.Open("sqlite", sqlitedb.DSN(path, false, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	if _, err := w.ExecContext(ctx, `PRAGMA optimize(0x10002)`); err != nil {
		t.Fatal(err)
	}
	t.Logf("PRAGMA optimize on 50 000 films: %s", time.Since(t0).Round(time.Millisecond))
	w.Close()
	dropCache()
	run("after optimize", "")
	dropCache()
	run("after optimize, cache 16 MiB, mmap 256 MiB", "&_pragma=cache_size(-16384)&_pragma=mmap_size(268435456)")
}

// TestGridTotal50k measures the first page of the grid on 50 000 films as a client asks
// for it, with its total: counted each time (before), then kept until the catalogue
// changes (audit V1 13.1). Opt-in: PROTOFLIX_BENCH=1. Results: engine/ffmpeg/README.md.
func TestGridTotal50k(t *testing.T) {
	if os.Getenv("PROTOFLIX_BENCH") == "" {
		t.Skip("set PROTOFLIX_BENCH=1 to measure")
	}
	ctx := context.Background()
	db, lib, acc, _ := seed50k(t, filepath.Join(t.TempDir(), "bench.db"))
	defer db.Close()
	svc := catalog.NewService(sqlstore.New(db), func(context.Context, identity.Principal) ([]id.ID, error) { return []id.ID{lib}, nil })
	p := identity.Principal{AccountID: acc, Role: identity.RoleAdmin}
	first := func() catalog.Page {
		pg, err := svc.List(ctx, p, catalog.Query{Kind: catalog.Movie, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		if pg.Total == nil || *pg.Total != 50000 {
			t.Fatalf("total %v", pg.Total)
		}
		return pg
	}
	first() // warm the pages of the base
	measure := func(label string, forget bool) {
		var d []time.Duration
		for range 10 {
			if forget {
				svc.ForgetTotals()
			}
			t0 := time.Now()
			first()
			d = append(d, time.Since(t0))
		}
		slices.Sort(d)
		t.Logf("first page of 50 with its total, %s: median %s, max %s (10 runs)", label, d[5].Round(time.Microsecond), d[9].Round(time.Microsecond))
	}
	measure("counted each time (before)", true)
	measure("total kept (now)", false)
}
