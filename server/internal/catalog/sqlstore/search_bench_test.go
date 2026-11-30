package sqlstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/identity"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// TestSearchLatency50k measures search on 50 000 works (ADR 0015
// acceptance). Opt-in: PROTOFLIX_BENCH=1 (it takes a few seconds and the
// numbers depend on the machine). Results: docs/testing/benchmarks.
func TestSearchLatency50k(t *testing.T) {
	if os.Getenv("PROTOFLIX_BENCH") == "" {
		t.Skip("set PROTOFLIX_BENCH=1 to measure")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bench.db")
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

	words := []string{"dune", "alien", "matrix", "amour", "nuit", "soleil", "guerre", "étoile", "retour", "dernier", "premier",
		"homme", "femme", "ville", "mer", "roi", "reine", "ombre", "lumière", "temps", "chemin", "secret", "voyage", "maison"}
	genres := []string{"Drame", "Comédie", "Science-Fiction", "Action", "Thriller", "Animation", "Documentaire"}
	rng := rand.New(rand.NewPCG(1, 2))
	lib, src := id.New(), id.New()
	start := time.Now()
	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		ex := func(q string, args ...any) {
			if err == nil {
				_, err = tx.ExecContext(ctx, q, args...)
			}
		}
		ex(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Films', 'movies', ?, ?)`, lib.Bytes(), now, now)
		ex(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, '/films', 'online', ?, ?)`,
			src.Bytes(), lib.Bytes(), now, now)
		for i := 0; i < 50000 && err == nil; i++ {
			title := fmt.Sprintf("%s %s %d", words[rng.IntN(len(words))], words[rng.IntN(len(words))], i)
			item, ed, ver, file := id.New().Bytes(), id.New().Bytes(), id.New().Bytes(), id.New().Bytes()
			g := fmt.Sprintf(`["%s"]`, genres[rng.IntN(len(genres))])
			age := []int{0, 10, 12, 16, 18}[rng.IntN(5)]
			ex(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, year, age_min, genres, match_state, added_at, created_at, updated_at)
			    VALUES (?, ?, 'movie', ?, ?, ?, ?, ?, ?, ?, 'unmatched', ?, ?, ?)`,
				item, lib.Bytes(), item, fmt.Sprint(i), title, catalog.SortKey(title), 1950+rng.IntN(75), age, g, now+int64(i), now, now)
			ex(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', ?)`, ed, item, now)
			ex(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, ?)`, ver, ed, now)
			ex(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
			    VALUES (?, ?, ?, 1, 1, 'present', ?, ?, ?, ?, ?, ?, 'linked')`, file, src.Bytes(), fmt.Sprintf("f%d.mkv", i), now, now, now, now, now, ver)
			ex(`INSERT INTO media_streams (file_id, stream_index, kind, codec, width, height, hdr) VALUES (?, 0, 'video', 'hevc', 3840, 2160, ?)`,
				file, []string{"none", "none", "none", "hdr10"}[rng.IntN(4)])
			ex(`INSERT INTO search_words (item_id, title, original_title, genres) VALUES (?, ?, '', ?)`, item, title, genres[0])
			ex(`INSERT INTO search_trigrams (item_id, titles) VALUES (?, ?)`, item, title)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("50 000 works inserted in %s", time.Since(start).Round(time.Millisecond))

	counted := time.Now()
	if c, err := libstore.New(db).ItemCounts(ctx, 99); err != nil || c[lib].Items != 50000 {
		t.Fatalf("counts: %+v, %v", c, err)
	}
	t.Logf("library counts on 50 000 works: %s", time.Since(counted).Round(time.Millisecond))

	store := sqlstore.New(db)
	svc := catalog.NewService(store, func(context.Context, identity.Principal) ([]id.ID, error) { return []id.ID{lib}, nil })
	admin := identity.Principal{Role: identity.RoleAdmin, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone}}
	kid := identity.Principal{Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age12}}
	timed := func(what string, call func() error) {
		t.Helper()
		var d []time.Duration
		for range 10 {
			t0 := time.Now()
			if err := call(); err != nil {
				t.Fatal(err)
			}
			d = append(d, time.Since(t0))
		}
		slices.Sort(d)
		t.Logf("%s over 50 000 works: median %s, max %s", what, d[len(d)/2].Round(time.Microsecond), d[len(d)-1].Round(time.Microsecond))
	}
	timed("first page with its total", func() error {
		_, err := svc.List(ctx, admin, catalog.Query{Sort: catalog.SortTitle, Limit: 50})
		return err
	})
	timed("first page under a genre and years", func() error {
		_, err := svc.List(ctx, kid, catalog.Query{Sort: catalog.SortTitle, Limit: 50, Genre: "Drame", YearMin: 1980, YearMax: 1989})
		return err
	})
	timed("first page under a quality", func() error {
		_, err := svc.List(ctx, admin, catalog.Query{Sort: catalog.SortTitle, Limit: 50, Quality: catalog.QualityHDR})
		return err
	})
	timed("choices", func() error {
		_, err := svc.Facets(ctx, admin, catalog.Query{Genre: "Drame"})
		return err
	})
	queries := []string{"dune", "alien matrix", "lumi", "ombre secret", "voyag", "étoile", "zzz", "12345", "retour du roi", "comédie"}
	var lat []time.Duration
	for round := 0; round < 20; round++ {
		for i, q := range queries {
			p := admin
			if i%2 == 1 {
				p = kid
			}
			t0 := time.Now()
			if _, err := svc.Search(ctx, p, q, "", 50); err != nil {
				t.Fatal(err)
			}
			lat = append(lat, time.Since(t0))
		}
	}
	slices.Sort(lat)
	pct := func(p float64) time.Duration { return lat[int(p*float64(len(lat)-1))] }
	t.Logf("search over 50 000 works, %d queries (50 results, summaries included): P50 %s, P95 %s, max %s",
		len(lat), pct(0.5).Round(time.Microsecond), pct(0.95).Round(time.Microsecond), lat[len(lat)-1].Round(time.Microsecond))
}
