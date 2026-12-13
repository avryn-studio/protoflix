// Package sqlstore implements playback.Store on the embedded SQLite
// database.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// Store is the SQLite playback store.
type Store struct {
	db *sqlitedb.DB
	q  *dbgen.Queries
}

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, q: dbgen.New()} }

var _ playback.Store = (*Store)(nil)

func b(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// Create stores a new session.
func (s *Store) Create(ctx context.Context, r playback.Record) error {
	var dev []byte
	if r.DeviceID != nil {
		dev = r.DeviceID.Bytes()
	}
	now := r.StartedAt.UnixMilli()
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.InsertPlaybackSession(ctx, tx, dbgen.InsertPlaybackSessionParams{ID: r.ID.Bytes(), AccountID: r.AccountID.Bytes(),
			DeviceID: dev, ItemID: r.ItemID.Bytes(), VersionID: r.VersionID.Bytes(), FileID: r.FileID.Bytes(), Mode: string(r.Mode),
			Plan: playback.MarshalPlan(r.Plan), Network: r.Network, PositionMs: r.PositionMs, DurationMs: r.DurationMs,
			StartedAt: now, LastActivityAt: now})
	})
}

// Get loads a session.
func (s *Store) Get(ctx context.Context, sessionID id.ID) (playback.Record, error) {
	row, err := s.q.GetPlaybackSession(ctx, s.db.Reader(), sessionID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return playback.Record{}, playback.ErrNotFound
	}
	if err != nil {
		return playback.Record{}, err
	}
	return recordOf(row)
}

func recordOf(row dbgen.PlaybackSession) (playback.Record, error) {
	var err error
	r := playback.Record{Mode: playback.Mode(row.Mode), State: row.State, Network: row.Network, PositionMs: row.PositionMs,
		DurationMs: row.DurationMs, Completed: row.Completed == 1, ProgressSavedAt: time.UnixMilli(row.ProgressSavedAt).UTC(),
		StartedAt: time.UnixMilli(row.StartedAt).UTC(), LastActivity: time.UnixMilli(row.LastActivityAt).UTC()}
	if err := json.Unmarshal([]byte(row.Plan), &r.Plan); err != nil {
		return playback.Record{}, err
	}
	for _, p := range []struct {
		dst *id.ID
		src []byte
	}{{&r.ID, row.ID}, {&r.AccountID, row.AccountID}, {&r.ItemID, row.ItemID}, {&r.VersionID, row.VersionID}, {&r.FileID, row.FileID}} {
		if *p.dst, err = id.FromBytes(p.src); err != nil {
			return playback.Record{}, err
		}
	}
	if len(row.DeviceID) == 16 {
		d, _ := id.FromBytes(row.DeviceID)
		r.DeviceID = &d
	}
	if row.EndedAt.Valid {
		t := time.UnixMilli(row.EndedAt.Int64).UTC()
		r.EndedAt = &t
	}
	return r, nil
}

// File returns what the media endpoint serves.
func (s *Store) File(ctx context.Context, sessionID id.ID) (playback.FileRef, error) {
	row, err := s.q.PlaybackFileOfSession(ctx, s.db.Reader(), sessionID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return playback.FileRef{}, playback.ErrNotFound
	}
	if err != nil {
		return playback.FileRef{}, err
	}
	f := playback.FileRef{Ended: row.EndedAt.Valid || row.AccountState != "active" || row.DeviceAllowed == 0, LastActivity: time.UnixMilli(row.LastActivityAt).UTC(), Root: row.RootPath,
		RelPath: row.RelPath, Size: row.SizeBytes, MTime: row.Mtime, Present: row.Presence == "present", Online: row.SourceState == "online"}
	if f.SessionID, err = id.FromBytes(row.ID); err != nil {
		return f, err
	}
	f.AccountID, err = id.FromBytes(row.AccountID)
	return f, err
}

// LiveConversions lists the conversions an account holds, oldest activity first.
func (s *Store) LiveConversions(ctx context.Context, accountID id.ID, since time.Time) ([]playback.HeldConversion, error) {
	rows, err := s.q.LiveConversionsOfAccount(ctx, s.db.Reader(), dbgen.LiveConversionsOfAccountParams{AccountID: accountID.Bytes(), Since: since.UnixMilli()})
	if err != nil {
		return nil, err
	}
	out := make([]playback.HeldConversion, 0, len(rows))
	for _, row := range rows {
		var h playback.HeldConversion
		if h.SessionID, err = id.FromBytes(row.ID); err != nil {
			return nil, err
		}
		if len(row.DeviceID) > 0 {
			d, err := id.FromBytes(row.DeviceID)
			if err != nil {
				return nil, err
			}
			h.DeviceID = &d
		}
		out = append(out, h)
	}
	return out, nil
}

// Touch records activity (at most every 15 s, to spare the writer).
func (s *Store) Touch(ctx context.Context, sessionID id.ID, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.TouchPlaybackSession(ctx, tx, dbgen.TouchPlaybackSessionParams{Now: now.UnixMilli(), ID: sessionID.Bytes()})
	})
}

