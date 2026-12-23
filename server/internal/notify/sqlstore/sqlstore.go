// Package sqlstore keeps notifications and the phones registered for push in SQLite (migration 00041).
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
)

// Store implements notify.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a store over db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ notify.Store = (*Store)(nil)

// Add keeps n unless its key is known.
func (s *Store) Add(ctx context.Context, n notify.Notification) (bool, error) {
	params, err := json.Marshal(n.Params)
	if err != nil {
		return false, err
	}
	var account any
	if n.Account != nil {
		account = n.Account.Bytes()
	}
	var added bool
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO notifications (id, account_id, kind, params, dedupe_key, at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (dedupe_key) DO NOTHING`, n.ID.Bytes(), account, n.Kind, string(params), n.Key, n.At.UnixMilli())
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		added = rows > 0
		return err
	})
	return added, err
}

// List returns what account hears of after the given notification, newest
// first: its own, and the administrators' when admin. IDs grow with time.
func (s *Store) List(ctx context.Context, account id.ID, admin bool, after id.ID, limit int) ([]notify.Notification, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, account_id, kind, params, dedupe_key, at FROM notifications
		WHERE (account_id = ? OR (? AND account_id IS NULL)) AND id > ?
		ORDER BY id DESC LIMIT ?`, account.Bytes(), admin, after.Bytes(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []notify.Notification
	for rows.Next() {
		var n notify.Notification
		var nid, acc []byte
		var params string
		var at int64
		if err := rows.Scan(&nid, &acc, &n.Kind, &params, &n.Key, &at); err != nil {
			return nil, err
		}
		if n.ID, err = id.FromBytes(nid); err != nil {
			return nil, err
		}
		if acc != nil {
			a, err := id.FromBytes(acc)
			if err != nil {
				return nil, err
			}
			n.Account = &a
		}
		if err := json.Unmarshal([]byte(params), &n.Params); err != nil {
			return nil, err
		}
		n.At = time.UnixMilli(at).UTC()
		out = append(out, n)
	}
	return out, rows.Err()
}

// Purge forgets what is older than before.
func (s *Store) Purge(ctx context.Context, before time.Time) (int64, error) {
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM notifications WHERE at < ?`, before.UnixMilli())
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// Protected says an account whose titles are not told outside the house: a child's, one with an
// age limit, one behind a quick code, or one that is no longer active.
func (s *Store) Protected(ctx context.Context, account id.ID) (bool, error) {
	var open bool
	err := s.db.Reader().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM accounts a JOIN account_policies p ON p.account_id = a.id
		WHERE a.id = ? AND a.state = 'active' AND a.role <> 'child' AND p.age_limit = 'none'
		AND NOT EXISTS (SELECT 1 FROM device_unlocks u WHERE u.account_id = a.id))`, account.Bytes()).Scan(&open)
	return !open, err
}

// Targets implements notify.Targets; the phones' keys are sealed with the server's secret key.
type Targets struct {
	db  *sqlitedb.DB
	box *secretbox.Box
}

// NewTargets returns the push registrations over db, sealed by box.
func NewTargets(db *sqlitedb.DB, box *secretbox.Box) *Targets { return &Targets{db: db, box: box} }

var _ notify.Targets = (*Targets)(nil)

// Put registers (or replaces) a device.
func (s *Targets) Put(ctx context.Context, t notify.Target) error {
	sealed, err := s.box.Seal(t.Key, secretbox.AD("push_targets", "key_sealed", t.Device.Bytes()))
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO push_targets (device_id, account_id, handle, key_sealed, created_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (device_id) DO UPDATE SET account_id = excluded.account_id, handle = excluded.handle, key_sealed = excluded.key_sealed, created_at = excluded.created_at`,
			t.Device.Bytes(), t.Account.Bytes(), t.Handle, sealed, time.Now().UnixMilli())
		return err
	})
}

// Remove forgets a device.
func (s *Targets) Remove(ctx context.Context, device id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM push_targets WHERE device_id = ?`, device.Bytes())
		return err
	})
}

// For returns the phones of an account, or of every active administrator. A phone counts only while
// the account still has a session on it: one signed out from elsewhere (lost, stolen, password
// changed) holds the key and would go on reading every notification (audit V1, 1.13).
func (s *Targets) For(ctx context.Context, account *id.ID) ([]notify.Target, error) {
	q := `SELECT t.device_id, t.account_id, t.handle, t.key_sealed FROM push_targets t JOIN accounts a ON a.id = t.account_id
WHERE a.state = 'active' AND EXISTS (SELECT 1 FROM account_sessions s WHERE s.account_id = t.account_id AND s.device_id = t.device_id
	AND s.state <> 'revoked' AND s.absolute_expires_at > ?) AND `
	var arg any
	if account != nil {
		q += `t.account_id = ?`
		arg = account.Bytes()
	} else {
		q += `a.role = ?`
		arg = "admin"
	}
	rows, err := s.db.Reader().QueryContext(ctx, q, time.Now().UnixMilli(), arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []notify.Target
	for rows.Next() {
		var dev, acc, sealed []byte
		var t notify.Target
		if err := rows.Scan(&dev, &acc, &t.Handle, &sealed); err != nil {
			return nil, err
		}
		if t.Device, err = id.FromBytes(dev); err != nil {
			return nil, err
		}
		if t.Account, err = id.FromBytes(acc); err != nil {
			return nil, err
		}
		if t.Key, err = s.box.Open(sealed, secretbox.AD("push_targets", "key_sealed", dev)); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
