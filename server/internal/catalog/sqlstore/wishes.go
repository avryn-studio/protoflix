package sqlstore

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

// AddWish keeps a wish of an account's; kept already, it changes nothing.
func (s *Store) AddWish(ctx context.Context, account id.ID, w catalog.Wish) error {
	var year any
	if w.Year > 0 {
		year = int64(w.Year)
	}
	_, err := s.db.Writer().ExecContext(ctx, `INSERT INTO account_wishes (account_id, provider, external_id, title, year, collection_id, added_at)
VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, account.Bytes(), w.Provider, w.ExternalID, bounded(w.Title, 300), year, nid(w.CollectionID), w.AddedAt.UnixMilli())
	return err
}

// RemoveWish forgets a wish of an account's.
func (s *Store) RemoveWish(ctx context.Context, account id.ID, provider, externalID string) error {
	_, err := s.db.Writer().ExecContext(ctx, `DELETE FROM account_wishes WHERE account_id = ? AND provider = ? AND external_id = ?`,
		account.Bytes(), provider, externalID)
	return err
}

// CountWishes counts an account's wishes.
func (s *Store) CountWishes(ctx context.Context, account id.ID) (int, error) {
	var n int
	err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM account_wishes WHERE account_id = ?`, account.Bytes()).Scan(&n)
	return n, err
}

// Wishers lists the accounts with a wish they were not told of yet.
func (s *Store) Wishers(ctx context.Context) ([]id.ID, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT DISTINCT account_id FROM account_wishes WHERE told_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []id.ID
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		a, err := id.FromBytes(b)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// WishTold keeps that the account was told its wish arrived.
func (s *Store) WishTold(ctx context.Context, account id.ID, provider, externalID string, at time.Time) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE account_wishes SET told_at = ? WHERE account_id = ? AND provider = ? AND external_id = ?`,
		at.UnixMilli(), account.Bytes(), provider, externalID)
	return err
}

// presentWork: visibleWork with a file there now. One still being downloaded is shown, but has not arrived.
var presentWork = strings.Replace(visibleWork, "NOT IN ('missing', 'deleted')", "= 'present'", 1)

var wishesQuery = `SELECT w.provider, w.external_id, w.title, w.year, w.collection_id, w.added_at, w.told_at IS NOT NULL,
  coalesce((SELECT cp.poster_path FROM collection_parts cp WHERE cp.collection_id = w.collection_id AND cp.external_id = w.external_id), ''),
  (SELECT i.id FROM external_ids x JOIN media_items i ON i.id = x.item_id AND i.parent_id IS NULL
   WHERE x.library_id IN (SELECT unhex(value) FROM json_each(@libs)) AND x.provider = w.provider AND x.external_id = w.external_id AND ` + visibleWork + `
   ORDER BY i.id IN (SELECT unhex(value) FROM json_each(@hidden)), i.id LIMIT 1),
  EXISTS (SELECT 1 FROM external_ids x JOIN media_items i ON i.id = x.item_id AND i.parent_id IS NULL
   WHERE x.library_id IN (SELECT unhex(value) FROM json_each(@libs)) AND x.provider = w.provider AND x.external_id = w.external_id AND ` + presentWork + `)
FROM account_wishes w WHERE w.account_id = @account ORDER BY w.added_at DESC, w.provider, w.external_id`

// WishesOf lists an account's wishes, the latest first, each with the poster
// its saga gives and the work with its id visible within q's rights. The ids are looked up by library:
// that is how they are indexed, and without it each wish read them all.
func (s *Store) WishesOf(ctx context.Context, account id.ID, q catalog.Query) ([]catalog.Wish, error) {
	rows, err := s.db.Reader().QueryContext(ctx, wishesQuery,
		sql.Named("account", account.Bytes()), sql.Named("libs", libsArg(q.Libraries)), sql.Named("age", q.AgeLimit), sql.Named("hidden", libsArg(q.Hidden)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.Wish
	for rows.Next() {
		var w catalog.Wish
		var year sql.NullInt64
		var coll, item []byte
		var added int64
		if err := rows.Scan(&w.Provider, &w.ExternalID, &w.Title, &year, &coll, &added, &w.Told, &w.PosterPath, &item, &w.Here); err != nil {
			return nil, err
		}
		w.Year, w.AddedAt = int(year.Int64), time.UnixMilli(added).UTC()
		if coll != nil {
			c, err := id.FromBytes(coll)
			if err != nil {
				return nil, err
			}
			w.CollectionID = &c
		}
		if item != nil {
			it, err := id.FromBytes(item)
			if err != nil {
				return nil, err
			}
			w.ItemID = &it
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// WishedParts names the works of a saga an account wished for.
func (s *Store) WishedParts(ctx context.Context, account, collectionID id.ID) (map[string]bool, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT cp.external_id FROM collection_parts cp
JOIN collections c ON c.id = cp.collection_id
JOIN account_wishes w ON w.account_id = ? AND w.external_id = cp.external_id
  AND w.provider = CASE WHEN c.source LIKE 'provider:%' THEN substr(c.source, 10) ELSE c.source END
WHERE cp.collection_id = ?`, account.Bytes(), collectionID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var ext string
		if err := rows.Scan(&ext); err != nil {
			return nil, err
		}
		out[ext] = true
	}
	return out, rows.Err()
}
