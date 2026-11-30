// Package sqlstore keeps the music player's queues, settings, feedback and
// plays in SQLite (migration 00054, ADR 0057).
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"protoflix/server/internal/musicplayer"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Bounds of what is kept of an account's plays.
const (
	playsKept = 5000
	playsLife = 365 * 24 * time.Hour
)

// Store implements musicplayer.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a store over db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ musicplayer.Store = (*Store)(nil)

func scanQueue(sc interface{ Scan(...any) error }) (musicplayer.Stored, error) {
	var st musicplayer.Stored
	var acc, dev []byte
	var state string
	var updated int64
	if err := sc.Scan(&acc, &dev, &st.Version, &state, &st.PositionItem, &st.PositionMs, &updated, &st.DeviceName); err != nil {
		return st, err
	}
	var err error
	if st.Account, err = id.FromBytes(acc); err != nil {
		return st, err
	}
	if st.Device, err = id.FromBytes(dev); err != nil {
		return st, err
	}
	if err := json.Unmarshal([]byte(state), &st.Queue); err != nil {
		return st, fmt.Errorf("music queue: %w", err)
	}
	st.UpdatedAt = time.UnixMilli(updated).UTC()
	return st, nil
}

const queueSelect = `SELECT q.account_id, q.device_id, q.version, q.state, q.position_item, q.position_ms, q.updated_at, coalesce(d.name, '')
FROM music_queues q LEFT JOIN devices d ON d.id = q.device_id`

// Queue reads a device's queue.
func (s *Store) Queue(ctx context.Context, account, device id.ID) (musicplayer.Stored, bool, error) {
	st, err := scanQueue(s.db.Reader().QueryRowContext(ctx, queueSelect+` WHERE q.account_id = ? AND q.device_id = ?`, account.Bytes(), device.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return musicplayer.Stored{}, false, nil
	}
	return st, err == nil, err
}

// SaveQueue writes a queue and its position.
func (s *Store) SaveQueue(ctx context.Context, st musicplayer.Stored) error {
	state, err := json.Marshal(st.Queue)
	if err != nil {
		return err
	}
	_, err = s.db.Writer().ExecContext(ctx, `INSERT INTO music_queues (account_id, device_id, version, state, position_item, position_ms, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (account_id, device_id) DO UPDATE SET version = excluded.version, state = excluded.state,
    position_item = excluded.position_item, position_ms = excluded.position_ms, updated_at = excluded.updated_at`,
		st.Account.Bytes(), st.Device.Bytes(), st.Version, string(state), st.PositionItem, st.PositionMs, st.UpdatedAt.UnixMilli())
	return err
}

// SavePosition keeps where the current song is, alone.
func (s *Store) SavePosition(ctx context.Context, account, device id.ID, itemID string, ms int64, now time.Time) error {
	res, err := s.db.Writer().ExecContext(ctx, `UPDATE music_queues SET position_item = ?, position_ms = ?, updated_at = ?
WHERE account_id = ? AND device_id = ?`, itemID, ms, now.UnixMilli(), account.Bytes(), device.Bytes())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return musicplayer.ErrNoQueue
	}
	return nil
}

