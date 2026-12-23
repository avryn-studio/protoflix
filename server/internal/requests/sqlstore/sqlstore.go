// Package sqlstore keeps the titles asked for in SQLite (migration 00082).
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/requests"
	"protoflix/server/internal/sqlitedb"
)

// Store implements requests.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a store over db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ requests.Store = (*Store)(nil)

const (
	requestCols = `r.id, r.kind, r.tmdb_id, r.season, r.title, r.year, r.poster_path, r.age_min, r.state, r.reason, r.created_at, r.decided_at, r.arrived_at`
	askCols     = `a.id, a.account_id, a.note, a.asked_at, a.arrived_at`
	// isOpen: the index title_requests_open, which must read the same.
	isOpen = `r.state <> 'refused' AND r.arrived_at IS NULL`
)

type row struct {
	id                      []byte
	kind, tmdb, state       string
	season                  int
	year, age, decided, got sql.NullInt64
	created                 int64
	r                       requests.Request

	askID, account []byte
	asked          int64
	askGot         sql.NullInt64
	a              requests.Ask
}

func (x *row) request() []any {
	return []any{&x.id, &x.kind, &x.tmdb, &x.season, &x.r.Title, &x.year, &x.r.PosterPath, &x.age, &x.state, &x.r.Reason, &x.created, &x.decided, &x.got}
}

func (x *row) ask() []any { return []any{&x.askID, &x.account, &x.a.Note, &x.asked, &x.askGot} }

func moment(n sql.NullInt64) *time.Time {
	if !n.Valid {
		return nil
	}
	t := time.UnixMilli(n.Int64).UTC()
	return &t
}

func (x *row) finish() (err error) {
	if x.r.ID, err = id.FromBytes(x.id); err != nil {
		return err
	}
	x.r.Ref = catalog.WorkRef{Kind: catalog.Kind(x.kind), TMDB: x.tmdb, Season: x.season}
	x.r.Year, x.r.State = int(x.year.Int64), requests.State(x.state)
	if x.age.Valid {
		n := int(x.age.Int64)
		x.r.AgeMin = &n
	}
	x.r.CreatedAt, x.r.DecidedAt, x.r.ArrivedAt = time.UnixMilli(x.created).UTC(), moment(x.decided), moment(x.got)
	if x.askID == nil {
		return nil
	}
	if x.a.ID, err = id.FromBytes(x.askID); err != nil {
		return err
	}
	if x.a.Account, err = id.FromBytes(x.account); err != nil {
		return err
	}
	x.a.AskedAt, x.a.ArrivedAt = time.UnixMilli(x.asked).UTC(), moment(x.askGot)
	return nil
}

func ms(t time.Time) int64 { return t.UnixMilli() }

