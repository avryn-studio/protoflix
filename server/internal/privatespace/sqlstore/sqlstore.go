// Package sqlstore keeps the private uploads in SQLite.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/privatespace"
	"protoflix/server/internal/sqlitedb"
)

// Store implements privatespace.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a Store.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

func (s *Store) write(ctx context.Context, q string, args ...any) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	})
}

// CreateUpload records an upload.
func (s *Store) CreateUpload(ctx context.Context, u privatespace.Upload) error {
	return s.write(ctx, `INSERT INTO private_uploads (id, account_id, filename, size_bytes, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID.Bytes(), u.Account.Bytes(), u.Filename, u.Size, u.CreatedAt.UnixMilli(), u.UpdatedAt.UnixMilli())
}

func scan(sc interface{ Scan(...any) error }) (privatespace.Upload, error) {
	var u privatespace.Upload
	var uid, account []byte
	var created, updated int64
	if err := sc.Scan(&uid, &account, &u.Filename, &u.Size, &created, &updated); err != nil {
		return u, err
	}
	var err error
	if u.ID, err = id.FromBytes(uid); err != nil {
		return u, err
	}
	if u.Account, err = id.FromBytes(account); err != nil {
		return u, err
	}
	u.CreatedAt, u.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return u, nil
}

const columns = `id, account_id, filename, size_bytes, created_at, updated_at`

// Upload reads an upload.
func (s *Store) Upload(ctx context.Context, uploadID id.ID) (privatespace.Upload, error) {
	u, err := scan(s.db.Reader().QueryRowContext(ctx, `SELECT `+columns+` FROM private_uploads WHERE id = ?`, uploadID.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return u, privatespace.ErrNotFound
	}
	return u, err
}

func (s *Store) list(ctx context.Context, q string, args ...any) ([]privatespace.Upload, error) {
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []privatespace.Upload{}
	for rows.Next() {
		u, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Uploads lists an account's uploads, the oldest first.
func (s *Store) Uploads(ctx context.Context, account id.ID) ([]privatespace.Upload, error) {
	return s.list(ctx, `SELECT `+columns+` FROM private_uploads WHERE account_id = ? ORDER BY created_at, id`, account.Bytes())
}

// ExpiredUploads lists the uploads untouched since a date.
func (s *Store) ExpiredUploads(ctx context.Context, before time.Time) ([]privatespace.Upload, error) {
	return s.list(ctx, `SELECT `+columns+` FROM private_uploads WHERE updated_at < ?`, before.UnixMilli())
}

// TouchUpload records that an upload went on.
func (s *Store) TouchUpload(ctx context.Context, uploadID id.ID, at time.Time) error {
	return s.write(ctx, `UPDATE private_uploads SET updated_at = ? WHERE id = ?`, at.UnixMilli(), uploadID.Bytes())
}

// DeleteUpload forgets an upload.
func (s *Store) DeleteUpload(ctx context.Context, uploadID id.ID) error {
	return s.write(ctx, `DELETE FROM private_uploads WHERE id = ?`, uploadID.Bytes())
}

// OwnFiles lists the files under an item, only within the library this account
// owns: the condition on the owner is in the query.
func (s *Store) OwnFiles(ctx context.Context, account, itemID id.ID) ([]privatespace.OwnFile, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT f.id, f.rel_path, src.root_path
FROM media_items i
JOIN libraries l ON l.id = i.library_id AND l.owner_account_id = ?
JOIN editions e ON e.item_id = i.id
JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence <> 'deleted'
JOIN library_sources src ON src.id = f.source_id
WHERE i.id = ? OR i.root_id = ?`, account.Bytes(), itemID.Bytes(), itemID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []privatespace.OwnFile
	for rows.Next() {
		var fid []byte
		var f privatespace.OwnFile
		if err := rows.Scan(&fid, &f.RelPath, &f.Root); err != nil {
			return nil, err
		}
		if f.ID, err = id.FromBytes(fid); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// MarkDeleted records that files were removed.
func (s *Store) MarkDeleted(ctx context.Context, files []id.ID, at time.Time) error {
	hexes := make([]string, len(files))
	for i, f := range files {
		hexes[i] = hexOf(f)
	}
	list, err := json.Marshal(hexes)
	if err != nil {
		return err
	}
	return s.write(ctx, `UPDATE media_files SET presence = 'deleted', updated_at = ? WHERE id IN (SELECT unhex(value) FROM json_each(?))`, at.UnixMilli(), string(list))
}

func hexOf(i id.ID) string {
	const digits = "0123456789abcdef"
	b := i.Bytes()
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}
