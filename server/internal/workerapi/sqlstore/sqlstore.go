// Package sqlstore keeps the remote workers in SQLite (migration 00073).
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/workerapi"
)

// Store implements workerapi.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a store over db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ workerapi.Store = (*Store)(nil)

// Add implements workerapi.Store.
func (s *Store) Add(ctx context.Context, w workerapi.Worker, tokenHash []byte) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM workers WHERE name = ?`, w.Name).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return workerapi.ErrNameTaken
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO workers (id, name, token_hash, created_at) VALUES (?, ?, ?, ?)`,
			w.ID.Bytes(), w.Name, tokenHash, w.CreatedAt.UnixMilli())
		return err
	})
}

// List implements workerapi.Store: oldest first.
func (s *Store) List(ctx context.Context) ([]workerapi.Worker, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, name, created_at, last_seen_at, version, types FROM workers ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []workerapi.Worker
	for rows.Next() {
		w, err := scanWorker(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// Revoke implements workerapi.Store.
func (s *Store) Revoke(ctx context.Context, w id.ID) error {
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM workers WHERE id = ?`, w.Bytes())
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	if err == nil && n == 0 {
		err = workerapi.ErrNotFound
	}
	return err
}

// ByTokenHash implements workerapi.Store.
func (s *Store) ByTokenHash(ctx context.Context, hash []byte) (workerapi.Worker, error) {
	row := s.db.Reader().QueryRowContext(ctx, `SELECT id, name, created_at, last_seen_at, version, types FROM workers WHERE token_hash = ?`, hash)
	w, err := scanWorker(row)
	if errors.Is(err, sql.ErrNoRows) {
		return workerapi.Worker{}, workerapi.ErrNotFound
	}
	return w, err
}

// Seen implements workerapi.Store.
func (s *Store) Seen(ctx context.Context, w id.ID, version string, types []string, at time.Time) error {
	b, err := json.Marshal(types)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE workers SET last_seen_at = ?, version = ?, types = ? WHERE id = ?`,
			at.UnixMilli(), version, string(b), w.Bytes())
		return err
	})
}

type scanner interface{ Scan(...any) error }

func scanWorker(r scanner) (workerapi.Worker, error) {
	var (
		raw     []byte
		w       workerapi.Worker
		created int64
		seen    sql.NullInt64
		types   string
	)
	if err := r.Scan(&raw, &w.Name, &created, &seen, &w.Version, &types); err != nil {
		return workerapi.Worker{}, err
	}
	var err error
	if w.ID, err = id.FromBytes(raw); err != nil {
		return workerapi.Worker{}, err
	}
	w.CreatedAt = time.UnixMilli(created).UTC()
	if seen.Valid {
		t := time.UnixMilli(seen.Int64).UTC()
		w.LastSeenAt = &t
	}
	_ = json.Unmarshal([]byte(types), &w.Types)
	return w, nil
}
