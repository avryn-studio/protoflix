package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

// linkMusic records what a track adds to the catalogue link (ADR 0025).
func (s *Store) linkMusic(ctx context.Context, tx *sql.Tx, library, album, track []byte, m *catalog.MusicLink, now int64) error {
	artist, err := s.musicArtist(ctx, tx, library, m.AlbumArtist, m.MBArtist, now)
	if err != nil {
		return err
	}
	var cur []byte
	var tagged int
	err = tx.QueryRowContext(ctx, `SELECT artist_id, artist_tagged FROM music_albums WHERE item_id = ?`, album).Scan(&cur, &tagged)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx, `INSERT INTO music_albums (item_id, artist_id, artist_tagged, compilation, musicbrainz_id) VALUES (?, ?, ?, ?, ?)`,
			album, artist, b2i(m.ArtistTagged), b2i(m.Compilation), m.MBAlbum); err != nil {
			return err
		}
	case err != nil:
		return err
	case tagged == 0 && !m.ArtistTagged && string(cur) != string(artist):
		// A second artist on an album that names none.
		various, err := s.musicArtist(ctx, tx, library, catalog.VariousArtists, "", now)
		if err != nil {
			return err
		}
		if string(various) != string(cur) {
			if _, err := tx.ExecContext(ctx, `UPDATE music_albums SET artist_id = ?, compilation = 1 WHERE item_id = ?`, various, album); err != nil {
				return err
			}
		}
	}
	// A track has no rating of its own; an album is for everyone (ADR 0025).
	if _, err := tx.ExecContext(ctx, `UPDATE media_items SET age_min = 0 WHERE id = ? AND age_min IS NULL`, album); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO music_tracks (item_id, disc, number, artist, musicbrainz_id) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (item_id) DO UPDATE SET disc = excluded.disc, number = excluded.number, artist = excluded.artist, musicbrainz_id = excluded.musicbrainz_id`,
		track, m.Disc, m.Number, m.Artist, m.MBTrack)
	return err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) musicArtist(ctx context.Context, tx *sql.Tx, library []byte, name, mbid string, now int64) ([]byte, error) {
	key := catalog.ArtistKey(name)
	var out []byte
	err := tx.QueryRowContext(ctx, `SELECT id FROM music_artists WHERE library_id = ? AND match_key = ?`, library, key).Scan(&out)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out = id.New().Bytes()
	_, err = tx.ExecContext(ctx, `INSERT INTO music_artists (id, library_id, name, sort_name, match_key, musicbrainz_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		out, library, name, catalog.SortKey(name), key, mbid, now)
	return out, err
}

// Conditions of every read: the rights of the account, and a file still there.
const (
	albumRights = `i.kind = 'album' AND i.parent_id IS NULL AND i.library_id IN (SELECT unhex(value) FROM json_each(?))
  AND (? >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= ?))`
	albumOnDisk = `EXISTS (SELECT 1 FROM media_items t JOIN editions e ON e.item_id = t.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE t.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))`
	albumColumns = `i.id, i.library_id, i.title, i.year, i.genres, i.added_at, a.id, a.name, m.compilation`
	albumFrom    = `FROM media_items i JOIN music_albums m ON m.item_id = i.id JOIN music_artists a ON a.id = m.artist_id`
)

var albumOrder = map[string]string{
	"":       `i.added_at DESC, i.id DESC`,
	"recent": `i.added_at DESC, i.id DESC`,
	"title":  `i.sort_title, i.id`,
	"artist": `a.sort_name, i.year, i.sort_title, i.id`,
	"year":   `i.year IS NULL, i.year DESC, i.sort_title, i.id`,
}

func likeText(t string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(t) + "%"
}

// textMatch: the clause that finds text inside the sort key col (audit V1,
// 13.1). Three characters or more go through the trigram index (migration
// 00074), as a phrase: the index holds every three letters in their order, so
// a phrase of them is the text anywhere in the key, without reading the key
// again as LIKE does. Shorter text, which has no trigram, compares every key.
func textMatch(col, key, index, indexed, text string) (string, string) {
	if trigrams(text) {
		return key + ` IN (SELECT ` + indexed + ` FROM ` + index + ` WHERE ` + index + ` MATCH ?)`, phrase(text)
	}
	return col + ` LIKE ? ESCAPE '\'`, likeText(text)
}

