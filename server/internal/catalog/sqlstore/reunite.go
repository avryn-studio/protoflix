package sqlstore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// Reunite puts a film or a series into the one of its library that already has
// this provider id, and returns the one to go on with: files may name the same
// work otherwise ("Lost Les Disparus" next to "Lost", "L'Odyssée" next to "The
// Odyssey"). Seasons, episodes, files, resume positions, history and lists
// follow; two copies of a film or an episode become its versions. What an
// administrator corrected by hand is left apart, and so are two films whose
// lengths say they are not the same.
func (s *Store) Reunite(ctx context.Context, itemID id.ID, provider, externalID string, now time.Time) (id.ID, error) {
	keep := itemID
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		from := itemID.Bytes()
		it, err := s.q.GetItem(ctx, tx, from)
		if err != nil {
			return wrap("reunite", err)
		}
		if it.Kind != string(catalog.Series) && it.Kind != string(catalog.Movie) {
			return nil
		}
		row, err := s.q.FindItemByExternalID(ctx, tx, dbgen.FindItemByExternalIDParams{LibraryID: it.LibraryID, Provider: provider, ExternalID: externalID})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return wrap("reunite", err)
		}
		if row.Kind != it.Kind || bytes.Equal(row.ID, from) {
			return nil
		}
		var corrected int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM metadata_values v JOIN media_items i ON i.id = v.item_id
WHERE i.root_id = ? AND v.is_locked = 1`, from).Scan(&corrected); err != nil {
			return wrap("reunite", err)
		}
		if corrected > 0 {
			return nil
		}
		if it.Kind == string(catalog.Movie) {
			a, err := filmLength(ctx, tx, from)
			if err != nil {
				return wrap("reunite", err)
			}
			b, err := filmLength(ctx, tx, row.ID)
			if err != nil {
				return wrap("reunite", err)
			}
			if a > 0 && b > 0 && 4*max(a, b) > 5*min(a, b) {
				return nil
			}
		}
		if err := mergeItem(ctx, tx, from, row.ID, row.ID, now.UnixMilli()); err != nil {
			return wrap("reunite", err)
		}
		keep, err = id.FromBytes(row.ID)
		return err
	})
	return keep, err
}

// filmLength is how long the longest file of a film lasts, 0 before its analysis.
func filmLength(ctx context.Context, tx *sql.Tx, item []byte) (int64, error) {
	var ms int64
	err := tx.QueryRowContext(ctx, `SELECT coalesce(max(a.duration_ms), 0) FROM editions e JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id JOIN media_analyses a ON a.file_id = f.id WHERE e.item_id = ?`, item).Scan(&ms)
	return ms, err
}

// mergeItem moves everything an item holds to another of the same kind, then
// removes it. Children meet by their number; those the other lacks move whole.
func mergeItem(ctx context.Context, tx *sql.Tx, from, to, root []byte, now int64) error {
	type child struct{ id, twin []byte }
	rows, err := tx.QueryContext(ctx, `SELECT c.id, t.id FROM media_items c
LEFT JOIN media_items t ON t.parent_id = ? AND t.index_number = c.index_number WHERE c.parent_id = ?`, to, from)
	if err != nil {
		return err
	}
	var children []child
	for rows.Next() {
		var c child
		if err := rows.Scan(&c.id, &c.twin); err != nil {
			rows.Close()
			return err
		}
		children = append(children, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range children {
		if c.twin != nil {
			if err := mergeItem(ctx, tx, c.id, c.twin, root, now); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE media_items SET root_id = ? WHERE parent_id = ?`, root, c.id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE media_items SET root_id = ?, parent_id = ?, updated_at = ? WHERE id = ?`, root, to, now, c.id); err != nil {
			return err
		}
	}
	for _, q := range []string{
		// The files: an edition of the same name takes them, else it moves whole.
		`UPDATE media_versions SET edition_id = (SELECT t.id FROM editions t JOIN editions f ON f.label = t.label
WHERE f.id = media_versions.edition_id AND t.item_id = ?2)
WHERE edition_id IN (SELECT f.id FROM editions f JOIN editions t ON t.label = f.label AND t.item_id = ?2 WHERE f.item_id = ?1)`,
		`UPDATE OR IGNORE editions SET item_id = ?2 WHERE item_id = ?1`,
		// What each person did: of two positions, the latest stays.
		`DELETE FROM playback_progress WHERE item_id = ?2 AND EXISTS (SELECT 1 FROM playback_progress f
WHERE f.item_id = ?1 AND f.account_id = playback_progress.account_id AND f.updated_at > playback_progress.updated_at)`,
		`UPDATE OR IGNORE playback_progress SET item_id = ?2 WHERE item_id = ?1`,
		`UPDATE watch_history SET item_id = ?2 WHERE item_id = ?1`,
		`UPDATE playback_sessions SET item_id = ?2 WHERE item_id = ?1`,
		`UPDATE OR IGNORE account_lists SET item_id = ?2 WHERE item_id = ?1`,
		`UPDATE offline_copies SET item_id = ?2 WHERE item_id = ?1`,
		`UPDATE OR IGNORE media_extras SET item_id = ?2 WHERE item_id = ?1`,
		`UPDATE OR IGNORE item_card_choices SET item_id = ?2 WHERE item_id = ?1`,
		// What a link was allowed of it: the work that stays keeps its own answer.
		`UPDATE OR IGNORE federation_grants SET target_id = ?2 WHERE scope = 'item' AND target_id = ?1`,
		`DELETE FROM federation_grants WHERE scope = 'item' AND target_id = ?1 AND ?2 IS NOT NULL`,
		// It shows among the latest additions at the date of its newcomers.
		`UPDATE media_items SET added_at = max(added_at, (SELECT f.added_at FROM media_items f WHERE f.id = ?1)) WHERE id = ?2`,
	} {
		if _, err := tx.ExecContext(ctx, q, from, to); err != nil {
			return err
		}
	}
	for _, q := range []string{sqlitedb.SearchForgetWords, sqlitedb.SearchForgetTrigrams,
		`DELETE FROM search_keys WHERE item_id = ?`, `DELETE FROM media_items WHERE id = ?`} {
		if _, err := tx.ExecContext(ctx, q, from); err != nil {
			return err
		}
	}
	return nil
}

// AskAgainSplit has the provider asked once more for the films and series it
// recognised but could not give its id to, as another of the library had it:
// they were left apart before Reunite. Once; it returns how many.
func (s *Store) AskAgainSplit(ctx context.Context, now time.Time) (int, error) {
	const key, version = "catalog.split_works_version", 1
	if row, err := s.q.GetSetting(ctx, s.db.Reader(), key); err == nil && row.Value == strconv.Itoa(version) {
		return 0, nil
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE media_items SET provider_checked_at = NULL
WHERE kind IN ('movie', 'series') AND parent_id IS NULL AND match_state = 'auto' AND provider_checked_at IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM external_ids x WHERE x.item_id = media_items.id)
  AND NOT EXISTS (SELECT 1 FROM federation_libraries f WHERE f.library_id = media_items.library_id)`)
		if err != nil {
			return wrap("split works", err)
		}
		if n, err = res.RowsAffected(); err != nil {
			return err
		}
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: key, Value: strconv.Itoa(version), UpdatedAt: now.UnixMilli()})
	})
	return int(n), err
}