// Ask joins the open request of a work, or opens it.
func (s *Store) Ask(ctx context.Context, r requests.Request, a requests.Ask, accept bool, l requests.Limits) (requests.Outcome, error) {
	var out requests.Outcome
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		out = requests.Outcome{}
		var open row
		err := tx.QueryRowContext(ctx, `SELECT `+requestCols+` FROM title_requests r WHERE r.kind = ? AND r.tmdb_id = ? AND r.season = ? AND `+isOpen,
			string(r.Ref.Kind), r.Ref.TMDB, r.Ref.Season).Scan(open.request()...)
		found := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if found {
			if err := open.finish(); err != nil {
				return err
			}
		}
		others := 0
		if found {
			var mine row
			err := tx.QueryRowContext(ctx, `SELECT `+askCols+` FROM title_request_askers a WHERE a.request_id = ? AND a.account_id = ? AND a.withdrawn_at IS NULL AND a.arrived_at IS NULL`,
				open.id, a.Account.Bytes()).Scan(mine.ask()...)
			if err == nil {
				mine.id = open.id
				if err := mine.finish(); err != nil {
					return err
				}
				out.Mine = requests.Mine{Request: open.r, Ask: mine.a}
				if !accept || open.r.State == requests.Accepted {
					return nil
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM title_request_askers WHERE request_id = ? AND account_id <> ? AND withdrawn_at IS NULL`,
				open.id, a.Account.Bytes()).Scan(&others); err != nil {
				return err
			}
		} else if !accept {
			var refused bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM title_requests r JOIN title_request_askers a ON a.request_id = r.id
WHERE a.account_id = ? AND r.kind = ? AND r.tmdb_id = ? AND r.season = ? AND r.state = 'refused' AND r.decided_at > ?)`,
				a.Account.Bytes(), string(r.Ref.Kind), r.Ref.TMDB, r.Ref.Season, ms(a.AskedAt.Add(-requests.AgainAfter))).Scan(&refused); err != nil {
				return err
			}
			if refused {
				return requests.ErrRefused
			}
		}
		// Accepted already for someone who still waits: this one is too, and takes no place among those waiting for an answer.
		joined := found && open.r.State == requests.Accepted && others > 0
		if err := within(ctx, tx, a, l, joined || accept); err != nil {
			return err
		}
		if !found {
			state, decided := requests.Pending, any(nil)
			if accept {
				state, decided = requests.Accepted, ms(a.AskedAt)
			}
			var age any
			if r.AgeMin != nil {
				age = *r.AgeMin
			}
			var year any
			if r.Year > 0 {
				year = r.Year
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO title_requests (id, kind, tmdb_id, season, title, year, poster_path, age_min, state, created_at, decided_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID.Bytes(), string(r.Ref.Kind), r.Ref.TMDB, r.Ref.Season, r.Title, year, r.PosterPath, age, string(state), ms(r.CreatedAt), decided); err != nil {
				return err
			}
			open.id, out.News = r.ID.Bytes(), !accept
		} else {
			switch {
			case accept && open.r.State == requests.Pending:
				if out.Told, err = askersOf(ctx, tx, open.id, a.Account); err != nil {
					return err
				}
				_, err = tx.ExecContext(ctx, `UPDATE title_requests SET state = 'accepted', reason = '', decided_at = ? WHERE id = ?`, ms(a.AskedAt), open.id)
			case !accept && others == 0:
				// Everyone had given up: it is a new request to answer, whatever was said of the old one.
				out.News = true
				_, err = tx.ExecContext(ctx, `UPDATE title_requests SET state = 'pending', reason = '', decided_at = NULL, created_at = ? WHERE id = ?`, ms(a.AskedAt), open.id)
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO title_request_askers (id, request_id, account_id, note, asked_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (request_id, account_id) DO UPDATE SET note = excluded.note, asked_at = excluded.asked_at, withdrawn_at = NULL, arrived_at = NULL`,
			a.ID.Bytes(), open.id, a.Account.Bytes(), a.Note, ms(a.AskedAt)); err != nil {
			return err
		}
		var now row
		if err := tx.QueryRowContext(ctx, `SELECT `+requestCols+`, `+askCols+` FROM title_requests r JOIN title_request_askers a ON a.request_id = r.id
WHERE r.id = ? AND a.account_id = ?`, open.id, a.Account.Bytes()).Scan(append(now.request(), now.ask()...)...); err != nil {
			return err
		}
		if err := now.finish(); err != nil {
			return err
		}
		out.Mine = requests.Mine{Request: now.r, Ask: now.a}
		return nil
	})
	if err != nil {
		return requests.Outcome{}, err
	}
	return out, nil
}

// within checks what one account may ask; answered: this one waits for no answer.
func within(ctx context.Context, tx *sql.Tx, a requests.Ask, l requests.Limits, answered bool) error {
	var n int
	if l.PerDay > 0 {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM title_request_askers WHERE account_id = ? AND asked_at > ?`,
			a.Account.Bytes(), ms(a.AskedAt.Add(-24*time.Hour))).Scan(&n); err != nil {
			return err
		}
		if n >= l.PerDay {
			return requests.ErrTooMany
		}
	}
	if l.Waiting > 0 && !answered {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM title_request_askers a JOIN title_requests r ON r.id = a.request_id
WHERE a.account_id = ? AND a.withdrawn_at IS NULL AND a.arrived_at IS NULL AND r.state = 'pending' AND r.arrived_at IS NULL`, a.Account.Bytes()).Scan(&n); err != nil {
			return err
		}
		if n >= l.Waiting {
			return requests.ErrLimit
		}
	}
	return nil
}

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

// askersOf lists who asks for a request, but one account.
func askersOf(ctx context.Context, q querier, request []byte, but id.ID) ([]requests.Ask, error) {
	all, err := asked(ctx, q, `r.id = ? AND a.account_id <> ?`, "", request, but.Bytes())
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return all[0].Askers, nil
}

// asked lists requests with those who still ask for them.
func asked(ctx context.Context, q querier, where, order string, args ...any) ([]requests.Asked, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+requestCols+`, `+askCols+`, c.display_name, c.color
FROM title_requests r JOIN title_request_askers a ON a.request_id = r.id AND a.withdrawn_at IS NULL JOIN accounts c ON c.id = a.account_id
WHERE `+where+` ORDER BY `+order+`r.id, a.asked_at, a.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []requests.Asked
	for rows.Next() {
		var x row
		if err := rows.Scan(append(append(x.request(), x.ask()...), &x.a.Name, &x.a.Color)...); err != nil {
			return nil, err
		}
		if err := x.finish(); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].ID != x.r.ID {
			out = append(out, requests.Asked{Request: x.r})
		}
		last := &out[len(out)-1]
		last.Askers = append(last.Askers, x.a)
	}
	return out, rows.Err()
}

// Withdraw takes an account out of a request.
func (s *Store) Withdraw(ctx context.Context, account, ask id.ID, at time.Time) (bool, error) {
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE title_request_askers SET withdrawn_at = ? WHERE id = ? AND account_id = ? AND withdrawn_at IS NULL`,
			ms(at), ask.Bytes(), account.Bytes())
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n > 0, err
}

// Of lists what an account asks for, the latest first.
func (s *Store) Of(ctx context.Context, account id.ID, limit int) ([]requests.Mine, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+requestCols+`, `+askCols+` FROM title_request_askers a JOIN title_requests r ON r.id = a.request_id
WHERE a.account_id = ? AND a.withdrawn_at IS NULL ORDER BY a.asked_at DESC, a.id DESC LIMIT ?`, account.Bytes(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []requests.Mine
	for rows.Next() {
		var x row
		if err := rows.Scan(append(x.request(), x.ask()...)...); err != nil {
			return nil, err
		}
		if err := x.finish(); err != nil {
			return nil, err
		}
		out = append(out, requests.Mine{Request: x.r, Ask: x.a})
	}
	return out, rows.Err()
}

// All lists those someone still asks for: what waits for an answer first, then the latest.
func (s *Store) All(ctx context.Context, limit int) ([]requests.Asked, error) {
	const first = `r.state = 'pending' AND r.arrived_at IS NULL DESC, r.created_at DESC, r.id`
	return asked(ctx, s.db.Reader(), `r.id IN (SELECT r.id FROM title_requests r
WHERE EXISTS (SELECT 1 FROM title_request_askers a WHERE a.request_id = r.id AND a.withdrawn_at IS NULL) ORDER BY `+first+` LIMIT ?)`,
		strings.TrimSuffix(first, "r.id"), limit)
}

// Waiting lists the open requests someone still waits for.
func (s *Store) Waiting(ctx context.Context) ([]requests.Asked, error) {
	return asked(ctx, s.db.Reader(), isOpen+` AND a.arrived_at IS NULL`, "")
}

// Decide answers a request.
func (s *Store) Decide(ctx context.Context, request id.ID, st requests.State, reason string, at time.Time) (r requests.Asked, changed bool, err error) {
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		list, err := asked(ctx, tx, `r.id = ?`, "", request.Bytes())
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return requests.ErrNotFound
		}
		r = list[0]
		if r.ArrivedAt != nil {
			return requests.ErrClosed
		}
		if changed = r.State != st; !changed {
			// The same answer: only its word may be put right.
			_, err := tx.ExecContext(ctx, `UPDATE title_requests SET reason = ? WHERE id = ?`, reason, request.Bytes())
			r.Reason = reason
			return err
		}
		if r.State == requests.Refused {
			var other bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM title_requests r WHERE r.kind = ? AND r.tmdb_id = ? AND r.season = ? AND `+isOpen+`)`,
				string(r.Ref.Kind), r.Ref.TMDB, r.Ref.Season).Scan(&other); err != nil {
				return err
			}
			if other {
				return requests.ErrOpenAgain
			}
		}
		at = time.UnixMilli(ms(at)).UTC()
		r.State, r.Reason, r.DecidedAt = st, reason, &at
		_, err = tx.ExecContext(ctx, `UPDATE title_requests SET state = ?, reason = ?, decided_at = ? WHERE id = ?`, string(st), reason, ms(at), request.Bytes())
		return err
	})
	if err != nil {
		return requests.Asked{}, false, err
	}
	return r, changed, nil
}

