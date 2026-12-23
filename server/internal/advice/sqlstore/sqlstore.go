// Package sqlstore keeps the titles advised between accounts in SQLite (migration 00079).
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/advice"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Store implements advice.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a store over db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ advice.Store = (*Store)(nil)

// Send keeps a, or refreshes the one there is. Set aside, it stays so.
func (s *Store) Send(ctx context.Context, a advice.Advice) (kept id.ID, fresh bool, err error) {
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM account_advice WHERE from_account = ? AND sent_at < ?`,
			a.From.Bytes(), a.SentAt.Add(-advice.Keep).UnixMilli()); err != nil {
			return err
		}
		var today int
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(sends), 0) FROM account_advice WHERE from_account = ? AND sent_at > ?`,
			a.From.Bytes(), a.SentAt.Add(-24*time.Hour).UnixMilli()).Scan(&today); err != nil {
			return err
		}
		if today >= advice.SendsPerDay {
			return advice.ErrTooMany
		}
		// A row last sent before today starts its count again.
		var b []byte
		if err := tx.QueryRowContext(ctx, `INSERT INTO account_advice (id, from_account, to_account, item_id, note, sent_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6)
ON CONFLICT (from_account, to_account, item_id) DO UPDATE SET note = excluded.note, sent_at = excluded.sent_at,
  sends = CASE WHEN account_advice.sent_at > ?7 THEN account_advice.sends + 1 ELSE 1 END
RETURNING id`, a.ID.Bytes(), a.From.Bytes(), a.To.Bytes(), a.Item.Bytes(), a.Note, a.SentAt.UnixMilli(),
			a.SentAt.Add(-24*time.Hour).UnixMilli()).Scan(&b); err != nil {
			return err
		}
		var err error
		if kept, err = id.FromBytes(b); err != nil {
			return err
		}
		fresh = kept == a.ID
		_, err = tx.ExecContext(ctx, `DELETE FROM account_advice WHERE id IN (SELECT id FROM account_advice
WHERE from_account = ? AND to_account = ? AND dismissed_at IS NULL ORDER BY sent_at DESC, id DESC LIMIT -1 OFFSET ?)`,
			a.From.Bytes(), a.To.Bytes(), advice.OpenPerPair)
		return err
	})
	if err != nil {
		return id.Nil, false, err
	}
	return kept, fresh, nil
}

// Waiting lists what an account was sent since a moment and has not set aside, the latest first.
func (s *Store) Waiting(ctx context.Context, account id.ID, since time.Time) ([]advice.Received, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT v.id, v.item_id, v.note, v.sent_at, a.id, a.display_name, a.color
FROM account_advice v JOIN accounts a ON a.id = v.from_account
WHERE v.to_account = ? AND v.dismissed_at IS NULL AND v.sent_at >= ? ORDER BY v.sent_at DESC, v.id DESC`, account.Bytes(), since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []advice.Received
	for rows.Next() {
		r := advice.Received{Advice: advice.Advice{To: account}}
		var aid, item, from []byte
		var at int64
		if err := rows.Scan(&aid, &item, &r.Note, &at, &from, &r.Sender.Name, &r.Sender.Color); err != nil {
			return nil, err
		}
		var e1, e2, e3 error
		r.ID, e1 = id.FromBytes(aid)
		r.Item, e2 = id.FromBytes(item)
		r.From, e3 = id.FromBytes(from)
		if err := errors.Join(e1, e2, e3); err != nil {
			return nil, err
		}
		r.Sender.ID, r.SentAt = r.From, time.UnixMilli(at).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

// Dismiss sets aside an account's advice; false when it has none with this id.
func (s *Store) Dismiss(ctx context.Context, account, adv id.ID, at time.Time) (bool, error) {
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE account_advice SET dismissed_at = coalesce(dismissed_at, ?) WHERE id = ? AND to_account = ?`,
			at.UnixMilli(), adv.Bytes(), account.Bytes())
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n > 0, err
}
