package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// RetitleFromFileNames reads again the titles that films took from their file
// name before naming learnt dashes and capitals (revue V1, 2.9):
// "interstellar-4k-hdr10" becomes "Interstellar". Only a name without
// spaces made of dashes, or one all in small letters, is read again; a title
// from an NFO, a provider or a correction is left as it is, as it wins over
// the file name anyway. A film read again without provider ids is asked for
// again, under its new title. It returns how many titles changed; run at
// start, it finds nothing to do the second time.
func (s *Store) RetitleFromFileNames(ctx context.Context, now time.Time) (int, error) {
	// Once: it read every film's file at each start, whatever there was left to do (audit V1, 13.3).
	const key = "catalog.retitle_version"
	if row, err := s.q.GetSetting(ctx, s.db.Reader(), key); err == nil && row.Value == strconv.Itoa(retitleVersion) {
		return 0, nil
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	n, err := s.retitle(ctx, now)
	if err != nil {
		return n, err
	}
	return n, s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: key, Value: strconv.Itoa(retitleVersion), UpdatedAt: now.UnixMilli()})
	})
}

// retitleVersion changes when the reading of file names learns something the titles kept must follow.
// 2: characters written as a web page does (« L&#039;inspecteur »), and « le film » aside.
const retitleVersion = 2

func (s *Store) retitle(ctx context.Context, now time.Time) (int, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT mv.item_id, mv.value, f.rel_path
FROM metadata_values mv
JOIN media_items i ON i.id = mv.item_id AND i.parent_id IS NULL AND i.kind = 'movie'
JOIN editions e ON e.item_id = i.id JOIN media_versions v ON v.edition_id = e.id JOIN media_files f ON f.version_id = v.id
WHERE mv.field = 'title' AND mv.source = 'filename' AND f.presence NOT IN ('missing', 'deleted')
ORDER BY mv.item_id, f.rel_path`)
	if err != nil {
		return 0, err
	}
	type change struct {
		item  []byte
		title string
	}
	var changes []change
	var last []byte
	for rows.Next() {
		var item []byte
		var raw, rel string
		if err := rows.Scan(&item, &raw, &rel); err != nil {
			rows.Close()
			return 0, err
		}
		if last != nil && string(item) == string(last) {
			continue // one file per film: the first, in path order
		}
		last = item
		var old string
		if json.Unmarshal([]byte(raw), &old) != nil || old == "" {
			continue
		}
		parsed := naming.ParseMovie(rel).Title
		base := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
		dir := path.Base(path.Dir(rel))
		var title string
		switch {
		case naming.Unescape(old) != old:
			title = naming.Shown(parsed)
		// Dashes alone, the old reading kept the whole name of the file or its folder.
		case !strings.Contains(old, " ") && strings.Count(old, "-") >= 2 && (old == base || old == dir):
			title = naming.Shown(parsed)
		// All in small letters, read the same way: only its capital is new.
		case strings.ToLower(old) == old && parsed == old:
			title = naming.Shown(old)
		}
		if title != "" && title != old {
			changes = append(changes, change{item, title})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	ms := now.UnixMilli()
	// What nothing was found for is asked again now, not in a month: the search learnt too.
	if err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE media_items SET provider_checked_at = NULL
WHERE parent_id IS NULL AND kind = 'movie' AND match_state IN ('unmatched', 'pending_review')`)
		return err
	}); err != nil {
		return 0, err
	}
	for _, c := range changes {
		v, _ := json.Marshal(c.title)
		err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `UPDATE metadata_values SET value = ?, collected_at = ? WHERE item_id = ? AND field = 'title' AND source = 'filename'`,
				string(v), ms, c.item); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE media_items SET provider_checked_at = NULL
WHERE id = ? AND NOT EXISTS (SELECT 1 FROM external_ids x WHERE x.item_id = media_items.id)`, c.item); err != nil {
				return err
			}
			return s.resolve(ctx, tx, c.item, c.title, ms)
		})
		if err != nil {
			return 0, err
		}
	}
	return len(changes), nil
}
