// Package sqlstore keeps the TVs' grants in SQLite (migration 00044).
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/remote"
	"protoflix/server/internal/sqlitedb"
)

// Store implements remote.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a store over db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ remote.Store = (*Store)(nil)

// Granted lists the accounts a TV has accepted while by was signed in on it.
func (s *Store) Granted(ctx context.Context, device, by id.ID) ([]id.ID, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT account_id FROM remote_grants WHERE device_id = ? AND granted_by = ?`,
		device.Bytes(), by.Bytes())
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

// Grant keeps a TV's "Accept". One grant per TV and account: accepted again by another account signed in
// on the TV, it becomes that account's.
func (s *Store) Grant(ctx context.Context, device, account, by id.ID, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO remote_grants (device_id, account_id, granted_by, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (device_id, account_id) DO UPDATE SET granted_by = excluded.granted_by, created_at = excluded.created_at`, device.Bytes(), account.Bytes(), by.Bytes(), at.UnixMilli())
		return err
	})
}

// Revoke withdraws a grant; false when there was none.
func (s *Store) Revoke(ctx context.Context, device, account, by id.ID) (bool, error) {
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM remote_grants WHERE device_id = ? AND account_id = ? AND granted_by = ?`,
			device.Bytes(), account.Bytes(), by.Bytes())
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n > 0, err
}

// Grants lists a TV's grants with the accounts' names, oldest first.
func (s *Store) Grants(ctx context.Context, device, by id.ID) ([]remote.Grant, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT g.account_id, a.display_name, g.created_at FROM remote_grants g
		JOIN accounts a ON a.id = g.account_id WHERE g.device_id = ? AND g.granted_by = ? ORDER BY g.created_at`, device.Bytes(), by.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []remote.Grant{}
	for rows.Next() {
		var b []byte
		var g remote.Grant
		var at int64
		if err := rows.Scan(&b, &g.AccountName, &at); err != nil {
			return nil, err
		}
		if g.Account, err = id.FromBytes(b); err != nil {
			return nil, err
		}
		g.CreatedAt = time.UnixMilli(at).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

// DeviceName is the name a device registered with.
func (s *Store) DeviceName(ctx context.Context, device id.ID) (string, error) {
	var name string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT name FROM devices WHERE id = ?`, device.Bytes()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}
