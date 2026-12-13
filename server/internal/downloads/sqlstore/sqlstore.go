// Package sqlstore stores downloads and the debrid account in SQLite.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Store is the SQLite downloads store.
type Store struct{ db *sqlitedb.DB }

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ downloads.Store = (*Store)(nil)

const cols = `id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
	bytes_total, bytes_done, rate_bps, imported_as, import_done, error_code, error_message, created_at, updated_at, finished_at, destination_auto, tmdb_id, music_artist, music_album, hoster, retry_at, route_chosen`

// colsRead are cols and the guess, which only SetGuess writes.
const colsRead = cols + `, guess`

func ms(t time.Time) int64 { return t.UnixMilli() }

func nms(t *time.Time) sql.NullInt64 {
	if t == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.UnixMilli(), Valid: true}
}

func tm(v int64) time.Time { return time.UnixMilli(v).UTC() }

// Insert adds a download.
func (s *Store) Insert(ctx context.Context, d downloads.Download, sealed []byte) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO downloads (`+cols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			d.ID.Bytes(), d.Owner.Bytes(), d.Library.Bytes(), d.Name, d.SourceKind, sealed, d.Route, string(d.State), d.RemoteRef,
			d.CachedRatio, d.BytesTotal, d.BytesDone, d.RateBps, d.ImportedAs, d.ImportDone, d.ErrCode, d.ErrMsg, ms(d.CreatedAt), ms(d.UpdatedAt), nms(d.FinishedAt), b2i(d.DestinationAuto), d.TMDB, d.MusicArtist, d.MusicAlbum, d.Hoster, nms(d.RetryAt), b2i(d.RouteChosen))
		return err
	})
}

type scanner interface{ Scan(dest ...any) error }

func scan(r scanner) (downloads.Download, []byte, error) {
	var (
		d                downloads.Download
		did, owner, lib  []byte
		sealed           []byte
		state            string
		ratio            sql.NullFloat64
		total, finished  sql.NullInt64
		retry            sql.NullInt64
		created, updated int64
		auto, chosen     int64
		guess            string
	)
	err := r.Scan(&did, &owner, &lib, &d.Name, &d.SourceKind, &sealed, &d.Route, &state, &d.RemoteRef, &ratio, &total,
		&d.BytesDone, &d.RateBps, &d.ImportedAs, &d.ImportDone, &d.ErrCode, &d.ErrMsg, &created, &updated, &finished, &auto, &d.TMDB, &d.MusicArtist, &d.MusicAlbum, &d.Hoster, &retry, &chosen, &guess)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil, downloads.ErrNotFound
	}
	if err != nil {
		return d, nil, err
	}
	var e1, e2, e3 error
	d.ID, e1 = id.FromBytes(did)
	d.Owner, e2 = id.FromBytes(owner)
	d.Library, e3 = id.FromBytes(lib)
	if err := errors.Join(e1, e2, e3); err != nil {
		return d, nil, err
	}
	d.State, d.DestinationAuto, d.RouteChosen = downloads.State(state), auto == 1, chosen == 1
	if ratio.Valid {
		r := ratio.Float64
		d.CachedRatio = &r
	}
	if total.Valid {
		t := total.Int64
		d.BytesTotal = &t
	}
	if guess != "" {
		_ = json.Unmarshal([]byte(guess), &d.Guess) // unreadable: found again
	}
	d.CreatedAt, d.UpdatedAt = tm(created), tm(updated)
	if finished.Valid {
		t := tm(finished.Int64)
		d.FinishedAt = &t
	}
	if retry.Valid {
		t := tm(retry.Int64)
		d.RetryAt = &t
	}
	return d, sealed, nil
}

// Get returns one download with its sealed source.
func (s *Store) Get(ctx context.Context, downloadID id.ID) (downloads.Download, []byte, error) {
	return scan(s.db.Reader().QueryRowContext(ctx, `SELECT `+colsRead+` FROM downloads WHERE id = ?`, downloadID.Bytes()))
}

// List returns downloads, newest first; owner nil: every account.
func (s *Store) List(ctx context.Context, owner *id.ID) ([]downloads.Download, error) {
	q, args := `SELECT `+colsRead+` FROM downloads ORDER BY created_at DESC LIMIT 500`, []any{}
	if owner != nil {
		q, args = `SELECT `+colsRead+` FROM downloads WHERE owner_id = ? ORDER BY created_at DESC LIMIT 500`, []any{owner.Bytes()}
	}
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []downloads.Download{}
	for rows.Next() {
		d, _, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Update writes the mutable fields.
func (s *Store) Update(ctx context.Context, d downloads.Download) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE downloads SET library_id = ?, destination_auto = ?, tmdb_id = ?, music_artist = ?, music_album = ?, name = ?, state = ?, remote_ref = ?, cached_ratio = ?, bytes_total = ?,
			bytes_done = ?, rate_bps = ?, imported_as = ?, import_done = ?, error_code = ?, error_message = ?, updated_at = ?, finished_at = ?, hoster = ?, retry_at = ?, route = ? WHERE id = ?`,
			d.Library.Bytes(), b2i(d.DestinationAuto), d.TMDB, d.MusicArtist, d.MusicAlbum, d.Name, string(d.State), d.RemoteRef, d.CachedRatio, d.BytesTotal, d.BytesDone, d.RateBps, d.ImportedAs, d.ImportDone, d.ErrCode, d.ErrMsg,
			ms(d.UpdatedAt), nms(d.FinishedAt), d.Hoster, nms(d.RetryAt), d.Route, d.ID.Bytes())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return downloads.ErrNotFound
		}
		return nil
	})
}

