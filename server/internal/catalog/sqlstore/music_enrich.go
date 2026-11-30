package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

var _ catalog.EnrichStore = (*Store)(nil)

// AlbumsToEnrich lists the albums never asked, or not found and asked long ago.
func (s *Store) AlbumsToEnrich(ctx context.Context, libraryID id.ID, before time.Time, limit int) ([]catalog.EnrichRef, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT i.id, i.title, ar.name, al.musicbrainz_id, i.year, al.compilation,
       (SELECT count(*) FROM media_items t WHERE t.parent_id = i.id)
FROM media_items i
JOIN music_albums al ON al.item_id = i.id
JOIN music_artists ar ON ar.id = al.artist_id
LEFT JOIN music_enrichment e ON e.album_id = i.id
WHERE i.library_id = ? AND (e.album_id IS NULL OR (e.release_id = '' AND e.group_id = '' AND e.checked_at < ?))
ORDER BY i.added_at DESC, i.id LIMIT ?`, libraryID.Bytes(), before.UnixMilli(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.EnrichRef{}
	for rows.Next() {
		var r catalog.EnrichRef
		var aid []byte
		var year sql.NullInt64
		var compilation int
		if err := rows.Scan(&aid, &r.Title, &r.Artist, &r.MBRelease, &year, &compilation, &r.Tracks); err != nil {
			return nil, err
		}
		if r.AlbumID, err = id.FromBytes(aid); err != nil {
			return nil, err
		}
		if year.Valid {
			y := int(year.Int64)
			r.Year = &y
		}
		r.Compilation = compilation == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordEnrichment says that an album was asked about, and what came of it.
func (s *Store) RecordEnrichment(ctx context.Context, albumID id.ID, release, group string, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO music_enrichment (album_id, release_id, group_id, checked_at) VALUES (?, ?, ?, ?)
ON CONFLICT (album_id) DO UPDATE SET release_id = excluded.release_id, group_id = excluded.group_id, checked_at = excluded.checked_at`,
			albumID.Bytes(), release, group, now.UnixMilli())
		return err
	})
}
