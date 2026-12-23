// Package sqlstore implements backup.Store on the embedded SQLite database.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"protoflix/server/internal/backup"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
)

// Store is the SQLite store; box seals the storages' secret keys.
type Store struct {
	db  *sqlitedb.DB
	box *secretbox.Box
}

// New returns a store on db.
func New(db *sqlitedb.DB, box *secretbox.Box) *Store { return &Store{db: db, box: box} }

var _ backup.Store = (*Store)(nil)

func ad(d id.ID) []byte { return secretbox.AD("backup_destinations", "secret_sealed", d.Bytes()) }

func optMs(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMilli()
}

func optTime(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}

// Settings reads the key and the schedule.
func (s *Store) Settings(ctx context.Context) (backup.Settings, error) {
	var out backup.Settings
	var at sql.NullInt64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT public_key, key_created_at, enabled, every_days, hour FROM backup_settings WHERE id = 1`).
		Scan(&out.PublicKey, &at, &out.Schedule.Enabled, &out.Schedule.EveryDays, &out.Schedule.Hour)
	out.KeyCreatedAt = time.UnixMilli(at.Int64).UTC()
	return out, err
}

// SetKey keeps a public key.
func (s *Store) SetKey(ctx context.Context, public []byte, at time.Time) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE backup_settings SET public_key = ?, key_created_at = ? WHERE id = 1`, public, at.UnixMilli())
	return err
}

// SetSchedule keeps a schedule.
func (s *Store) SetSchedule(ctx context.Context, c backup.Schedule) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE backup_settings SET enabled = ?, every_days = ?, hour = ? WHERE id = 1`, c.Enabled, c.EveryDays, c.Hour)
	return err
}

type config struct {
	Path string           `json:"path,omitempty"`
	S3   *backup.S3Config `json:"s3,omitempty"`
}

// Destinations lists the destinations, oldest first.
func (s *Store) Destinations(ctx context.Context) ([]backup.Destination, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, kind, config, secret_sealed, keep, created_at, last_attempt_at, last_success_at,
		last_size, copies, skipped, failures, last_error FROM backup_destinations ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []backup.Destination
	for rows.Next() {
		var d backup.Destination
		var raw, sealed []byte
		var cfg string
		var created int64
		var attempt, success sql.NullInt64
		if err := rows.Scan(&raw, &d.Kind, &cfg, &sealed, &d.Keep, &created, &attempt, &success,
			&d.LastSize, &d.Copies, &d.Skipped, &d.Failures, &d.LastError); err != nil {
			return nil, err
		}
		if d.ID, err = id.FromBytes(raw); err != nil {
			return nil, err
		}
		var c config
		if err := json.Unmarshal([]byte(cfg), &c); err != nil {
			return nil, err
		}
		if d.Path = c.Path; c.S3 != nil {
			d.S3 = *c.S3
		}
		if len(sealed) > 0 {
			if plain, err := s.box.Open(sealed, ad(d.ID)); err == nil {
				d.Secret = string(plain)
			}
		}
		d.CreatedAt, d.LastAttempt, d.LastSuccess = time.UnixMilli(created).UTC(), optTime(attempt), optTime(success)
		out = append(out, d)
	}
	return out, rows.Err()
}

// Save writes a destination's settings; how its backups went stays.
func (s *Store) Save(ctx context.Context, d backup.Destination) error {
	c := config{Path: d.Path}
	var sealed []byte
	if d.Kind == backup.KindS3 {
		c.S3 = &d.S3
		var err error
		if sealed, err = s.box.Seal([]byte(d.Secret), ad(d.ID)); err != nil {
			return err
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.db.Writer().ExecContext(ctx, `INSERT INTO backup_destinations (id, kind, config, secret_sealed, keep, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET config = excluded.config, secret_sealed = excluded.secret_sealed, keep = excluded.keep`,
		d.ID.Bytes(), d.Kind, string(b), sealed, d.Keep, d.CreatedAt.UnixMilli())
	return err
}

// Record writes how the last backup went.
func (s *Store) Record(ctx context.Context, d backup.Destination) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE backup_destinations SET last_attempt_at = ?, last_success_at = ?, last_size = ?, copies = ?,
		skipped = ?, failures = ?, last_error = ? WHERE id = ?`,
		optMs(d.LastAttempt), optMs(d.LastSuccess), d.LastSize, d.Copies, d.Skipped, d.Failures, d.LastError, d.ID.Bytes())
	return err
}

// Delete forgets a destination.
func (s *Store) Delete(ctx context.Context, d id.ID) error {
	res, err := s.db.Writer().ExecContext(ctx, `DELETE FROM backup_destinations WHERE id = ?`, d.Bytes())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return backup.ErrNotFound
	}
	return nil
}