// SetGuess writes what a download's name says it is; the job's updates leave it alone.
func (s *Store) SetGuess(ctx context.Context, downloadID id.ID, g downloads.Guess) error {
	b, err := json.Marshal(g)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE downloads SET guess = ? WHERE id = ?`, string(b), downloadID.Bytes())
		return err
	})
}

// Delete removes a download.
func (s *Store) Delete(ctx context.Context, downloadID id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM downloads WHERE id = ?`, downloadID.Bytes())
		return err
	})
}

// Account returns the debrid account and its sealed token.
func (s *Store) Account(ctx context.Context, provider string) (downloads.Account, []byte, error) {
	var (
		a        downloads.Account
		sealed   []byte
		premium  sql.NullInt64
		tor, hos int64
	)
	err := s.db.Reader().QueryRowContext(ctx, `SELECT provider, account, token_sealed, premium_until, route_torrents, route_hosters,
		error_code, error_message FROM debrid_accounts WHERE provider = ?`, provider).
		Scan(&a.Provider, &a.Name, &sealed, &premium, &tor, &hos, &a.ErrCode, &a.ErrMsg)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil, downloads.ErrNotFound
	}
	if err != nil {
		return a, nil, err
	}
	if premium.Valid {
		t := tm(premium.Int64)
		a.PremiumUntil = &t
	}
	a.RouteTorrents, a.RouteHosters = tor == 1, hos == 1
	return a, sealed, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// PutAccount writes the account.
func (s *Store) PutAccount(ctx context.Context, a downloads.Account, sealed []byte, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO debrid_accounts (provider, account, token_sealed, premium_until, route_torrents,
			route_hosters, error_code, error_message, updated_at) VALUES (?,?,?,?,?,?,?,?,?)
			ON CONFLICT (provider) DO UPDATE SET account = excluded.account, token_sealed = excluded.token_sealed,
			premium_until = excluded.premium_until, route_torrents = excluded.route_torrents, route_hosters = excluded.route_hosters,
			error_code = excluded.error_code, error_message = excluded.error_message, updated_at = excluded.updated_at`,
			a.Provider, a.Name, sealed, nms(a.PremiumUntil), b2i(a.RouteTorrents), b2i(a.RouteHosters), a.ErrCode, a.ErrMsg, ms(now))
		return err
	})
}

// usageKept is how many days of use are kept: only today's is shown.
const usageKept = 7

// HosterServed adds to what came from a host, and notes when.
func (s *Store) HosterServed(ctx context.Context, provider, domain, day string, bytes int64, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO debrid_hosters (provider, domain, served_at) VALUES (?,?,?)
			ON CONFLICT (provider, domain) DO UPDATE SET served_at = excluded.served_at`, provider, domain, ms(at)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO debrid_usage (provider, domain, day, bytes) VALUES (?,?,?,?)
			ON CONFLICT (provider, domain, day) DO UPDATE SET bytes = bytes + excluded.bytes`, provider, domain, day, bytes); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM debrid_usage WHERE day < ?`, at.AddDate(0, 0, -usageKept).Format(time.DateOnly))
		return err
	})
}

// HosterRefused notes when no server was free for a host.
func (s *Store) HosterRefused(ctx context.Context, provider, domain string, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO debrid_hosters (provider, domain, refused_at) VALUES (?,?,?)
			ON CONFLICT (provider, domain) DO UPDATE SET refused_at = excluded.refused_at`, provider, domain, ms(at))
		return err
	})
}

// HosterFacts returns what was seen of every host, with the use of one day.
func (s *Store) HosterFacts(ctx context.Context, provider, day string) ([]downloads.HosterFact, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT h.domain, h.served_at, h.refused_at, COALESCE(u.bytes, 0)
		FROM debrid_hosters h LEFT JOIN debrid_usage u ON u.provider = h.provider AND u.domain = h.domain AND u.day = ?
		WHERE h.provider = ?`, day, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []downloads.HosterFact
	for rows.Next() {
		var f downloads.HosterFact
		var served, refused sql.NullInt64
		if err := rows.Scan(&f.Domain, &served, &refused, &f.UsedToday); err != nil {
			return nil, err
		}
		if served.Valid {
			t := tm(served.Int64)
			f.ServedAt = &t
		}
		if refused.Valid {
			t := tm(refused.Int64)
			f.RefusedAt = &t
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteAccount forgets the account, and what it fetched.
func (s *Store) DeleteAccount(ctx context.Context, provider string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, table := range []string{"debrid_accounts", "debrid_hosters", "debrid_usage"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE provider = ?`, provider); err != nil {
				return err
			}
		}
		return nil
	})
}
