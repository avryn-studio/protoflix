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
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// TestMusic48k measures the music reads the audit V1 (13.1) pointed at, on a large
// collection: 4 000 albums by 1 500 artists, 48 000 tracks, each with its file, analysis
// and audio stream. Opt-in: PROTOFLIX_BENCH=1. Results: engine/ffmpeg/README.md.
func TestMusic48k(t *testing.T) {
	if os.Getenv("PROTOFLIX_BENCH") == "" {
		t.Skip("set PROTOFLIX_BENCH=1 to measure")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "music.db")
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

	const albums, artists, perAlbum = 4000, 1500, 12
	rng := rand.New(rand.NewPCG(5, 6))
	lib, src := id.New(), id.New()
	var tracks [][]byte
	start := time.Now()
	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		ex := func(q string, args ...any) {
			if err == nil {
				_, err = tx.ExecContext(ctx, q, args...)
			}
		}
		ex(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Musique', 'music', ?, ?)`, lib.Bytes(), now, now)
		ex(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, '/m', 'online', ?, ?)`, src.Bytes(), lib.Bytes(), now, now)
		arts := make([][]byte, artists)
		for i := range arts {
			arts[i] = id.New().Bytes()
			name := fmt.Sprintf("Artiste %d", i)
			ex(`INSERT INTO music_artists (id, library_id, name, sort_name, match_key, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				arts[i], lib.Bytes(), name, catalog.SortKey(name), fmt.Sprint(i), now)
		}
		words := []string{"love", "night", "rain", "blue", "fire", "road", "song", "heart", "light", "dream"}
		for a := 0; a < albums && err == nil; a++ {
			album := id.New().Bytes()
			title := fmt.Sprintf("%s album %d", words[rng.IntN(len(words))], a)
			ex(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, year, age_min, genres, match_state, added_at, created_at, updated_at)
			    VALUES (?, ?, 'album', ?, ?, ?, ?, ?, 0, '["Rock"]', 'auto', ?, ?, ?)`, album, lib.Bytes(), album, fmt.Sprint("a", a), title, catalog.SortKey(title), 1960+rng.IntN(65), now+int64(a), now, now)
			ex(`INSERT INTO music_albums (item_id, artist_id) VALUES (?, ?)`, album, arts[rng.IntN(artists)])
			for n := 1; n <= perAlbum; n++ {
				tr, ed, ver, f := id.New().Bytes(), id.New().Bytes(), id.New().Bytes(), id.New().Bytes()
				tt := fmt.Sprintf("%s %s %d", words[rng.IntN(len(words))], words[rng.IntN(len(words))], n)
				ex(`INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title, genres, match_state, added_at, created_at, updated_at)
				    VALUES (?, ?, 'track', ?, ?, ?, '', ?, ?, '[]', 'auto', ?, ?, ?)`, tr, lib.Bytes(), album, album, n, tt, catalog.SortKey(tt), now, now, now)
				ex(`INSERT INTO music_tracks (item_id, disc, number, artist) VALUES (?, 1, ?, '')`, tr, n)
				ex(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', ?)`, ed, tr, now)
				ex(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, ?)`, ver, ed, now)
				ex(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
				    VALUES (?, ?, ?, 9000000, 1, 'present', ?, ?, ?, ?, ?, ?, 'linked')`, f, src.Bytes(), fmt.Sprintf("a%d/%02d.flac", a, n), now, now, now, now, now, ver)
				ex(`INSERT INTO media_analyses (file_id, status, container, duration_ms, bit_rate, parser_version, engine, analyzed_at) VALUES (?, 'ok', 'flac', 240000, 900000, 1, 'ffprobe', ?)`, f, now)
				ex(`INSERT INTO media_streams (file_id, stream_index, kind, codec, sample_rate, channels, bit_depth) VALUES (?, 0, 'audio', 'flac', 44100, 2, 16)`, f)
				tracks = append(tracks, tr)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d albums, %d artists, %d tracks made in %s", albums, artists, len(tracks), time.Since(start).Round(time.Millisecond))

	st := sqlstore.New(db)
	q := catalog.MusicQuery{Libs: []id.ID{lib}, AgeLimit: 99, Limit: 60}
	timed := func(what string, call func() error) {
		t.Helper()
		var d []time.Duration
		for range 7 {
			t0 := time.Now()
			if err := call(); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			d = append(d, time.Since(t0))
		}
		slices.Sort(d)
		t.Logf("%s: median %s, max %s (7 runs)", what, d[3].Round(time.Microsecond), d[6].Round(time.Microsecond))
	}
	albumPage := func(sort string, offset int) func() error {
		return func() error {
			qq := q
			qq.Sort, qq.Offset = sort, offset
			_, _, err := st.MusicAlbums(ctx, qq)
			return err
		}
	}
	timed("albums, first page of 60 by date, with its total", albumPage("recent", 0))
	timed("albums, page at 3 900 by title, with its total", albumPage("title", 3900))
	timed("artists, first page of 60, with its total", func() error {
		_, _, err := st.MusicArtists(ctx, q)
		return err
	})
	timed("albums, first page of 60 by date, total kept (not counted)", func() error {
		qq := q
		qq.Sort, qq.NoTotal = "recent", true
		_, _, err := st.MusicAlbums(ctx, qq)
		return err
	})
	timed("artists, first page of 60, total kept (not counted)", func() error {
		qq := q
		qq.NoTotal = true
		_, _, err := st.MusicArtists(ctx, qq)
		return err
	})
	timed("search of tracks « love night », 20 hits", func() error {
		qq := q
		qq.Text, qq.Limit = catalog.SortKey("love night"), 20
		_, err := st.SearchTracks(ctx, qq)
		return err
	})
	for _, text := range []string{"love", "ght 7", "nothing like it"} {
		timed("search of tracks « "+text+" », 20 hits", func() error {
			qq := q
			qq.Text, qq.Limit = catalog.SortKey(text), 20
			_, err := st.SearchTracks(ctx, qq)
			return err
		})
	}
	timed("search of artists « 12 »", func() error {
		qq := q
		qq.Text = "12"
		_, _, err := st.MusicArtists(ctx, qq)
		return err
	})
	timed("search of artists « iste 12 »", func() error {
		qq := q
		qq.Text = "iste 12"
		_, _, err := st.MusicArtists(ctx, qq)
		return err
	})
	timed("search of albums « love »", func() error {
		qq := q
		qq.Text, qq.Sort, qq.Limit = "love", "title", 20
		_, _, err := st.MusicAlbums(ctx, qq)
		return err
	})
	pl := make([]id.ID, 0, 100)
	for i := range 100 {
		v, _ := id.FromBytes(tracks[rng.IntN(len(tracks))])
		_ = i
		pl = append(pl, v)
	}
	timed("a playlist of 100 tracks from 100 albums", func() error {
		_, err := st.TracksByID(ctx, q, pl)
		return err
	})
}
