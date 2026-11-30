// Package sqlstore keeps the welcome's measures (ADR 0040) in the embedded SQLite database.
package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/welcome"
)

// Store is the SQLite welcome store.
type Store struct{ db *sqlitedb.DB }

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ welcome.Store = (*Store)(nil)

func (s *Store) Record(ctx context.Context, c welcome.Measure, keep int) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO welcome_checks (account_id, at, down_bps, rtt_ms, network, device) VALUES (?, ?, ?, ?, ?, ?)`,
			c.Account.Bytes(), c.At.UnixMilli(), c.DownBps, c.RttMs, c.Network, c.Device); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM welcome_checks WHERE account_id = ?1 AND id NOT IN
	(SELECT id FROM welcome_checks WHERE account_id = ?1 ORDER BY at DESC, id DESC LIMIT ?2)`, c.Account.Bytes(), keep)
		return err
	})
}

func (s *Store) Latest(ctx context.Context) ([]welcome.Measure, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT c.account_id, c.at, c.down_bps, c.rtt_ms, c.network, c.device, a.display_name
FROM welcome_checks c JOIN accounts a ON a.id = c.account_id
WHERE c.id = (SELECT id FROM welcome_checks WHERE account_id = c.account_id ORDER BY at DESC, id DESC LIMIT 1)
ORDER BY c.at DESC LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []welcome.Measure{}
	for rows.Next() {
		var m welcome.Measure
		var acc []byte
		var at int64
		if err := rows.Scan(&acc, &at, &m.DownBps, &m.RttMs, &m.Network, &m.Device, &m.DisplayName); err != nil {
			return nil, err
		}
		if m.Account, err = id.FromBytes(acc); err != nil {
			return nil, err
		}
		m.At = time.UnixMilli(at).UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Purge(ctx context.Context) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM welcome_checks`)
		return err
	})
}
