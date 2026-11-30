// Package sqlstore keeps offline copies in SQLite (migration 00042), and
// records progress watched offline in the playback tables.
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/offline"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// Store implements offline.Store.
type Store struct {
	db *sqlitedb.DB
	q  *dbgen.Queries
}

// New returns a store over db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, q: dbgen.New()} }

var _ offline.Store = (*Store)(nil)

const cols = `id, account_id, item_id, file_id, version_id, mode, quality, state, job_id, size_bytes, error, created_at, ready_at`

type scanner interface{ Scan(...any) error }

func scan(r scanner) (offline.Copy, error) {
	var c offline.Copy
	var cid, acc, item, file, ver, job []byte
	var created int64
	var ready sql.NullInt64
	if err := r.Scan(&cid, &acc, &item, &file, &ver, &c.Mode, &c.Quality, &c.State, &job, &c.Size, &c.Error, &created, &ready); err != nil {
		return c, err
	}
	for _, f := range []struct {
		src []byte
		dst *id.ID
	}{{cid, &c.ID}, {acc, &c.Account}, {item, &c.Item}, {file, &c.File}, {ver, &c.Version}} {
		v, err := id.FromBytes(f.src)
		if err != nil {
			return c, err
		}
		*f.dst = v
	}
	if job != nil {
		j, err := id.FromBytes(job)
		if err != nil {
			return c, err
		}
		c.Job = &j
	}
	c.CreatedAt = time.UnixMilli(created).UTC()
	if ready.Valid {
		t := time.UnixMilli(ready.Int64).UTC()
		c.ReadyAt = &t
	}
	return c, nil
}

// Add keeps c, or returns the copy already asked for the same file and quality.
// A failed one is replaced: asking again is trying again.
func (s *Store) Add(ctx context.Context, c offline.Copy) (offline.Copy, bool, error) {
	var out offline.Copy
	created := false
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		existing, err := scan(tx.QueryRowContext(ctx, `SELECT `+cols+` FROM offline_copies WHERE account_id = ? AND file_id = ? AND quality = ?`,
			c.Account.Bytes(), c.File.Bytes(), c.Quality))
		switch {
		case err == nil && existing.State != offline.Failed:
			out = existing
			return nil
		case err == nil:
			if _, err := tx.ExecContext(ctx, `DELETE FROM offline_copies WHERE id = ?`, existing.ID.Bytes()); err != nil {
				return err
			}
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		var ready any
		if c.ReadyAt != nil {
			ready = c.ReadyAt.UnixMilli()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO offline_copies (`+cols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, '', ?, ?)`,
			c.ID.Bytes(), c.Account.Bytes(), c.Item.Bytes(), c.File.Bytes(), c.Version.Bytes(), c.Mode, c.Quality, c.State,
			c.Size, c.CreatedAt.UnixMilli(), ready); err != nil {
			return err
		}
		out, created = c, true
		return nil
	})
	return out, created, err
}

// Get returns one of an account's copies.
func (s *Store) Get(ctx context.Context, account, copyID id.ID) (offline.Copy, error) {
	c, err := scan(s.db.Reader().QueryRowContext(ctx, `SELECT `+cols+` FROM offline_copies WHERE id = ? AND account_id = ?`, copyID.Bytes(), account.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return c, offline.ErrNotFound
	}
	return c, err
}

// List returns an account's copies, newest first.
func (s *Store) List(ctx context.Context, account id.ID) ([]offline.Copy, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+cols+` FROM offline_copies WHERE account_id = ? ORDER BY id DESC`, account.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []offline.Copy{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Count is the number of an account's copies.
func (s *Store) Count(ctx context.Context, account id.ID) (int, error) {
	var n int
	err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM offline_copies WHERE account_id = ?`, account.Bytes()).Scan(&n)
	return n, err
}

func (s *Store) exec(ctx context.Context, q string, args ...any) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	})
}

// SetJob ties a copy to its conversion.
func (s *Store) SetJob(ctx context.Context, copyID, job id.ID) error {
	return s.exec(ctx, `UPDATE offline_copies SET job_id = ? WHERE id = ?`, job.Bytes(), copyID.Bytes())
}

// MarkReady records a finished conversion.
func (s *Store) MarkReady(ctx context.Context, copyID id.ID, size int64, at time.Time) error {
	return s.exec(ctx, `UPDATE offline_copies SET state = 'ready', size_bytes = ?, ready_at = ?, error = '' WHERE id = ?`, size, at.UnixMilli(), copyID.Bytes())
}

// MarkFailed records a conversion that gave up.
func (s *Store) MarkFailed(ctx context.Context, copyID id.ID, code string) error {
	return s.exec(ctx, `UPDATE offline_copies SET state = 'failed', error = ? WHERE id = ?`, code, copyID.Bytes())
}

// Delete removes one of an account's copies.
func (s *Store) Delete(ctx context.Context, account, copyID id.ID) error {
	return s.exec(ctx, `DELETE FROM offline_copies WHERE id = ? AND account_id = ?`, copyID.Bytes(), account.Bytes())
}

// Exists reports whether a copy is still there.
func (s *Store) Exists(ctx context.Context, copyID id.ID) (bool, error) {
	var n int
	err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM offline_copies WHERE id = ?`, copyID.Bytes()).Scan(&n)
	return n > 0, err
}

// IDs lists every copy.
func (s *Store) IDs(ctx context.Context) (map[id.ID]bool, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id FROM offline_copies`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[id.ID]bool{}
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		u, err := id.FromBytes(b)
		if err != nil {
			return nil, err
		}
		out[u] = true
	}
	return out, rows.Err()
}

// SaveProgress records progress watched offline, as a playback would: the
// latest event wins across devices, and a first completion enters the history.
// Items the account no longer sees, or unknown ones, are passed over.
func (s *Store) SaveProgress(ctx context.Context, account id.ID, entries []offline.ProgressEntry, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, e := range entries {
			var known int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM offline_copies WHERE account_id = ? AND item_id = ?`,
				account.Bytes(), e.Item.Bytes()).Scan(&known); err != nil {
				return err
			}
			if known == 0 { // only what was kept offline: a client cannot write any progress it likes
				continue
			}
			var was sql.NullInt64
			if err := tx.QueryRowContext(ctx, `SELECT completed FROM playback_progress WHERE account_id = ? AND item_id = ?`,
				account.Bytes(), e.Item.Bytes()).Scan(&was); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			var version []byte
			_ = tx.QueryRowContext(ctx, `SELECT version_id FROM offline_copies WHERE account_id = ? AND item_id = ? ORDER BY id DESC LIMIT 1`,
				account.Bytes(), e.Item.Bytes()).Scan(&version)
			done := int64(0)
			if e.Completed {
				done = 1
			}
			if err := s.q.UpsertProgress(ctx, tx, dbgen.UpsertProgressParams{AccountID: account.Bytes(), ItemID: e.Item.Bytes(),
				PositionMs: max(0, e.PositionMs), DurationMs: max(0, e.DurationMs), Completed: done, LastVersionID: version,
				ClientEventAt: e.At.UnixMilli(), UpdatedAt: now.UnixMilli()}); err != nil {
				return err
			}
			if e.Completed && (!was.Valid || was.Int64 == 0) {
				if err := s.q.InsertWatchHistory(ctx, tx, dbgen.InsertWatchHistoryParams{ID: id.New().Bytes(), AccountID: account.Bytes(),
					ItemID: e.Item.Bytes(), WatchedAt: e.At.UnixMilli()}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
