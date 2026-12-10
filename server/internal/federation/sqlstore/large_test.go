package sqlstore_test

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/federation/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func openDB(t testing.TB, name string) *sqlitedb.DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), name+".db")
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
	t.Cleanup(func() { db.Close() })
	return db
}

// fillLibrary writes films and series as a scan and an analysis would.
func fillLibrary(t testing.TB, db *sqlitedb.DB, films, series, seasons, episodes int) (lib id.ID) {
	t.Helper()
	ctx := context.Background()
	lib, src := id.New(), id.New()
	var err error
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
		file := func(item []byte, n int) {
			ed, ver, f := id.New().Bytes(), id.New().Bytes(), id.New().Bytes()
			ex(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', ?)`, ed, item, now)
			ex(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, ?)`, ver, ed, now)
			ex(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
			    VALUES (?, ?, ?, 4000000000, 1, 'present', ?, ?, ?, ?, ?, ?, 'linked')`, f, src.Bytes(), fmt.Sprintf("f%d.mkv", n), now, now, now, now, now, ver)
			ex(`INSERT INTO media_analyses (file_id, status, container, duration_ms, bit_rate, parser_version, engine, analyzed_at) VALUES (?, 'ok', 'matroska,webm', 6000000, 8000000, 1, 'ffprobe', ?)`, f, now)
			ex(`INSERT INTO media_streams (file_id, stream_index, kind, codec, width, height, hdr) VALUES (?, 0, 'video', 'hevc', 3840, 2160, 'hdr10')`, f)
			ex(`INSERT INTO media_streams (file_id, stream_index, kind, codec, channels, language) VALUES (?, 1, 'audio', 'eac3', 6, 'fra')`, f)
			ex(`INSERT INTO media_streams (file_id, stream_index, kind, codec, channels, language) VALUES (?, 2, 'audio', 'eac3', 6, 'eng')`, f)
			ex(`INSERT INTO media_streams (file_id, stream_index, kind, codec, language, subtitle_format) VALUES (?, 3, 'subtitle', 'subrip', 'fra', 'text')`, f)
			ex(`INSERT INTO media_chapters (file_id, position, start_ms, end_ms, title) VALUES (?, 0, 0, 600000, 'Chapitre 1')`, f)
		}
		top := func(kind string, n int) []byte {
			item := id.New().Bytes()
			title := fmt.Sprintf("Titre %s %d", kind, n)
			ex(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, year, age_min, genres, synopsis, match_state, added_at, created_at, updated_at)
			    VALUES (?, ?, ?, ?, ?, ?, ?, ?, 12, '["Drame","Thriller"]', ?, 'auto', ?, ?, ?)`,
				item, lib.Bytes(), kind, item, fmt.Sprint(kind, n), title, title, 1950+n%75,
				"Un résumé de quelques lignes, comme ceux que donne un service de métadonnées pour un film ou une série, sans plus.", now+int64(n), now, now)
			ex(`INSERT INTO external_ids (item_id, library_id, provider, external_id) VALUES (?, ?, 'tmdb', ?)`, item, lib.Bytes(), fmt.Sprint(kind, n))
			for _, k := range []string{"poster", "backdrop"} {
				ex(`INSERT INTO artwork_assets (id, item_id, kind, source, remote_path, created_at) VALUES (?, ?, ?, 'tmdb', '/x.jpg', ?)`, id.New().Bytes(), item, k, now)
			}
			return item
		}
		for i := 0; i < films && err == nil; i++ {
			file(top("movie", i), i)
		}
		for i := 0; i < series && err == nil; i++ {
			sr := top("series", i)
			for s := 1; s <= seasons; s++ {
				season := id.New().Bytes()
				ex(`INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title, genres, match_state, added_at, created_at, updated_at)
				    VALUES (?, ?, 'season', ?, ?, ?, '', ?, ?, '[]', 'auto', ?, ?, ?)`, season, lib.Bytes(), sr, sr, s, fmt.Sprint("Saison ", s), fmt.Sprint("saison ", s), now, now, now)
				for e := 1; e <= episodes; e++ {
					ep := id.New().Bytes()
					ex(`INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title, genres, match_state, added_at, created_at, updated_at)
					    VALUES (?, ?, 'episode', ?, ?, ?, '', ?, ?, '[]', 'auto', ?, ?, ?)`, ep, lib.Bytes(), season, sr, e, fmt.Sprint("Épisode ", e), fmt.Sprint("episode ", e), now, now, now)
					file(ep, 1_000_000+i*1000+s*100+e)
				}
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

// TestLargeCatalog measures a link over a large library: the export, its
// pages, their import, a second reading, and the search of twins. Run with
// PROTOFLIX_LARGE=1; figures go into docs/design/federation/README.md.
func TestLargeCatalog(t *testing.T) {
	if os.Getenv("PROTOFLIX_LARGE") == "" {
		t.Skip("PROTOFLIX_LARGE=1 to measure")
	}
	ctx := context.Background()
	films, series, seasons, episodes := 10_000, 100, 3, 10
	a, b := openDB(t, "a"), openDB(t, "b")
	t0 := time.Now()
	lib := fillLibrary(t, a, films, series, seasons, episodes)
	t.Logf("A: %d films, %d series of %d episodes written in %s", films, series, seasons*episodes, time.Since(t0).Round(time.Millisecond))
	own := fillLibrary(t, b, films/2, 0, 0, 0) // B has half of them too: twins
	_ = own

	as, bs := sqlstore.New(a), sqlstore.New(b)
	gs := []federation.Grant{{Scope: federation.ScopeLibrary, Target: lib, Level: federation.LevelPlay}}

	t0 = time.Now()
	if _, err := as.Fingerprint(ctx, []id.ID{lib}, gs, 99); err != nil {
		t.Fatal(err)
	}
	t.Logf("A: fingerprint in %s", time.Since(t0).Round(time.Microsecond))

	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	t0 = time.Now()
	cat, err := as.Export(ctx, []id.ID{lib}, gs, 99)
	if err != nil {
		t.Fatal(err)
	}
	exportTime := time.Since(t0)
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	cat.Version = federation.ProtocolVersion
	cat.Items = federation.WorkOrderForTest(cat.Items)
	pages := federation.PageBoundsForTest(cat.Items, federation.CatalogPage)
	var total, biggest int
	bodies := make([]federation.Catalog, len(pages))
	for i, pb := range pages {
		pc := cat
		pc.Items, pc.Page, pc.Pages = cat.Items[pb[0]:pb[1]], i, len(pages)
		body, _ := json.Marshal(pc)
		total += len(body)
		biggest = max(biggest, len(body))
		bodies[i] = pc
	}
	t.Logf("A: export of %d entries in %s (%.0f MiB allocated); %d pages, %.1f MiB in all, %.0f KiB at most",
		len(cat.Items), exportTime.Round(time.Millisecond), float64(after.TotalAlloc-before.TotalAlloc)/(1<<20), len(pages),
		float64(total)/(1<<20), float64(biggest)/(1<<10))

	pub, _, _ := ed25519.GenerateKey(nil)
	l := federation.Link{ID: id.New(), AccountID: id.New(), PeerKey: pub, PeerLinkID: id.New(), PeerName: "A", Label: "", State: federation.StateActive,
		MaxStreams: 2, Transcode: true, CreatedAt: time.Now()}
	if _, err := b.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, created_at, updated_at, password_changed_at)
VALUES (?, 'b@example.test', 'b@example.test', '$argon2id$x', 'admin', 'B', '#123456', 0, 0, 0)`, l.AccountID.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := bs.CreateLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	read := func(what string) {
		st := federation.NewImportState()
		var slowest time.Duration
		t0 := time.Now()
		for i, pc := range bodies {
			p0 := time.Now()
			if err := bs.ImportPage(ctx, l, pc, time.Now(), st, i == len(bodies)-1); err != nil {
				t.Fatal(err)
			}
			slowest = max(slowest, time.Since(p0))
		}
		t.Logf("B: %s in %s, the longest page (one transaction) %s", what, time.Since(t0).Round(time.Millisecond), slowest.Round(time.Millisecond))
	}
	read("first reading, every entry new")
	read("second reading, every entry known")
	var n, eps int
	if err := b.Reader().QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE kind = 'episode') FROM media_items i
JOIN federation_libraries f ON f.library_id = i.library_id`).Scan(&n, &eps); err != nil {
		t.Fatal(err)
	}
	if n != len(cat.Items) || eps != series*seasons*episodes {
		t.Fatalf("B holds %d entries (%d episodes), want %d (%d)", n, eps, len(cat.Items), series*seasons*episodes)
	}

	var libs []id.ID
	rows, err := b.Reader().QueryContext(ctx, `SELECT id FROM libraries`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var x []byte
		_ = rows.Scan(&x)
		v, _ := id.FromBytes(x)
		libs = append(libs, v)
	}
	rows.Close()
	t0 = time.Now()
	tw, err := bs.Twins(ctx, libs)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("B: twins over %d libraries, %d rows, in %s", len(libs), len(tw), time.Since(t0).Round(time.Millisecond))
}