// Progress applies a newer event, the durable progress and the history.
func (s *Store) Progress(ctx context.Context, r playback.Record, u playback.Update, firstCompletion bool) (bool, error) {
	applied := false
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		n, err := s.q.UpdatePlaybackProgress(ctx, tx, dbgen.UpdatePlaybackProgressParams{PositionMs: u.PositionMs, State: u.State,
			Seq: u.Seq, ClientEventAt: u.ClientEventAt.UnixMilli(), Now: u.Now.UnixMilli(), Completed: b(u.Completed),
			Saved: b(u.Save), ID: r.ID.Bytes()})
		if err != nil || n == 0 {
			return err // older event: ignored
		}
		applied = true
		if u.Save {
			if err := s.saveProgress(ctx, tx, r, u.PositionMs, u.Completed, u.Now, u.Now); err != nil {
				return err
			}
		}
		if firstCompletion {
			return s.q.InsertWatchHistory(ctx, tx, dbgen.InsertWatchHistoryParams{ID: id.New().Bytes(), AccountID: r.AccountID.Bytes(),
				ItemID: r.ItemID.Bytes(), WatchedAt: u.Now.UnixMilli()})
		}
		return nil
	})
	return applied, err
}

// saveProgress writes where the account is in the title, reached at by this
// server's clock: the latest wins, and devices do not agree on the time. A row
// dated after now was written with a device's clock ahead (until 1.3.2) and
// would win until that day: it gives way.
func (s *Store) saveProgress(ctx context.Context, tx *sql.Tx, r playback.Record, pos int64, done bool, at, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE playback_progress SET client_event_at = ? WHERE account_id = ? AND item_id = ? AND client_event_at > ?`,
		at.UnixMilli(), r.AccountID.Bytes(), r.ItemID.Bytes(), now.UnixMilli()); err != nil {
		return err
	}
	return s.q.UpsertProgress(ctx, tx, dbgen.UpsertProgressParams{AccountID: r.AccountID.Bytes(), ItemID: r.ItemID.Bytes(),
		PositionMs: pos, DurationMs: r.DurationMs, Completed: b(done), LastVersionID: r.VersionID.Bytes(),
		ClientEventAt: at.UnixMilli(), UpdatedAt: now.UnixMilli()})
}

// End closes a session and keeps its last position.
func (s *Store) End(ctx context.Context, r playback.Record, state, reason string, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.q.EndPlaybackSession(ctx, tx, dbgen.EndPlaybackSessionParams{State: state, Now: sql.NullInt64{Int64: now.UnixMilli(), Valid: true},
			Reason: reason, ID: r.ID.Bytes()}); err != nil {
			return err
		}
		if r.PositionMs == 0 && !r.Completed {
			return nil // never started: nothing to resume
		}
		if r.ProgressSavedAt.UnixMilli() == 0 {
			// The player never reported (a session prepared for the next
			// episode, then not taken): its resume point stays as it was,
			// and its date too, or the title would rise in Continue watching.
			return nil
		}
		return s.saveProgress(ctx, tx, r, r.PositionMs, r.Completed, r.PositionAt(now), now)
	})
}

// ExpireIdle ends idle sessions.
func (s *Store) ExpireIdle(ctx context.Context, idleBefore, now time.Time) ([]id.ID, error) {
	var rows [][]byte
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		rows, err = s.q.ExpireIdlePlaybackSessions(ctx, tx, dbgen.ExpireIdlePlaybackSessionsParams{
			Now: sql.NullInt64{Int64: now.UnixMilli(), Valid: true}, IdleBefore: idleBefore.UnixMilli()})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]id.ID, 0, len(rows))
	for _, r := range rows {
		sid, err := id.FromBytes(r)
		if err != nil {
			return nil, err
		}
		out = append(out, sid)
	}
	return out, nil
}

// EndOrphanRuns ends live conversions of a previous server process.
func (s *Store) EndOrphanRuns(ctx context.Context, now time.Time) (int, error) {
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = s.q.EndOrphanRuns(ctx, tx, sql.NullInt64{Int64: now.UnixMilli(), Valid: true})
		return err
	})
	return int(n), err
}

// Progress of items for an account (resume points in views).
func (s *Store) ProgressOf(ctx context.Context, accountID id.ID, items []id.ID) (map[id.ID]playback.Resume, error) {
	out := map[id.ID]playback.Resume{}
	if len(items) == 0 {
		return out, nil
	}
	hexes := make([]string, len(items))
	for i, it := range items {
		hexes[i] = hex.EncodeToString(it.Bytes())
	}
	js, _ := json.Marshal(hexes)
	rows, err := s.q.ProgressOfItems(ctx, s.db.Reader(), dbgen.ProgressOfItemsParams{AccountID: accountID.Bytes(), Items: string(js)})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		iid, err := id.FromBytes(r.ItemID)
		if err != nil {
			return nil, err
		}
		out[iid] = playback.Resume{PositionMs: r.PositionMs, DurationMs: r.DurationMs, Completed: r.Completed == 1}
	}
	return out, nil
}