// Arrived notes that an asker can open the title.
func (s *Store) Arrived(ctx context.Context, ask id.ID, at time.Time) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE title_request_askers SET arrived_at = ? WHERE id = ? AND arrived_at IS NULL`, ms(at), ask.Bytes())
	return err
}

// Close closes the requests whose askers all have their title (a disabled account holds none open), and
// forgets those that ended before a moment, or that nobody has any more.
func (s *Store) Close(ctx context.Context, at, forget time.Time) (int, error) {
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE title_requests AS r SET arrived_at = ? WHERE `+isOpen+`
  AND EXISTS (SELECT 1 FROM title_request_askers a WHERE a.request_id = r.id AND a.withdrawn_at IS NULL AND a.arrived_at IS NOT NULL)
  AND NOT EXISTS (SELECT 1 FROM title_request_askers a JOIN accounts c ON c.id = a.account_id AND c.state <> 'disabled'
                  WHERE a.request_id = r.id AND a.withdrawn_at IS NULL AND a.arrived_at IS NULL)`, ms(at))
		if err != nil {
			return err
		}
		if n, err = res.RowsAffected(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM title_requests AS r WHERE r.arrived_at < ?1 OR (r.state = 'refused' AND r.decided_at < ?1)
  OR NOT EXISTS (SELECT 1 FROM title_request_askers a WHERE a.request_id = r.id AND (a.withdrawn_at IS NULL OR a.withdrawn_at >= ?1))`, ms(forget))
		return err
	})
	return int(n), err
}

// Poster is the image of a requested work.
func (s *Store) Poster(ctx context.Context, ref catalog.WorkRef) (string, error) {
	var p string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT poster_path FROM title_requests WHERE kind = ? AND tmdb_id = ? AND poster_path <> '' ORDER BY created_at DESC LIMIT 1`,
		string(ref.Kind), ref.TMDB).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return p, err
}

// Purge forgets every request.
func (s *Store) Purge(ctx context.Context) error {
	_, err := s.db.Writer().ExecContext(ctx, `DELETE FROM title_requests`)
	return err
}
