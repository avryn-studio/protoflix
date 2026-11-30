package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/privatespace"
)

const photoColumns = `id, account_id, file_name, content_type, size_bytes, width, height, taken_at, latitude, longitude, camera, orientation, sort_at, created_at`

func scanPhoto(sc interface{ Scan(...any) error }) (privatespace.Photo, error) {
	var p privatespace.Photo
	var pid, account []byte
	var taken sql.NullString
	var lat, lon sql.NullFloat64
	var created int64
	if err := sc.Scan(&pid, &account, &p.FileName, &p.ContentType, &p.Size, &p.Width, &p.Height, &taken, &lat, &lon,
		&p.Camera, &p.Orientation, &p.SortAt, &created); err != nil {
		return p, err
	}
	var err error
	if p.ID, err = id.FromBytes(pid); err != nil {
		return p, err
	}
	if p.Account, err = id.FromBytes(account); err != nil {
		return p, err
	}
	p.TakenAt = taken.String
	if lat.Valid && lon.Valid {
		p.Latitude, p.Longitude = &lat.Float64, &lon.Float64
	}
	p.CreatedAt = time.UnixMilli(created).UTC()
	return p, nil
}

// CreatePhoto records a photo.
func (s *Store) CreatePhoto(ctx context.Context, p privatespace.Photo) error {
	var taken any
	if p.TakenAt != "" {
		taken = p.TakenAt
	}
	var lat, lon any
	if p.Latitude != nil && p.Longitude != nil {
		lat, lon = *p.Latitude, *p.Longitude
	}
	return s.write(ctx, `INSERT INTO private_photos (`+photoColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID.Bytes(), p.Account.Bytes(), p.FileName, p.ContentType, p.Size, p.Width, p.Height, taken, lat, lon,
		p.Camera, p.Orientation, p.SortAt, p.CreatedAt.UnixMilli())
}

// Photos lists an account's, most recent first.
func (s *Store) Photos(ctx context.Context, account id.ID, offset, limit int) ([]privatespace.Photo, int, error) {
	var total int
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM private_photos WHERE account_id = ?`, account.Bytes()).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+photoColumns+` FROM private_photos WHERE account_id = ?
ORDER BY sort_at DESC, id DESC LIMIT ? OFFSET ?`, account.Bytes(), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []privatespace.Photo{}
	for rows.Next() {
		p, err := scanPhoto(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// Photo returns a photo of an account: another's is not found.
func (s *Store) Photo(ctx context.Context, account, photoID id.ID) (privatespace.Photo, error) {
	p, err := scanPhoto(s.db.Reader().QueryRowContext(ctx, `SELECT `+photoColumns+` FROM private_photos WHERE id = ? AND account_id = ?`, photoID.Bytes(), account.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return p, privatespace.ErrNotFound
	}
	return p, err
}

// DeletePhoto forgets a photo of an account.
func (s *Store) DeletePhoto(ctx context.Context, account, photoID id.ID) error {
	return s.write(ctx, `DELETE FROM private_photos WHERE id = ? AND account_id = ?`, photoID.Bytes(), account.Bytes())
}
