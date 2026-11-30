package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"protoflix/server/internal/platform/id"
)

// CarryProgress gives a copy what its accounts had watched of the title
// they copied: a film, or the episodes of a series by their season and
// number. Each account's latest position wins; what was watched to the end
// joins the history once. found is false while the copy's files are not in
// the catalogue yet (the scan runs after the copy). paths are the copy's
// files, relative to the library's folder: only they are waited for, and
// only their works are given the progress (the folder may hold others).
func (s *Store) CarryProgress(ctx context.Context, linkID, remoteItem, libraryID id.ID, paths []string) (moved int64, found bool, err error) {
	db := s.db.Reader()
	// What was watched here: the received title the copy was made of.
	var local []byte
	err = db.QueryRowContext(ctx, `SELECT local_id FROM federation_ids WHERE link_id = ? AND kind = 'item' AND remote_id = ?`,
		linkID.Bytes(), remoteItem.Bytes()).Scan(&local)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, true, nil // nothing received under that id any more
	}
	if err != nil {
		return 0, false, err
	}
	var root []byte
	if err := db.QueryRowContext(ctx, `SELECT root_id FROM media_items WHERE id = ?`, local).Scan(&root); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, true, nil
		}
		return 0, false, err
	}
	// What the copy became: the works of its files, once all are there.
	clean := make([]string, 0, len(paths))
	for _, p := range paths {
		clean = append(clean, strings.Trim(strings.ReplaceAll(p, `\`, "/"), "/"))
	}
	list, _ := json.Marshal(clean)
	var have int
	if err := db.QueryRowContext(ctx, `SELECT count(DISTINCT f.rel_path) FROM media_files f
JOIN library_sources src ON src.id = f.source_id AND src.library_id = ?
JOIN media_versions v ON v.id = f.version_id JOIN editions e ON e.id = v.edition_id
WHERE replace(f.rel_path, '\', '/') IN (SELECT value FROM json_each(?))`, libraryID.Bytes(), string(list)).Scan(&have); err != nil {
		return 0, false, err
	}
	if have < len(clean) {
		return 0, false, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT i.id, i.kind, coalesce(p.index_number, 0), coalesce(i.index_number, 0)
FROM media_files f JOIN library_sources src ON src.id = f.source_id AND src.library_id = ?
JOIN media_versions v ON v.id = f.version_id JOIN editions e ON e.id = v.edition_id JOIN media_items i ON i.id = e.item_id
LEFT JOIN media_items p ON p.id = i.parent_id
WHERE replace(f.rel_path, '\', '/') IN (SELECT value FROM json_each(?)) AND i.kind IN ('movie', 'episode')`, libraryID.Bytes(), string(list))
	if err != nil {
		return 0, false, err
	}
	type key struct{ season, episode int64 }
	newEp := map[key][]byte{}
	var newMovie []byte
	for rows.Next() {
		var it []byte
		var kind string
		var se, ep int64
		if err := rows.Scan(&it, &kind, &se, &ep); err != nil {
			rows.Close()
			return 0, false, err
		}
		if kind == "movie" {
			newMovie = it
		} else {
			newEp[key{se, ep}] = it
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, false, err
	}
	if newMovie == nil && len(newEp) == 0 {
		return 0, false, nil
	}
	pairs := [][2][]byte{}
	if newMovie != nil {
		pairs = append(pairs, [2][]byte{root, newMovie})
	}
	if len(newEp) > 0 {
		erows, err := db.QueryContext(ctx, `SELECT ep.id, coalesce(p.index_number, 0), coalesce(ep.index_number, 0)
FROM media_items ep LEFT JOIN media_items p ON p.id = ep.parent_id WHERE ep.root_id = ? AND ep.kind = 'episode'`, root)
		if err != nil {
			return 0, false, err
		}
		for erows.Next() {
			var it []byte
			var se, ep int64
			if err := erows.Scan(&it, &se, &ep); err != nil {
				erows.Close()
				return 0, false, err
			}
			if n, ok := newEp[key{se, ep}]; ok {
				pairs = append(pairs, [2][]byte{it, n})
			}
		}
		erows.Close()
		if err := erows.Err(); err != nil {
			return 0, false, err
		}
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, p := range pairs {
			res, err := tx.ExecContext(ctx, `INSERT INTO playback_progress (account_id, item_id, position_ms, duration_ms, completed, client_event_at, updated_at)
SELECT account_id, ?2, position_ms, duration_ms, completed, client_event_at, updated_at FROM playback_progress WHERE item_id = ?1
ON CONFLICT (account_id, item_id) DO UPDATE SET position_ms = excluded.position_ms, duration_ms = excluded.duration_ms,
    completed = excluded.completed, client_event_at = excluded.client_event_at, updated_at = excluded.updated_at
WHERE excluded.client_event_at > playback_progress.client_event_at`, p[0], p[1])
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			moved += n
			hist, err := tx.QueryContext(ctx, `SELECT account_id, max(watched_at) FROM watch_history h WHERE item_id = ?1
  AND NOT EXISTS (SELECT 1 FROM watch_history o WHERE o.item_id = ?2 AND o.account_id = h.account_id) GROUP BY account_id`, p[0], p[1])
			if err != nil {
				return err
			}
			var adds [][2]any
			for hist.Next() {
				var acc []byte
				var at int64
				if err := hist.Scan(&acc, &at); err != nil {
					hist.Close()
					return err
				}
				adds = append(adds, [2]any{acc, at})
			}
			hist.Close()
			for _, a := range adds {
				if _, err := tx.ExecContext(ctx, `INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, ?)`,
					id.New().Bytes(), a[0], p[1], a[1]); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return moved, true, err
}
