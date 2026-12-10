package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// AddRefusal keeps what a device never showed, counting it again when known.
func (s *Store) AddRefusal(ctx context.Context, deviceID id.ID, r playback.Refusal) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO device_refusals (device_id, chain, codec, bit_depth, hdr, decoder, seen_at)
	SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7 WHERE EXISTS (SELECT 1 FROM devices WHERE id = ?1)
ON CONFLICT (device_id, chain, codec, bit_depth, hdr) DO UPDATE SET times = times + 1, seen_at = excluded.seen_at,
	decoder = CASE WHEN excluded.decoder = '' THEN decoder ELSE excluded.decoder END`,
			deviceID.Bytes(), r.Chain, r.Codec, r.BitDepth, r.HDR, r.Decoder, r.SeenAt.UnixMilli())
		return err
	})
}

const refusalColumns = `chain, codec, bit_depth, hdr, decoder, seen_at, times`

func scanRefusal(rows *sql.Rows) (playback.Refusal, error) {
	var r playback.Refusal
	var at int64
	err := rows.Scan(&r.Chain, &r.Codec, &r.BitDepth, &r.HDR, &r.Decoder, &at, &r.Times)
	r.SeenAt = time.UnixMilli(at).UTC()
	return r, err
}

// Refusals returns what a device refused.
func (s *Store) Refusals(ctx context.Context, deviceID id.ID) ([]playback.Refusal, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+refusalColumns+` FROM device_refusals WHERE device_id = ? ORDER BY seen_at DESC`,
		deviceID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []playback.Refusal
	for rows.Next() {
		r, err := scanRefusal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AllRefusals returns every device's, the device last seen refusing first.
func (s *Store) AllRefusals(ctx context.Context) ([]playback.DeviceRefusals, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT r.device_id, d.name, d.client, r.chain, r.codec, r.bit_depth, r.hdr, r.decoder, r.seen_at, r.times
	FROM device_refusals r JOIN devices d ON d.id = r.device_id
	ORDER BY (SELECT max(seen_at) FROM device_refusals x WHERE x.device_id = r.device_id) DESC, r.device_id, r.seen_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []playback.DeviceRefusals
	for rows.Next() {
		var dev []byte
		var name, client string
		var r playback.Refusal
		var at int64
		if err := rows.Scan(&dev, &name, &client, &r.Chain, &r.Codec, &r.BitDepth, &r.HDR, &r.Decoder, &at, &r.Times); err != nil {
			return nil, err
		}
		r.SeenAt = time.UnixMilli(at).UTC()
		d, err := id.FromBytes(dev)
		if err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].DeviceID != d {
			out = append(out, playback.DeviceRefusals{DeviceID: d, DeviceName: name, Client: client})
		}
		out[len(out)-1].Refusals = append(out[len(out)-1].Refusals, r)
	}
	return out, rows.Err()
}

// ClearRefusals forgets what a device refused.
func (s *Store) ClearRefusals(ctx context.Context, deviceID id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM device_refusals WHERE device_id = ?`, deviceID.Bytes())
		return err
	})
}