func trigrams(text string) bool { return utf8.RuneCountInString(text) >= 3 }

func phrase(text string) string { return `"` + strings.ReplaceAll(text, `"`, `""`) + `"` }

// commonTitle: more tracks than this hold the text, and the search goes through
// the tracks in title order until it has its page instead of sorting them all.
const commonTitle = 2000

func rightsArgs(q catalog.MusicQuery) []any {
	return []any{libsJSON(q.Libs), int64(q.AgeLimit), int64(q.AgeLimit)}
}

func scanAlbum(sc interface{ Scan(...any) error }) (catalog.AlbumRow, error) {
	var r catalog.AlbumRow
	var itemID, lib, artist []byte
	var year sql.NullInt64
	var genres string
	var added int64
	var comp int
	if err := sc.Scan(&itemID, &lib, &r.Title, &year, &genres, &added, &artist, &r.ArtistName, &comp); err != nil {
		return r, err
	}
	var err error
	if r.ID, err = id.FromBytes(itemID); err != nil {
		return r, err
	}
	if r.LibraryID, err = id.FromBytes(lib); err != nil {
		return r, err
	}
	if r.ArtistID, err = id.FromBytes(artist); err != nil {
		return r, err
	}
	if year.Valid {
		y := int(year.Int64)
		r.Year = &y
	}
	_ = json.Unmarshal([]byte(genres), &r.Genres)
	r.AddedAt = time.UnixMilli(added).UTC()
	r.Compilation = comp == 1
	return r, nil
}

