package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

var _ catalog.RadioStore = (*Store)(nil)

// radioSelect is a track with its album, for the player (ADR 0057).
const radioSelect = trackSelect + `
JOIN media_items i ON i.id = t.parent_id
JOIN music_albums m ON m.item_id = i.id
JOIN music_artists a ON a.id = m.artist_id`

const radioColumns = `i.title, a.name, a.match_key, i.genres, i.year, coalesce(json_extract(f.tags, '$.youtube'), '')`

func scanRadio(sc interface{ Scan(...any) error }) (catalog.RadioTrack, error) {
	var r catalog.RadioTrack
	var genres string
	var year sql.NullInt64
	t, err := scanTrack(sc, &r.AlbumTitle, &r.AlbumArtist, &r.ArtistKey, &genres, &year, &r.Video)
	if err != nil {
		return r, err
	}
	r.Track = t
	_ = json.Unmarshal([]byte(genres), &r.Genres)
	if year.Valid {
		y := int(year.Int64)
		r.Year = &y
	}
	return r, nil
}

// withRadioColumns puts the album's columns after the track's.
func withRadioColumns(q string) string {
	return strings.Replace(q, "FROM media_items t", ", "+radioColumns+"\nFROM media_items t", 1)
}

func jsonStrings(v []string) string {
	if v == nil {
		v = []string{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (s *Store) radioRows(ctx context.Context, q string, args ...any) ([]catalog.RadioTrack, error) {
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.RadioTrack
	seen := map[id.ID]bool{}
	for rows.Next() {
		r, err := scanRadio(rows)
		if err != nil {
			return nil, err
		}
		if seen[r.Track.ID] { // held in several formats
			continue
		}
		seen[r.Track.ID] = true
		out = append(out, r)
	}
	return out, rows.Err()
}

// RadioTracks draws present tracks of some artists (the album's, or the
// track's own) or genres, at random.
func (s *Store) RadioTracks(ctx context.Context, q catalog.MusicQuery, r catalog.RadioQuery) ([]catalog.RadioTrack, error) {
	keys := make([]string, 0, len(r.Artists))
	names := make([]string, 0, len(r.Artists))
	for _, a := range r.Artists {
		keys = append(keys, catalog.ArtistKey(a))
		names = append(names, strings.ToLower(strings.TrimSpace(a)))
	}
	genres := make([]string, 0, len(r.Genres))
	for _, g := range r.Genres {
		genres = append(genres, strings.ToLower(strings.TrimSpace(g)))
	}
	args := append(rightsArgs(q), jsonStrings(keys), jsonStrings(names), jsonStrings(genres), int64(r.Limit))
	out, err := s.radioRows(ctx, withRadioColumns(radioSelect)+`
WHERE `+albumRights+` AND t.kind = 'track' AND f.presence = 'present' AND (
      a.match_key IN (SELECT value FROM json_each(?))
   OR lower(trim(mt.artist)) IN (SELECT value FROM json_each(?))
   OR EXISTS (SELECT 1 FROM json_each(i.genres) g WHERE lower(g.value) IN (SELECT value FROM json_each(?))))
ORDER BY random() LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("radio tracks: %w", err)
	}
	return out, nil
}

// RadioTracksByID reads tracks within q's rights.
func (s *Store) RadioTracksByID(ctx context.Context, q catalog.MusicQuery, ids []id.ID) (map[id.ID]catalog.RadioTrack, error) {
	out := map[id.ID]catalog.RadioTrack{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.radioRows(ctx, withRadioColumns(radioSelect)+`
WHERE `+albumRights+` AND t.kind = 'track' AND t.id IN (SELECT unhex(value) FROM json_each(?))
ORDER BY t.id, f.presence = 'present' DESC, coalesce(an.bit_rate, 0) DESC`, append(rightsArgs(q), libsJSON(ids))...)
	if err != nil {
		return nil, fmt.Errorf("radio tracks by id: %w", err)
	}
	for _, r := range rows {
		out[r.Track.ID] = r
	}
	return out, nil
}

// TracksOfVideos finds the songs of YouTube already in q's libraries: by the
// video's tag, else the same artist (the track's or the album's) and title,
// within 5 s of length, accents and case aside. Two reads whatever the
// number of songs.
func (s *Store) TracksOfVideos(ctx context.Context, q catalog.MusicQuery, refs []catalog.SongRef) (map[int]catalog.RadioTrack, error) {
	out := map[int]catalog.RadioTrack{}
	var videos, titles []string
	for _, r := range refs {
		if r.Video != "" {
			videos = append(videos, r.Video)
		}
		if t := catalog.SortKey(r.Title); t != "" {
			titles = append(titles, t)
		}
	}
	byVideo := map[string]catalog.RadioTrack{}
	if len(videos) > 0 {
		rows, err := s.radioRows(ctx, withRadioColumns(radioSelect)+`
WHERE `+albumRights+` AND t.kind = 'track' AND f.presence = 'present'
  AND json_extract(f.tags, '$.youtube') IN (SELECT value FROM json_each(?))`, append(rightsArgs(q), jsonStrings(videos))...)
		if err != nil {
			return nil, fmt.Errorf("tracks of videos: %w", err)
		}
		for _, r := range rows {
			byVideo[r.Video] = r
		}
	}
	var named []catalog.RadioTrack
	if len(titles) > 0 {
		rows, err := s.radioRows(ctx, withRadioColumns(radioSelect)+`
WHERE `+albumRights+` AND t.kind = 'track' AND f.presence = 'present'
  AND t.sort_title IN (SELECT value FROM json_each(?))`, append(rightsArgs(q), jsonStrings(titles))...)
		if err != nil {
			return nil, fmt.Errorf("tracks of titles: %w", err)
		}
		named = rows
	}
	for i, r := range refs {
		if t, ok := byVideo[r.Video]; ok && r.Video != "" {
			out[i] = t
			continue
		}
		title, artist := catalog.SortKey(r.Title), catalog.ArtistKey(r.Artist)
		best, bestGap := -1, int64(1<<62)
		for j, t := range named {
			if catalog.SortKey(t.Track.Title) != title || title == "" {
				continue
			}
			if catalog.ArtistKey(t.Track.Artist) != artist && t.ArtistKey != artist {
				continue
			}
			gap := t.Track.Duration.Milliseconds() - r.Ms
			if gap < 0 {
				gap = -gap
			}
			if r.Ms > 0 && t.Track.Duration > 0 && gap > 5000 {
				continue // a live of the same name is another song
			}
			if gap < bestGap {
				best, bestGap = j, gap
			}
		}
		if best >= 0 {
			out[i] = named[best]
		}
	}
	return out, nil
}

// TrackPlays lists an account's track sessions before a time, the latest first.
func (s *Store) TrackPlays(ctx context.Context, account id.ID, before time.Time, limit int) ([]catalog.TrackPlay, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT s.item_id, mt.artist, a.name, s.started_at, s.position_ms, s.completed
FROM playback_sessions s
JOIN media_items t ON t.id = s.item_id AND t.kind = 'track'
JOIN music_tracks mt ON mt.item_id = t.id
JOIN music_albums m ON m.item_id = t.parent_id
JOIN music_artists a ON a.id = m.artist_id
WHERE s.account_id = ? AND s.started_at < ?
ORDER BY s.started_at DESC LIMIT ?`, account.Bytes(), before.UnixMilli(), int64(limit))
	if err != nil {
		return nil, fmt.Errorf("track plays: %w", err)
	}
	defer rows.Close()
	var out []catalog.TrackPlay
	for rows.Next() {
		var p catalog.TrackPlay
		var item []byte
		var at int64
		var done int
		if err := rows.Scan(&item, &p.Artist, &p.AlbumArt, &at, &p.PlayedMs, &done); err != nil {
			return nil, err
		}
		if p.TrackID, err = id.FromBytes(item); err != nil {
			return nil, err
		}
		p.At, p.Completed = time.UnixMilli(at).UTC(), done == 1
		out = append(out, p)
	}
	return out, rows.Err()
}
