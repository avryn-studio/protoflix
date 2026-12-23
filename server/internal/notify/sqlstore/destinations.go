package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/notify/outside"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
)

// Destinations implements outside.Store (migration 00081); addresses and tokens
// are sealed with the server's secret key.
type Destinations struct {
	db  *sqlitedb.DB
	box *secretbox.Box
}

// NewDestinations returns the destinations over db, sealed by box.
func NewDestinations(db *sqlitedb.DB, box *secretbox.Box) *Destinations {
	return &Destinations{db: db, box: box}
}

var _ outside.Store = (*Destinations)(nil)

const destinationColumns = `id, kind, name, events, local_network, enabled, config_sealed, revision, error_code, error_at, last_sent_at, created_at`

func destinationAD(d id.ID) []byte {
	return secretbox.AD("notify_destinations", "config_sealed", d.Bytes())
}

func (s *Destinations) scan(row interface{ Scan(...any) error }) (outside.Destination, error) {
	var d outside.Destination
	var did, sealed []byte
	var events string
	var errAt, sentAt sql.NullInt64
	var created int64
	if err := row.Scan(&did, &d.Kind, &d.Name, &events, &d.Local, &d.Enabled, &sealed, &d.Revision, &d.ErrorCode, &errAt, &sentAt, &created); err != nil {
		return d, err
	}
	var err error
	if d.ID, err = id.FromBytes(did); err != nil {
		return d, err
	}
	if err := json.Unmarshal([]byte(events), &d.Events); err != nil {
		return d, err
	}
	plain, err := s.box.Open(sealed, destinationAD(d.ID))
	if err != nil || json.Unmarshal(plain, &d.Secret) != nil {
		d.Secret, d.Unreadable = outside.Secret{}, true // to be given again; the rest stays readable
	}
	d.ErrorAt, d.LastSentAt, d.CreatedAt = timeOf(errAt), timeOf(sentAt), time.UnixMilli(created).UTC()
	return d, nil
}

func timeOf(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}

func msOf(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMilli()
}

func (s *Destinations) write(d outside.Destination) (events string, sealed []byte, err error) {
	ev, err := json.Marshal(d.Events)
	if err != nil {
		return "", nil, err
	}
	plain, err := json.Marshal(d.Secret)
	if err != nil {
		return "", nil, err
	}
	sealed, err = s.box.Seal(plain, destinationAD(d.ID))
	return string(ev), sealed, err
}

// List returns every destination, oldest first.
func (s *Destinations) List(ctx context.Context) ([]outside.Destination, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+destinationColumns+` FROM notify_destinations ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []outside.Destination
	for rows.Next() {
		d, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Get returns one destination.
func (s *Destinations) Get(ctx context.Context, destination id.ID) (outside.Destination, error) {
	d, err := s.scan(s.db.Reader().QueryRowContext(ctx, `SELECT `+destinationColumns+` FROM notify_destinations WHERE id = ?`, destination.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return d, outside.ErrNotFound
	}
	return d, err
}

// Create keeps a new destination.
func (s *Destinations) Create(ctx context.Context, d outside.Destination) error {
	events, sealed, err := s.write(d)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `INSERT INTO notify_destinations (`+destinationColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID.Bytes(), string(d.Kind), d.Name, events, d.Local, d.Enabled, sealed, d.Revision, d.ErrorCode, msOf(d.ErrorAt), msOf(d.LastSentAt), d.CreatedAt.UnixMilli())
	return err
}

// Update replaces a destination still at the revision read.
func (s *Destinations) Update(ctx context.Context, d outside.Destination) (bool, error) {
	events, sealed, err := s.write(d)
	if err != nil {
		return false, err
	}
	return s.exec(ctx, `UPDATE notify_destinations SET name = ?, events = ?, local_network = ?, enabled = ?, config_sealed = ?, error_code = ?, error_at = ?,
		revision = revision + 1 WHERE id = ? AND revision = ?`,
		d.Name, events, d.Local, d.Enabled, sealed, d.ErrorCode, msOf(d.ErrorAt), d.ID.Bytes(), d.Revision)
}

// Delete forgets a destination.
func (s *Destinations) Delete(ctx context.Context, destination id.ID) error {
	_, err := s.exec(ctx, `DELETE FROM notify_destinations WHERE id = ?`, destination.Bytes())
	return err
}

// SetAside keeps why nothing goes to a destination any more.
func (s *Destinations) SetAside(ctx context.Context, destination id.ID, revision int64, code string, at time.Time) (bool, error) {
	return s.exec(ctx, `UPDATE notify_destinations SET error_code = ?, error_at = ? WHERE id = ? AND revision = ? AND error_code = ''`,
		code, at.UnixMilli(), destination.Bytes(), revision)
}

// Sent keeps when something last arrived there.
func (s *Destinations) Sent(ctx context.Context, destination id.ID, revision int64, at time.Time) error {
	_, err := s.exec(ctx, `UPDATE notify_destinations SET last_sent_at = ?, error_code = '', error_at = NULL WHERE id = ? AND revision = ?`,
		at.UnixMilli(), destination.Bytes(), revision)
	return err
}

// exec runs one statement and says whether it changed a row.
func (s *Destinations) exec(ctx context.Context, q string, args ...any) (changed bool, err error) {
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		changed = n > 0
		return err
	})
	return changed, err
}
