package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/remote"
	"protoflix/server/internal/sqlitedb"
)

// System implements remote.SystemStore (migration 00091), the keys sealed.
type System struct {
	db  *sqlitedb.DB
	box *secretbox.Box
}

// NewSystem returns a store sealing with box.
func NewSystem(db *sqlitedb.DB, box *secretbox.Box) *System { return &System{db: db, box: box} }

var _ remote.SystemStore = (*System)(nil)

func systemAD(device id.ID) []byte {
	return secretbox.AD("tv_system_remotes", "credential_sealed", device.Bytes())
}

// SystemKeys lists the pairings; one the server's key no longer opens is left out, and made again.
func (s *System) SystemKeys(ctx context.Context) ([]remote.SystemKey, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT device_id, address, credential_sealed FROM tv_system_remotes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []remote.SystemKey
	for rows.Next() {
		var dev, sealed []byte
		var k remote.SystemKey
		if err := rows.Scan(&dev, &k.Address, &sealed); err != nil {
			return nil, err
		}
		if k.Device, err = id.FromBytes(dev); err != nil {
			return nil, err
		}
		if k.Credential, err = s.box.Open(sealed, systemAD(k.Device)); err != nil {
			continue
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// SaveSystemKey keeps a pairing, in place of the TV's last one.
func (s *System) SaveSystemKey(ctx context.Context, k remote.SystemKey, at time.Time) error {
	sealed, err := s.box.Seal(k.Credential, systemAD(k.Device))
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO tv_system_remotes (device_id, address, credential_sealed, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (device_id) DO UPDATE SET address = excluded.address, credential_sealed = excluded.credential_sealed`,
			k.Device.Bytes(), k.Address, sealed, at.UnixMilli())
		return err
	})
}

// DropSystemKey forgets a pairing.
func (s *System) DropSystemKey(ctx context.Context, device id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM tv_system_remotes WHERE device_id = ?`, device.Bytes())
		return err
	})
}
