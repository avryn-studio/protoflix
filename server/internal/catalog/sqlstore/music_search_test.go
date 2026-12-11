package sqlstore_test

import (
	"context"
	"database/sql"
	"fmt"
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

// The music search finds text anywhere in a title or a name, through the
// trigram index (audit V1, 13.1) or, under three letters, by LIKE; the index
// follows renames and removals.
func TestMusicSearchFindsAnyPart(t *testing.T) {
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

	lib, src, artist := id.New(), id.New(), id.New()
	var album []byte
	tracks := map[string][]byte{}
	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		ex := func(q string, args ...any) {
			if err == nil {
				_, err = tx.ExecContext(ctx, q, args...)
			}
		}
		ex(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Musique', 'music', ?, ?)`, lib.Bytes(), now, now)
		ex(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, '/m', 'online', ?, ?)`, src.Bytes(), lib.Bytes(), now, now)
		ex(`INSERT INTO music_artists (id, library_id, name, sort_name, match_key, created_at) VALUES (?, ?, 'Étienne Daho', ?, 'daho', ?)`,
			artist.Bytes(), lib.Bytes(), catalog.SortKey("Étienne Daho"), now)
		album = id.New().Bytes()
		ex(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, age_min, genres, match_state, added_at, created_at, updated_at)
		    VALUES (?, ?, 'album', ?, 'a', 'Pop Satori', ?, 0, '[]', 'auto', ?, ?, ?)`, album, lib.Bytes(), album, catalog.SortKey("Pop Satori"), now, now, now)
		ex(`INSERT INTO music_albums (item_id, artist_id) VALUES (?, ?)`, album, artist.Bytes())
		for n, title := range []string{"Épaule tattoo", "Tombé pour la France", "Duel au soleil", "100% d'amour"} {
			tr, ed, ver, f := id.New().Bytes(), id.New().Bytes(), id.New().Bytes(), id.New().Bytes()
			ex(`INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title, genres, match_state, added_at, created_at, updated_at)
			    VALUES (?, ?, 'track', ?, ?, ?, '', ?, ?, '[]', 'auto', ?, ?, ?)`, tr, lib.Bytes(), album, album, n+1, title, catalog.SortKey(title), now, now, now)
			ex(`INSERT INTO music_tracks (item_id, disc, number, artist) VALUES (?, 1, ?, '')`, tr, n+1)
			ex(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', ?)`, ed, tr, now)
			ex(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, ?)`, ver, ed, now)
			ex(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
			    VALUES (?, ?, ?, 9000000, 1, 'present', ?, ?, ?, ?, ?, ?, 'linked')`, f, src.Bytes(), fmt.Sprintf("%02d.flac", n), now, now, now, now, now, ver)
			tracks[title] = tr
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	st := sqlstore.New(db)
	q := catalog.MusicQuery{Libs: []id.ID{lib}, AgeLimit: 99, Limit: 20}
	find := func(text string) []string {
		t.Helper()
		qq := q
		qq.Text = catalog.SortKey(text)
		hits, err := st.SearchTracks(ctx, qq)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range hits {
			out = append(out, h.Track.Title)
		}
		return out
	}
	for text, want := range map[string][]string{
		"pour la":   {"Tombé pour la France"},
		"EPAULE":    {"Épaule tattoo"},
		"ol":        {"Duel au soleil"}, // two letters: no trigram, LIKE
		"100%":      {"100% d'amour"},
		"oleil":     {"Duel au soleil"},
		"au revoir": nil,
	} {
		if got := find(text); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	albums := func(text string) int {
		qq := q
		qq.Text, qq.Sort = catalog.SortKey(text), "title"
		rows, _, err := st.MusicAlbums(ctx, qq)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	artists := func(text string) int {
		qq := q
		qq.Text = catalog.SortKey(text)
		rows, _, err := st.MusicArtists(ctx, qq)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if albums("sato") != 1 || albums("satan") != 0 || artists("ienne") != 1 || artists("daho") != 1 {
		t.Errorf("albums sato %d satan %d, artists ienne %d daho %d", albums("sato"), albums("satan"), artists("ienne"), artists("daho"))
	}

	// Renamed and removed, the index follows.
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.WithTx(ctx, func(tx *sql.Tx) error { _, err := tx.ExecContext(ctx, q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE media_items SET title = 'Week-end à Rome', sort_title = ? WHERE id = ?`, catalog.SortKey("Week-end à Rome"), tracks["Duel au soleil"])
	if got := find("soleil"); got != nil {
		t.Errorf("old title still found: %v", got)
	}
	if got := find("end a ro"); !slices.Equal(got, []string{"Week-end à Rome"}) {
		t.Errorf("new title: %v", got)
	}
	exec(`UPDATE music_artists SET name = 'Daho', sort_name = 'daho' WHERE id = ?`, artist.Bytes())
	if artists("ienne") != 0 {
		t.Error("old artist name still found")
	}
	exec(`DELETE FROM media_items WHERE id = ?`, tracks["Épaule tattoo"])
	if got := find("epaule"); got != nil {
		t.Errorf("removed track still found: %v", got)
	}
	var left int
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM music_track_trigrams`).Scan(&left); err != nil || left != 3 {
		t.Errorf("%d rows left in the track index (%v), want 3", left, err)
	}
}
