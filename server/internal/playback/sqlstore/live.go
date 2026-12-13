package sqlstore

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/sqlitedb/dbgen"
	"protoflix/server/internal/transcoding"
)

// Live returns the sessions still running, the latest first, with the
// tracks of their files.
func (s *Store) Live(ctx context.Context, idleBefore time.Time, limit int) ([]playback.LiveRecord, error) {
	rows, err := s.q.LivePlaybackSessions(ctx, s.db.Reader(), dbgen.LivePlaybackSessionsParams{IdleBefore: idleBefore.UnixMilli(), MaxRows: int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]playback.LiveRecord, 0, len(rows))
	files := make([]string, 0, len(rows))
	for _, row := range rows {
		r, err := recordOf(row.PlaybackSession)
		if err != nil {
			return nil, err
		}
		if row.PrivateItem == 1 {
			row.ItemKind, row.RootTitle = "private", playback.PrivateContentTitle
		}
		l := playback.LiveRecord{Record: r, AccountName: row.DisplayName, Device: row.DeviceName, Client: row.DeviceClient, Title: row.RootTitle,
			Private: row.PrivateItem == 1, Streams: map[int]playback.SourceTrack{}}
		if row.ItemKind == "episode" && row.ItemIndex.Valid {
			l.Episode = &playback.EpisodeRef{Season: int(row.SeasonNumber.Int64), Number: int(row.ItemIndex.Int64), Title: row.ItemTitle, Untitled: naming.IsDefaultTitle(row.ItemTitle)}
			series, err := id.FromBytes(row.RootItemID)
			if err != nil {
				return nil, err
			}
			l.ParentID = &series
		}
		out = append(out, l)
		files = append(files, hex.EncodeToString(r.FileID.Bytes()))
	}
	if len(out) == 0 {
		return out, nil
	}
	list, err := json.Marshal(files)
	if err != nil {
		return nil, err
	}
	streams, err := s.q.LiveStreamsOfFiles(ctx, s.db.Reader(), string(list))
	if err != nil {
		return nil, err
	}
	byFile := map[id.ID]map[int]playback.SourceTrack{}
	for _, st := range streams {
		f, err := id.FromBytes(st.FileID)
		if err != nil {
			return nil, err
		}
		if byFile[f] == nil {
			byFile[f] = map[int]playback.SourceTrack{}
		}
		byFile[f][int(st.StreamIndex)] = playback.SourceTrack{Codec: st.Codec, Profile: st.Profile, Width: int(st.Width), Height: int(st.Height),
			BitDepth: int(st.BitDepth), HDR: st.Hdr, Channels: int(st.Channels), ChannelLayout: st.ChannelLayout, Language: st.Language}
	}
	for i := range out {
		if m := byFile[out[i].FileID]; m != nil {
			out[i].Streams = m
		}
	}
	return out, nil
}

// DeviceOf is a device's name and client, empty when unknown
// (playback.DeviceNamer).
func (s *Store) DeviceOf(ctx context.Context, deviceID id.ID) (name, client string, err error) {
	err = s.db.Reader().QueryRowContext(ctx, `SELECT coalesce(name, ''), coalesce(client, '') FROM devices WHERE id = ?`, deviceID.Bytes()).Scan(&name, &client)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return name, client, err
}

// Ended returns finished sessions, the latest first, from a position.
func (s *Store) Ended(ctx context.Context, startedBefore *time.Time, idBefore []byte, limit int) ([]playback.EndedRecord, error) {
	params := dbgen.EndedPlaybackSessionsParams{MaxRows: int64(limit), BeforeID: idBefore}
	if startedBefore != nil {
		params.BeforeStarted = startedBefore.UnixMilli()
	}
	rows, err := s.q.EndedPlaybackSessions(ctx, s.db.Reader(), params)
	if err != nil {
		return nil, err
	}
	out := make([]playback.EndedRecord, 0, len(rows))
	for _, row := range rows {
		r, err := recordOf(row.PlaybackSession)
		if err != nil {
			return nil, err
		}
		if row.PrivateItem == 1 {
			row.ItemKind, row.RootTitle = "private", playback.PrivateContentTitle
		}
		e := playback.EndedRecord{EndReason: row.PlaybackSession.EndReason, LiveRecord: playback.LiveRecord{Record: r, AccountName: row.DisplayName,
			Device: row.DeviceName, Client: row.DeviceClient, Title: row.RootTitle, Private: row.PrivateItem == 1}}
		if row.ItemKind == "episode" && row.ItemIndex.Valid {
			e.Episode = &playback.EpisodeRef{Season: int(row.SeasonNumber.Int64), Number: int(row.ItemIndex.Int64), Title: row.ItemTitle, Untitled: naming.IsDefaultTitle(row.ItemTitle)}
			series, err := id.FromBytes(row.RootItemID)
			if err != nil {
				return nil, err
			}
			e.ParentID = &series
		}
		out = append(out, e)
	}
	return out, nil
}

// AddEvent keeps a moment of a session.
func (s *Store) AddEvent(ctx context.Context, sessionID id.ID, ev playback.SessionEvent) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.AddSessionEvent(ctx, tx, dbgen.AddSessionEventParams{SessionID: sessionID.Bytes(), At: ev.At.UnixMilli(), Kind: ev.Kind, PositionMs: ev.PositionMs, Detail: ev.Detail})
	})
}

// Events returns the timeline of a session.
func (s *Store) Events(ctx context.Context, sessionID id.ID) ([]playback.SessionEvent, error) {
	rows, err := s.q.SessionEvents(ctx, s.db.Reader(), sessionID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]playback.SessionEvent, len(rows))
	for i, r := range rows {
		out[i] = playback.SessionEvent{At: time.UnixMilli(r.At).UTC(), Kind: r.Kind, PositionMs: r.PositionMs, Detail: r.Detail}
	}
	return out, nil
}