// Queues lists an account's queues, the latest first.
func (s *Store) Queues(ctx context.Context, account id.ID) ([]musicplayer.Stored, error) {
	rows, err := s.db.Reader().QueryContext(ctx, queueSelect+` WHERE q.account_id = ? ORDER BY q.updated_at DESC LIMIT 50`, account.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []musicplayer.Stored
	for rows.Next() {
		st, err := scanQueue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// AccountDevice says whether a device, not revoked, has a session of the account.
func (s *Store) AccountDevice(ctx context.Context, account, device id.ID) (string, bool, error) {
	var name string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT d.name FROM devices d
WHERE d.id = ? AND d.revoked_at IS NULL AND EXISTS (SELECT 1 FROM account_sessions s WHERE s.device_id = d.id AND s.account_id = ? AND s.state <> 'revoked')`,
		device.Bytes(), account.Bytes()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return name, err == nil, err
}

// Settings reads an account's defaults.
func (s *Store) Settings(ctx context.Context, account id.ID) (musicplayer.AccountSettings, bool, error) {
	var raw string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT settings FROM music_settings WHERE account_id = ?`, account.Bytes()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return musicplayer.AccountSettings{}, false, nil
	}
	if err != nil {
		return musicplayer.AccountSettings{}, false, err
	}
	set := musicplayer.DefaultSettings()
	if err := json.Unmarshal([]byte(raw), &set); err != nil {
		return musicplayer.DefaultSettings(), false, nil
	}
	return set, true, nil
}

// SaveSettings writes an account's defaults.
func (s *Store) SaveSettings(ctx context.Context, account id.ID, set musicplayer.AccountSettings, now time.Time) error {
	raw, err := json.Marshal(set)
	if err != nil {
		return err
	}
	_, err = s.db.Writer().ExecContext(ctx, `INSERT INTO music_settings (account_id, settings, updated_at) VALUES (?, ?, ?)
ON CONFLICT (account_id) DO UPDATE SET settings = excluded.settings, updated_at = excluded.updated_at`, account.Bytes(), string(raw), now.UnixMilli())
	return err
}

// SetFeedback keeps a like or a refusal; one replaces the other.
func (s *Store) SetFeedback(ctx context.Context, account id.ID, f musicplayer.Feedback) error {
	meta, err := json.Marshal(f.Song)
	if err != nil {
		return err
	}
	_, err = s.db.Writer().ExecContext(ctx, `INSERT INTO music_feedback (account_id, song, kind, meta, created_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (account_id, song) DO UPDATE SET kind = excluded.kind, meta = excluded.meta, created_at = excluded.created_at`,
		account.Bytes(), f.Song.Key(), f.Kind, string(meta), f.At.UnixMilli())
	return err
}

// DeleteFeedback takes a like or a refusal back.
func (s *Store) DeleteFeedback(ctx context.Context, account id.ID, song, kind string) error {
	_, err := s.db.Writer().ExecContext(ctx, `DELETE FROM music_feedback WHERE account_id = ? AND song = ? AND kind = ?`, account.Bytes(), song, kind)
	return err
}

// Feedback lists an account's likes or refusals, the latest first.
func (s *Store) Feedback(ctx context.Context, account id.ID, kind string, limit int) ([]musicplayer.Feedback, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT meta, created_at FROM music_feedback WHERE account_id = ? AND kind = ?
ORDER BY created_at DESC LIMIT ?`, account.Bytes(), kind, int64(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []musicplayer.Feedback
	for rows.Next() {
		var meta string
		var at int64
		if err := rows.Scan(&meta, &at); err != nil {
			return nil, err
		}
		f := musicplayer.Feedback{Kind: kind, At: time.UnixMilli(at).UTC()}
		if json.Unmarshal([]byte(meta), &f.Song) != nil {
			continue
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FeedbackOf answers the kind of the songs that have one.
func (s *Store) FeedbackOf(ctx context.Context, account id.ID, songs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(songs) == 0 {
		return out, nil
	}
	list, _ := json.Marshal(songs)
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT song, kind FROM music_feedback WHERE account_id = ?
AND song IN (SELECT value FROM json_each(?))`, account.Bytes(), string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var song, kind string
		if err := rows.Scan(&song, &kind); err != nil {
			return nil, err
		}
		out[song] = kind
	}
	return out, rows.Err()
}

// AddPlays keeps plays, and forgets the oldest beyond a year or 5000.
func (s *Store) AddPlays(ctx context.Context, account id.ID, plays []musicplayer.Play) error {
	if len(plays) == 0 {
		return nil
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, p := range plays {
			skipped := 0
			if p.Skipped {
				skipped = 1
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO music_plays (account_id, song, artist, played_ms, skipped, at) VALUES (?, ?, ?, ?, ?, ?)`,
				account.Bytes(), p.Song, strings.TrimSpace(p.Artist), max(p.PlayedMs, 0), skipped, p.At.UnixMilli()); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM music_plays WHERE account_id = ? AND (at < ? OR id NOT IN
    (SELECT id FROM music_plays WHERE account_id = ? ORDER BY at DESC, id DESC LIMIT ?))`,
			account.Bytes(), time.Now().Add(-playsLife).UnixMilli(), account.Bytes(), playsKept)
		return err
	})
}

// Plays lists an account's plays, the latest first.
func (s *Store) Plays(ctx context.Context, account id.ID, limit int) ([]musicplayer.Play, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT song, artist, played_ms, skipped, at FROM music_plays WHERE account_id = ?
ORDER BY at DESC, id DESC LIMIT ?`, account.Bytes(), int64(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []musicplayer.Play
	for rows.Next() {
		var p musicplayer.Play
		var skipped int
		var at int64
		if err := rows.Scan(&p.Song, &p.Artist, &p.PlayedMs, &skipped, &at); err != nil {
			return nil, err
		}
		p.Skipped, p.At = skipped == 1, time.UnixMilli(at).UTC()
		out = append(out, p)
	}
	return out, rows.Err()
}

// FirstPlay is when the account's first play kept was.
func (s *Store) FirstPlay(ctx context.Context, account id.ID) (time.Time, bool, error) {
	var at sql.NullInt64
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT min(at) FROM music_plays WHERE account_id = ?`, account.Bytes()).Scan(&at); err != nil {
		return time.Time{}, false, err
	}
	if !at.Valid {
		return time.Time{}, false, nil
	}
	return time.UnixMilli(at.Int64).UTC(), true, nil
}
