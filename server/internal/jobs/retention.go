package jobs

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// How long failures are kept before the purge removes them, so they can be looked into: a month unless the
// administrator chose otherwise (V2, administration). Successes and cancellations keep their week.
const (
	DefaultKeepFailedDays = 30
	MinKeepFailedDays     = 1
	MaxKeepFailedDays     = 365
	settingKeepFailed     = "jobs.keep_failed_days"
)

// ErrBadKeepFailed refuses a number of days out of bounds.
var ErrBadKeepFailed = errors.New("keep_failed_days: between 1 and 365")

// KeepFailedDays returns how many days failures are kept: the administrator's choice, else the default.
func (q *Queue) KeepFailedDays(ctx context.Context) (int, error) {
	row, err := q.q.GetSetting(ctx, q.db.Reader(), settingKeepFailed)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultKeepFailedDays, nil
	}
	if err != nil {
		return 0, err
	}
	days, err := strconv.Atoi(row.Value)
	if err != nil || days < MinKeepFailedDays || days > MaxKeepFailedDays {
		return DefaultKeepFailedDays, nil // a value nobody could have set: the default
	}
	return days, nil
}

// SetKeepFailedDays changes how long failures are kept. What it now puts out of bounds goes at once; it
// returns how many failures went.
func (q *Queue) SetKeepFailedDays(ctx context.Context, days int, by id.ID) (int, error) {
	if days < MinKeepFailedDays || days > MaxKeepFailedDays {
		return 0, ErrBadKeepFailed
	}
	now := q.clock()
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		return q.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: settingKeepFailed, Value: strconv.Itoa(days),
			UpdatedAt: now.UnixMilli(), UpdatedBy: by.Bytes()})
	})
	if err != nil {
		return 0, err
	}
	// Only failures: the successes keep their own week (the zero time removes none of them).
	return q.Purge(ctx, time.Unix(0, 0), now.Add(-time.Duration(days)*24*time.Hour))
}

// KeepFailed is KeepFailedDays as a duration.
func (q *Queue) KeepFailed(ctx context.Context) (time.Duration, error) {
	d, err := q.KeepFailedDays(ctx)
	return time.Duration(d) * 24 * time.Hour, err
}
