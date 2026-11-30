package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// SaveHealth keeps the summary of a session's measures (ADR 0040).
func (s *Store) SaveHealth(ctx context.Context, sessionID id.ID, h playback.Health) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO playback_health
	(session_id, samples, tp_n, tp_min, tp_sum, tp_low, needed_bps, buffer_min, speed_n, speed_min, speed_sum, waits, waits_behind, updated_at)
	SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14 WHERE EXISTS (SELECT 1 FROM playback_sessions WHERE id = ?1)
ON CONFLICT (session_id) DO UPDATE SET samples = excluded.samples, tp_n = excluded.tp_n, tp_min = excluded.tp_min, tp_sum = excluded.tp_sum,
	tp_low = excluded.tp_low, needed_bps = excluded.needed_bps, buffer_min = excluded.buffer_min, speed_n = excluded.speed_n,
	speed_min = excluded.speed_min, speed_sum = excluded.speed_sum, waits = excluded.waits, waits_behind = excluded.waits_behind,
	updated_at = excluded.updated_at`,
			sessionID.Bytes(), h.Samples, h.TpN, h.TpMin, h.TpSum, h.TpLow, h.NeededBps, h.BufferMin, h.SpeedN, h.SpeedMin, h.SpeedSum,
			h.Waits, h.WaitsBehind, h.UpdatedAt.UnixMilli())
		return err
	})
}

// Health returns a session's summary; false when none was kept.
func (s *Store) Health(ctx context.Context, sessionID id.ID) (playback.Health, bool, error) {
	var h playback.Health
	var at int64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT samples, tp_n, tp_min, tp_sum, tp_low, needed_bps, buffer_min, speed_n, speed_min, speed_sum,
	waits, waits_behind, updated_at FROM playback_health WHERE session_id = ?`, sessionID.Bytes()).
		Scan(&h.Samples, &h.TpN, &h.TpMin, &h.TpSum, &h.TpLow, &h.NeededBps, &h.BufferMin, &h.SpeedN, &h.SpeedMin, &h.SpeedSum,
			&h.Waits, &h.WaitsBehind, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return playback.Health{}, false, nil
	}
	if err != nil {
		return playback.Health{}, false, err
	}
	h.UpdatedAt = time.UnixMilli(at).UTC()
	return h, true, nil
}

// PurgeHealth forgets every summary: the module is purged.
func (s *Store) PurgeHealth(ctx context.Context) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM playback_health`)
		return err
	})
}
