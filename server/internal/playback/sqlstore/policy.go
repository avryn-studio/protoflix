package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb/dbgen"
	"protoflix/server/internal/transcoding"
)

// The power mode and the quick bench (ADR 0062), as JSON in the settings.
const (
	settingTranscodePolicy = "transcoding.policy"
	settingTranscodeBench  = "transcoding.bench"
)

// TranscodePolicy returns the administrator's power mode; nil: never set.
func (s *Store) TranscodePolicy(ctx context.Context) (*transcoding.Policy, error) {
	var p transcoding.Policy
	ok, err := s.jsonSetting(ctx, settingTranscodePolicy, &p)
	if !ok || err != nil {
		return nil, err
	}
	return &p, nil
}

// SetTranscodePolicy records it.
func (s *Store) SetTranscodePolicy(ctx context.Context, p transcoding.Policy, by id.ID, at time.Time) error {
	return s.setJSONSetting(ctx, settingTranscodePolicy, p, by, at)
}

// TranscodeBench returns the quick bench's result; nil: never run.
func (s *Store) TranscodeBench(ctx context.Context) (*transcoding.Bench, error) {
	var b transcoding.Bench
	ok, err := s.jsonSetting(ctx, settingTranscodeBench, &b)
	if !ok || err != nil {
		return nil, err
	}
	return &b, nil
}

// SetTranscodeBench records it; by is the zero id when the server ran it itself.
func (s *Store) SetTranscodeBench(ctx context.Context, b transcoding.Bench, by id.ID, at time.Time) error {
	return s.setJSONSetting(ctx, settingTranscodeBench, b, by, at)
}

func (s *Store) jsonSetting(ctx context.Context, key string, v any) (bool, error) {
	row, err := s.q.GetSetting(ctx, s.db.Reader(), key)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(row.Value), v); err != nil {
		return false, fmt.Errorf("%s: %w", key, err)
	}
	return true, nil
}

func (s *Store) setJSONSetting(ctx context.Context, key string, v any, by id.ID, at time.Time) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var who []byte
	if by != (id.ID{}) {
		who = by.Bytes()
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: key, Value: string(raw), UpdatedAt: at.UnixMilli(), UpdatedBy: who})
	})
}