// MusicAlbums returns a page of albums and how many there are in all.
func (s *Store) MusicAlbums(ctx context.Context, q catalog.MusicQuery) ([]catalog.AlbumRow, int, error) {
	where := albumRights + " AND " + albumOnDisk
	args := rightsArgs(q)
	if q.Artist != nil {
		where += ` AND m.artist_id = ?`
		args = append(args, q.Artist.Bytes())
	}
	if q.Genre != "" {
		where += ` AND EXISTS (SELECT 1 FROM json_each(i.genres) g WHERE lower(g.value) = lower(?))`
		args = append(args, q.Genre)
	}
	if q.Text != "" {
		clause, arg := textMatch("i.sort_title", "i.id", "music_album_trigrams", "item_id", q.Text)
		where += ` AND ` + clause
		args = append(args, arg)
	}
	var total int
	if !q.NoTotal {
		if err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) `+albumFrom+` WHERE `+where, args...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("music albums: %w", err)
		}
	}
	order, ok := albumOrder[q.Sort]
	if !ok {
		return nil, 0, catalog.ErrBadQuery
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+albumColumns+` `+albumFrom+` WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, int64(q.Limit), int64(q.Offset))...)
	if err != nil {
		return nil, 0, fmt.Errorf("music albums: %w", err)
	}
	defer rows.Close()
	out := []catalog.AlbumRow{}
	for rows.Next() {
		r, err := scanAlbum(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// MusicAlbum reads one album; the caller has checked the rights.
func (s *Store) MusicAlbum(ctx context.Context, albumID id.ID) (catalog.AlbumRow, error) {
	r, err := scanAlbum(s.db.Reader().QueryRowContext(ctx, `SELECT `+albumColumns+` `+albumFrom+` WHERE i.id = ?`, albumID.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return r, catalog.ErrNotFound
	}
	return r, err
}

// RecentAlbums lists the albums an account listened to last.
func (s *Store) RecentAlbums(ctx context.Context, account id.ID, q catalog.MusicQuery) ([]catalog.AlbumRow, error) {
	args := append([]any{account.Bytes()}, rightsArgs(q)...)
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+albumColumns+` `+albumFrom+`
		JOIN (SELECT tr.root_id AS album, max(p.updated_at) AS played FROM playback_progress p
		      JOIN media_items tr ON tr.id = p.item_id AND tr.kind = 'track'
		      WHERE p.account_id = ? GROUP BY tr.root_id) rec ON rec.album = i.id
		WHERE `+albumRights+` AND `+albumOnDisk+` ORDER BY rec.played DESC, i.id LIMIT ?`, append(args, int64(q.Limit))...)
	if err != nil {
		return nil, fmt.Errorf("recent albums: %w", err)
	}
	defer rows.Close()
	out := []catalog.AlbumRow{}
	for rows.Next() {
		r, err := scanAlbum(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const trackSelect = `SELECT t.id, t.parent_id, v.id, t.title, mt.artist, mt.disc, mt.number, coalesce(an.duration_ms, 0), coalesce(an.bit_rate, 0), f.presence,
       coalesce(st.codec, ''), coalesce(st.bit_depth, 0), coalesce(st.sample_rate, 0), coalesce(st.channels, 0), coalesce(st.bit_rate, 0),
       coalesce(json_extract(f.tags, '$.replaygain_track_gain'), ''), coalesce(json_extract(f.tags, '$.replaygain_album_gain'), ''),
       ml.lufs, ml.album_lufs
FROM media_items t
JOIN music_tracks mt ON mt.item_id = t.id
JOIN editions e ON e.item_id = t.id
JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence NOT IN ('missing', 'deleted')
LEFT JOIN media_analyses an ON an.file_id = f.id
LEFT JOIN media_streams st ON st.file_id = f.id AND st.kind = 'audio'
     AND st.stream_index = (SELECT min(x.stream_index) FROM media_streams x WHERE x.file_id = f.id AND x.kind = 'audio')
LEFT JOIN music_loudness ml ON ml.file_id = f.id AND ml.size_bytes = f.size_bytes AND ml.mtime = f.mtime`

func scanTrack(sc interface{ Scan(...any) error }, extra ...any) (catalog.TrackRow, error) {
	var t catalog.TrackRow
	var itemID, album, version []byte
	var duration, fileRate, streamRate int64
	var presence, trackGain, albumGain string
	var lufs, albumLUFS sql.NullFloat64
	dst := append([]any{&itemID, &album, &version, &t.Title, &t.Artist, &t.Disc, &t.Number, &duration, &fileRate, &presence,
		&t.Codec, &t.BitDepth, &t.SampleRate, &t.Channels, &streamRate, &trackGain, &albumGain, &lufs, &albumLUFS}, extra...)
	if err := sc.Scan(dst...); err != nil {
		return t, err
	}
	var err error
	if t.ID, err = id.FromBytes(itemID); err != nil {
		return t, err
	}
	if t.AlbumID, err = id.FromBytes(album); err != nil {
		return t, err
	}
	if t.VersionID, err = id.FromBytes(version); err != nil {
		return t, err
	}
	t.Duration = time.Duration(duration) * time.Millisecond
	t.BitRate = streamRate
	if t.BitRate == 0 {
		t.BitRate = fileRate
	}
	t.Available = presence == "present"
	t.Gain = catalog.ParseReplayGain(trackGain, albumGain)
	if t.Gain == nil && lufs.Valid {
		// No tags: the loudness the server measured (music_loudness).
		var a *float64
		if albumLUFS.Valid {
			a = &albumLUFS.Float64
		}
		t.Gain = catalog.MeasuredGain(&lufs.Float64, a)
	}
	return t, nil
}

// MusicTracks returns the tracks of albums in their order; a track held in
// several formats comes once, by a file that is present and the richest.
func (s *Store) MusicTracks(ctx context.Context, albumIDs []id.ID) (map[id.ID][]catalog.TrackRow, error) {
	rows, err := s.db.Reader().QueryContext(ctx, trackSelect+`
WHERE t.kind = 'track' AND t.parent_id IN (SELECT unhex(value) FROM json_each(?))
ORDER BY t.parent_id, mt.disc, mt.number = 0, mt.number, t.sort_title, t.id, f.presence = 'present' DESC, coalesce(an.bit_rate, 0) DESC`, libsJSON(albumIDs))
	if err != nil {
		return nil, fmt.Errorf("music tracks: %w", err)
	}
	defer rows.Close()
	out := map[id.ID][]catalog.TrackRow{}
	var last id.ID
	for rows.Next() {
		t, err := scanTrack(rows)
		if err != nil {
			return nil, err
		}
		if t.ID == last {
			continue
		}
		last = t.ID
		out[t.AlbumID] = append(out[t.AlbumID], t)
	}
	return out, rows.Err()
}

// SearchTracks finds tracks by title.
func (s *Store) SearchTracks(ctx context.Context, q catalog.MusicQuery) ([]catalog.TrackHit, error) {
	clause, arg := textMatch("c.sort_title", "c.id", "music_track_trigrams", "item_id", q.Text)
	args := append(rightsArgs(q), arg, int64(q.Limit), int64(q.Limit))
	// A common text (« love » in a large collection): the tracks are read in
	// title order, and the first page found stops the reading.
	from := "media_items c"
	if trigrams(q.Text) {
		var n int
		if err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM music_track_trigrams WHERE music_track_trigrams MATCH ? LIMIT ?)`,
			arg, commonTitle).Scan(&n); err != nil {
			return nil, fmt.Errorf("search tracks: %w", err)
		}
		if n >= commonTitle {
			from = "media_items c INDEXED BY media_items_track_title"
		}
	}
	// The hits are chosen first on narrow rows (rights, title, a file on disk),
	// then only those get their files, streams and loudness (audit V1, 13.1).
	// The album's title comes with each track, by the join (it was one more read per hit).
	rows, err := s.db.Reader().QueryContext(ctx, strings.Replace(strings.Replace(trackSelect, "SELECT t.id,", "SELECT DISTINCT t.id,", 1),
		"\nFROM media_items t", ", i.title\nFROM media_items t", 1)+`
JOIN media_items i ON i.id = t.parent_id
WHERE t.id IN (SELECT c.id FROM `+from+` JOIN media_items i ON i.id = c.parent_id
    WHERE `+albumRights+` AND c.kind = 'track' AND `+clause+`
      AND EXISTS (SELECT 1 FROM editions e JOIN media_versions v ON v.edition_id = e.id JOIN media_files f ON f.version_id = v.id
                  WHERE e.item_id = c.id AND f.presence NOT IN ('missing', 'deleted'))
    ORDER BY c.sort_title, c.id LIMIT ?)
GROUP BY t.id ORDER BY t.sort_title, t.id LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("search tracks: %w", err)
	}
	defer rows.Close()
	out := []catalog.TrackHit{}
	for rows.Next() {
		var album string
		t, err := scanTrack(rows, &album)
		if err != nil {
			return nil, err
		}
		out = append(out, catalog.TrackHit{Track: t, AlbumTitle: album})
	}
	return out, rows.Err()
}

func (s *Store) artistsWhere(q catalog.MusicQuery) (string, []any) {
	where := albumRights + ` AND ` + albumOnDisk
	args := rightsArgs(q)
	if q.Text != "" {
		clause, arg := textMatch("a.sort_name", "a.id", "music_artist_trigrams", "artist_id", q.Text)
		where += ` AND ` + clause
		args = append(args, arg)
	}
	return where, args
}

const artistSelect = `SELECT a.id, a.name, count(*) AS albums, (SELECT i2.id FROM media_items i2 JOIN music_albums m2 ON m2.item_id = i2.id
        WHERE m2.artist_id = a.id ORDER BY i2.year IS NULL, i2.year DESC LIMIT 1) ` + albumFrom

func scanArtist(sc interface{ Scan(...any) error }) (catalog.ArtistRow, error) {
	var a catalog.ArtistRow
	var aid, cover []byte
	if err := sc.Scan(&aid, &a.Name, &a.Albums, &cover); err != nil {
		return a, err
	}
	var err error
	if a.ID, err = id.FromBytes(aid); err != nil {
		return a, err
	}
	if len(cover) > 0 {
		c, err := id.FromBytes(cover)
		if err != nil {
			return a, err
		}
		a.Cover = &c
	}
	return a, nil
}

// MusicArtists returns a page of artists having a visible album.
func (s *Store) MusicArtists(ctx context.Context, q catalog.MusicQuery) ([]catalog.ArtistRow, int, error) {
	where, args := s.artistsWhere(q)
	var total int
	if !q.NoTotal {
		if err := s.db.Reader().QueryRowContext(ctx, `SELECT count(DISTINCT a.id) `+albumFrom+` WHERE `+where, args...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("music artists: %w", err)
		}
	}
	rows, err := s.db.Reader().QueryContext(ctx, artistSelect+` WHERE `+where+` GROUP BY a.id ORDER BY a.sort_name, a.id LIMIT ? OFFSET ?`,
		append(args, int64(q.Limit), int64(q.Offset))...)
	if err != nil {
		return nil, 0, fmt.Errorf("music artists: %w", err)
	}
	defer rows.Close()
	out := []catalog.ArtistRow{}
	for rows.Next() {
		a, err := scanArtist(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// MusicArtistVisible reads an artist if one of their albums is visible.
func (s *Store) MusicArtistVisible(ctx context.Context, q catalog.MusicQuery, artistID id.ID) (catalog.ArtistRow, error) {
	where, args := s.artistsWhere(q)
	a, err := scanArtist(s.db.Reader().QueryRowContext(ctx, artistSelect+` WHERE `+where+` AND a.id = ? GROUP BY a.id`, append(args, artistID.Bytes())...))
	if errors.Is(err, sql.ErrNoRows) {
		return a, catalog.ErrNotFound
	}
	return a, err
}

// TrackFile finds where a track's present file lies, and its album.
func (s *Store) TrackFile(ctx context.Context, trackID id.ID) (catalog.TrackFile, error) {
	var f catalog.TrackFile
	var album []byte
	err := s.db.Reader().QueryRowContext(ctx, `SELECT t.parent_id, src.root_path, f.rel_path
FROM media_items t JOIN music_tracks mt ON mt.item_id = t.id
JOIN editions e ON e.item_id = t.id JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence = 'present'
JOIN library_sources src ON src.id = f.source_id
WHERE t.id = ? AND t.kind = 'track' LIMIT 1`, trackID.Bytes()).Scan(&album, &f.Root, &f.RelPath)
	if errors.Is(err, sql.ErrNoRows) {
		return f, catalog.ErrNotFound
	}
	if err != nil {
		return f, err
	}
	f.AlbumID, err = id.FromBytes(album)
	return f, err
}

// AlbumCoverSource finds a present file of an album and its attached picture.
func (s *Store) AlbumCoverSource(ctx context.Context, albumID id.ID) (catalog.CoverSource, error) {
	var c catalog.CoverSource
	var fileID []byte
	err := s.db.Reader().QueryRowContext(ctx, `SELECT f.id, src.root_path, f.rel_path, f.size_bytes, f.mtime
FROM media_items t JOIN music_tracks mt ON mt.item_id = t.id
JOIN editions e ON e.item_id = t.id JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence = 'present'
JOIN library_sources src ON src.id = f.source_id
WHERE t.parent_id = ? ORDER BY mt.disc, mt.number, t.sort_title LIMIT 1`, albumID.Bytes()).Scan(&fileID, &c.Root, &c.RelPath, &c.Size, &c.MTime)
	if errors.Is(err, sql.ErrNoRows) {
		return c, catalog.ErrNotFound
	}
	if err != nil {
		return c, err
	}
	var stream sql.NullInt64
	err = s.db.Reader().QueryRowContext(ctx, `SELECT min(stream_index) FROM media_streams WHERE file_id = ? AND kind = 'attachment'`, fileID).Scan(&stream)
	if err != nil {
		return c, err
	}
	if stream.Valid {
		n := int(stream.Int64)
		c.Stream = &n
	}
	return c, nil
}
