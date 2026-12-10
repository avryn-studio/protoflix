package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

var _ catalog.LoudnessStore = (*Store)(nil)

// LoudnessToMeasure lists present music files of online sources, analysed,
// without a ReplayGain track tag and without a measure of their current
// content: albums together, so an album's gain comes soon.
func (s *Store) LoudnessToMeasure(ctx context.Context, limit int) ([]catalog.LoudnessCandidate, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT DISTINCT f.id, t.parent_id, src.root_path, f.rel_path, f.size_bytes, f.mtime
FROM media_items t
JOIN music_tracks mt ON mt.item_id = t.id
JOIN editions e ON e.item_id = t.id
JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence = 'present' AND f.analysis_version > 0
JOIN library_sources src ON src.id = f.source_id AND src.state = 'online'
LEFT JOIN music_loudness ml ON ml.file_id = f.id
WHERE t.kind = 'track'
  AND coalesce(json_extract(f.tags, '$.replaygain_track_gain'), '') = ''
  AND EXISTS (SELECT 1 FROM media_streams st WHERE st.file_id = f.id AND st.kind = 'audio')
  AND (ml.file_id IS NULL OR ml.size_bytes <> f.size_bytes OR ml.mtime <> f.mtime)
ORDER BY t.parent_id, f.id
LIMIT ?`, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("loudness to measure: %w", err)
	}
	defer rows.Close()
	var out []catalog.LoudnessCandidate
	for rows.Next() {
		var c catalog.LoudnessCandidate
		var fileID, album []byte
		if err := rows.Scan(&fileID, &album, &c.Root, &c.RelPath, &c.Size, &c.MTime); err != nil {
			return nil, err
		}
		if c.FileID, err = id.FromBytes(fileID); err != nil {
			return nil, err
		}
		if c.AlbumID, err = id.FromBytes(album); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveLoudness stores a measure, unless the file changed since it was listed.
func (s *Store) SaveLoudness(ctx context.Context, c catalog.LoudnessCandidate, m catalog.LoudnessMeasure, at time.Time) (bool, error) {
	var failure any
	if m.Failure != "" {
		f := m.Failure
		if len(f) > 500 {
			f = f[:500]
		}
		failure = f
	}
	saved := false
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM media_files WHERE id = ? AND presence = 'present' AND size_bytes = ? AND mtime = ?`,
			c.FileID.Bytes(), c.Size, c.MTime).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		// album_lufs is cleared: the album's average changes with this track.
		if _, err := tx.ExecContext(ctx, `INSERT INTO music_loudness (file_id, size_bytes, mtime, lufs, peak_db, album_lufs, failure, measured_at)
VALUES (?, ?, ?, ?, ?, NULL, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET size_bytes = excluded.size_bytes, mtime = excluded.mtime, lufs = excluded.lufs,
  peak_db = excluded.peak_db, album_lufs = NULL, failure = excluded.failure, measured_at = excluded.measured_at`,
			c.FileID.Bytes(), c.Size, c.MTime, nullFloat(m.LUFS), nullFloat(m.PeakDB), failure, at.UnixMilli()); err != nil {
			return err
		}
		saved = true
		return nil
	})
	return saved, err
}

// RefreshAlbumLoudness averages the album's measured tracks once none of its
// present tracks is left to measure (a tagged track counts as done), and sets
// the result on each of them.
func (s *Store) RefreshAlbumLoudness(ctx context.Context, albumID id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT f.id, ml.lufs, coalesce(an.duration_ms, 0),
       coalesce(json_extract(f.tags, '$.replaygain_track_gain'), '') <> '',
       ml.file_id IS NOT NULL AND ml.size_bytes = f.size_bytes AND ml.mtime = f.mtime
FROM media_items t
JOIN music_tracks mt ON mt.item_id = t.id
JOIN editions e ON e.item_id = t.id
JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence = 'present'
LEFT JOIN media_analyses an ON an.file_id = f.id
LEFT JOIN music_loudness ml ON ml.file_id = f.id
WHERE t.parent_id = ? AND t.kind = 'track'`, albumID.Bytes())
		if err != nil {
			return err
		}
		var files [][]byte
		var lufs, seconds []float64
		complete := true
		for rows.Next() {
			var fileID []byte
			var l sql.NullFloat64
			var ms int64
			var tagged, measured bool
			if err := rows.Scan(&fileID, &l, &ms, &tagged, &measured); err != nil {
				rows.Close()
				return err
			}
			switch {
			case tagged:
			case !measured:
				complete = false
			default:
				files = append(files, fileID)
				if l.Valid {
					lufs, seconds = append(lufs, l.Float64), append(seconds, float64(ms)/1000)
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		var album any
		if a, ok := catalog.AlbumLoudness(lufs, seconds); ok && complete {
			album = a
		}
		for _, f := range files {
			if _, err := tx.ExecContext(ctx, `UPDATE music_loudness SET album_lufs = ? WHERE file_id = ?`, album, f); err != nil {
				return err
			}
		}
		return nil
	})
}

func nullFloat(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}