const settingHistoryRetention = "playback.history_retention_days"

// HistoryRetention returns the days finished sessions are kept; nil: for good.
func (s *Store) HistoryRetention(ctx context.Context) (*int, error) {
	row, err := s.q.GetSetting(ctx, s.db.Reader(), settingHistoryRetention)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var days int
	if err := json.Unmarshal([]byte(row.Value), &days); err != nil {
		return nil, fmt.Errorf("%s: %w", settingHistoryRetention, err)
	}
	return &days, nil
}

// SetHistoryRetention changes the days finished sessions are kept.
func (s *Store) SetHistoryRetention(ctx context.Context, days *int, by id.ID, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if days == nil {
			return s.q.DeleteSetting(ctx, tx, settingHistoryRetention)
		}
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: settingHistoryRetention, Value: strconv.Itoa(*days), UpdatedAt: at.UnixMilli(), UpdatedBy: by.Bytes()})
	})
}

const settingTranscodeHybrid = "transcoding.hybrid_decode"

// TranscodeHybrid returns whether hybrid conversions were turned on; nil: never set.
func (s *Store) TranscodeHybrid(ctx context.Context) (*bool, error) {
	row, err := s.q.GetSetting(ctx, s.db.Reader(), settingTranscodeHybrid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var on bool
	if err := json.Unmarshal([]byte(row.Value), &on); err != nil {
		return nil, fmt.Errorf("%s: %w", settingTranscodeHybrid, err)
	}
	return &on, nil
}

// SetTranscodeHybrid records the administrator's choice.
func (s *Store) SetTranscodeHybrid(ctx context.Context, on bool, by id.ID, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: settingTranscodeHybrid, Value: strconv.FormatBool(on), UpdatedAt: at.UnixMilli(), UpdatedBy: by.Bytes()})
	})
}

const settingWhenTooSlow = "playback.when_too_slow"

// WhenTooSlow returns what a conversion that cannot keep up does; "": the default.
func (s *Store) WhenTooSlow(ctx context.Context) (string, error) {
	row, err := s.q.GetSetting(ctx, s.db.Reader(), settingWhenTooSlow)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var v string
	if err := json.Unmarshal([]byte(row.Value), &v); err != nil {
		return "", fmt.Errorf("%s: %w", settingWhenTooSlow, err)
	}
	return v, nil
}

// SetWhenTooSlow changes it.
func (s *Store) SetWhenTooSlow(ctx context.Context, value string, by id.ID, at time.Time) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: settingWhenTooSlow, Value: string(b), UpdatedAt: at.UnixMilli(), UpdatedBy: by.Bytes()})
	})
}

const settingPlaybackFirst = "playback.playback_first"

// PlaybackFirst says whether the background gives way to playback; true when
// never set.
func (s *Store) PlaybackFirst(ctx context.Context) (bool, error) {
	row, err := s.q.GetSetting(ctx, s.db.Reader(), settingPlaybackFirst)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	var on bool
	if err := json.Unmarshal([]byte(row.Value), &on); err != nil {
		return false, fmt.Errorf("%s: %w", settingPlaybackFirst, err)
	}
	return on, nil
}

// SetPlaybackFirst records the administrator's choice.
func (s *Store) SetPlaybackFirst(ctx context.Context, on bool, by id.ID, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: settingPlaybackFirst, Value: strconv.FormatBool(on), UpdatedAt: at.UnixMilli(), UpdatedBy: by.Bytes()})
	})
}

const settingReleaseAhead = "playback.release_ahead_minutes"

// ReleaseAhead returns the lead, in minutes, past which a card's conversion
// gives its place back; nil: never set (the default).
func (s *Store) ReleaseAhead(ctx context.Context) (*int, error) {
	row, err := s.q.GetSetting(ctx, s.db.Reader(), settingReleaseAhead)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(row.Value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", settingReleaseAhead, err)
	}
	return &n, nil
}

// SetReleaseAhead changes it.
func (s *Store) SetReleaseAhead(ctx context.Context, minutes int, by id.ID, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: settingReleaseAhead, Value: strconv.Itoa(minutes), UpdatedAt: at.UnixMilli(), UpdatedBy: by.Bytes()})
	})
}

// DeleteEnded removes finished sessions, those ended before a time if given,
// with their timelines.
func (s *Store) DeleteEnded(ctx context.Context, before *time.Time) (int64, error) {
	var params any
	if before != nil {
		params = before.UnixMilli()
	}
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = s.q.DeleteEndedSessions(ctx, tx, params)
		return err
	})
	return n, err
}

const settingTranscodePlacement = "transcoding.placement"

// TranscodePlacement returns the administrator's choices for several chains
// (ADR 0061); nil: none saved.
func (s *Store) TranscodePlacement(ctx context.Context) (*transcoding.Placement, error) {
	row, err := s.q.GetSetting(ctx, s.db.Reader(), settingTranscodePlacement)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p transcoding.Placement
	if err := json.Unmarshal([]byte(row.Value), &p); err != nil {
		return nil, fmt.Errorf("%s: %w", settingTranscodePlacement, err)
	}
	return &p, nil
}

// SetTranscodePlacement keeps them.
func (s *Store) SetTranscodePlacement(ctx context.Context, p transcoding.Placement, by id.ID, at time.Time) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: settingTranscodePlacement, Value: string(b), UpdatedAt: at.UnixMilli(), UpdatedBy: by.Bytes()})
	})
}
