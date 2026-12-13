package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

var _ catalog.LocalArtworkStore = (*Store)(nil)

// LocalArtworkWorks returns the present files of a library's films and
// episodes, with their season.
func (s *Store) LocalArtworkWorks(ctx context.Context, libraryID id.ID) ([]catalog.LocalWork, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT f.source_id, ls.root_path, f.rel_path, i.id, i.kind, i.root_id, i.parent_id, COALESCE(i.index_number, 0), COALESCE(p.index_number, 0)
FROM media_files f
JOIN library_sources ls ON ls.id = f.source_id
JOIN media_versions v ON v.id = f.version_id
JOIN editions e ON e.id = v.edition_id
JOIN media_items i ON i.id = e.item_id
LEFT JOIN media_items p ON p.id = i.parent_id
WHERE ls.library_id = ? AND f.presence = 'present' AND i.kind IN ('movie', 'episode')
ORDER BY f.rel_path`, libraryID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.LocalWork
	for rows.Next() {
		var w catalog.LocalWork
		var sid, iid, rid, pid []byte
		var kind string
		if err := rows.Scan(&sid, &w.Root, &w.RelPath, &iid, &kind, &rid, &pid, &w.Index, &w.SeasonIndex); err != nil {
			return nil, err
		}
		w.Kind = catalog.Kind(kind)
		if w.SourceID, err = id.FromBytes(sid); err != nil {
			return nil, err
		}
		if w.ItemID, err = id.FromBytes(iid); err != nil {
			return nil, err
		}
		if w.RootID, err = id.FromBytes(rid); err != nil {
			return nil, err
		}
		if pid != nil {
			if w.ParentID, err = id.FromBytes(pid); err != nil {
				return nil, err
			}
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// ReplaceLocalArtwork makes art the images found in the library: one still
// there keeps its id, a changed file gets a new one, a gone one leaves, unless
// its folder did not answer. It
// returns how many changed.
func (s *Store) ReplaceLocalArtwork(ctx context.Context, libraryID id.ID, art []catalog.LocalArtwork, unread func(source, path string) bool, now time.Time) (int, error) {
	changed := 0
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		type key struct{ item, kind, source string }
		type row struct {
			id   []byte
			path string
		}
		have := map[key]row{}
		rows, err := tx.QueryContext(ctx, `
SELECT a.id, a.item_id, a.kind, a.source, a.remote_path FROM artwork_assets a JOIN media_items i ON i.id = a.item_id
WHERE i.library_id = ? AND a.source LIKE 'local:%'`, libraryID.Bytes())
		if err != nil {
			return err
		}
		for rows.Next() {
			var r row
			var iid []byte
			var kind, source string
			if err := rows.Scan(&r.id, &iid, &kind, &source, &r.path); err != nil {
				rows.Close()
				return err
			}
			have[key{string(iid), kind, source}] = r
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range art {
			k := key{string(a.ItemID.Bytes()), a.Kind, a.Source}
			r, ok := have[k]
			delete(have, k)
			if ok && r.path == a.Path {
				continue
			}
			changed++
			// Another file is another URL: clients keep an image for good.
			if _, err := tx.ExecContext(ctx, `
INSERT INTO artwork_assets (id, item_id, kind, source, remote_path, created_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (item_id, kind, source) DO UPDATE SET id = excluded.id, remote_path = excluded.remote_path,
    dominant_color = '', focus_x = NULL, analyzed_at = NULL`,
				id.New().Bytes(), a.ItemID.Bytes(), a.Kind, a.Source, a.Path, now.UnixMilli()); err != nil {
				return err
			}
		}
		for k, r := range have {
			if unread(k.source, r.path) {
				continue
			}
			changed++
			if _, err := tx.ExecContext(ctx, `DELETE FROM artwork_assets WHERE id = ?`, r.id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return changed, nil
}

// SourceRoot returns the folder of a source.
func (s *Store) SourceRoot(ctx context.Context, sourceID id.ID) (string, error) {
	var root string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT root_path FROM library_sources WHERE id = ?`, sourceID.Bytes()).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return "", catalog.ErrNotFound
	}
	return root, err
}
