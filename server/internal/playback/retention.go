package playback

import (
	"context"
	"log/slog"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

const (
	// ConfirmEmptyHistory is what emptying the history must be confirmed with.
	ConfirmEmptyHistory = "history"
	maxRetentionDays    = 3650
)

var (
	errConfirmHistory = &Error{"confirmation_required", 428, "emptying the history must be confirmed"}
	errBadRetention   = &Error{"bad_request", 400, "retention_days must be null or between 1 and 3650"}
)

// HistorySettings is how long finished sessions are kept. Nil: for good.
type HistorySettings struct {
	RetentionDays *int `json:"retention_days"`
}

// HistorySettings returns the retention (admin).
func (s *Service) HistorySettings(ctx context.Context, p identity.Principal) (HistorySettings, error) {
	if !p.IsAdmin() {
		return HistorySettings{}, ErrForbidden
	}
	days, err := s.store.HistoryRetention(ctx)
	return HistorySettings{RetentionDays: days}, err
}

// SetHistorySettings changes the retention (admin). What it now puts out of
// bounds goes at once.
func (s *Service) SetHistorySettings(ctx context.Context, p identity.Principal, set HistorySettings) (HistorySettings, error) {
	if !p.IsAdmin() {
		return HistorySettings{}, ErrForbidden
	}
	if d := set.RetentionDays; d != nil && (*d < 1 || *d > maxRetentionDays) {
		return HistorySettings{}, errBadRetention
	}
	if err := s.store.SetHistoryRetention(ctx, set.RetentionDays, p.AccountID, s.now().UTC()); err != nil {
		return HistorySettings{}, err
	}
	if _, err := s.PurgeHistory(ctx); err != nil {
		return HistorySettings{}, err
	}
	return set, nil
}

// EmptyHistory removes every finished session with its timeline (admin). Playback
// under way, where each account stands in a work and what it has watched stay.
func (s *Service) EmptyHistory(ctx context.Context, p identity.Principal, confirm string) (int64, error) {
	if !p.IsAdmin() {
		return 0, ErrForbidden
	}
	if confirm != ConfirmEmptyHistory {
		return 0, errConfirmHistory
	}
	n, err := s.store.DeleteEnded(ctx, nil)
	if err != nil {
		return 0, err
	}
	s.log.InfoContext(ctx, "playback history emptied", slog.String("by", id.Encode(id.Account, p.AccountID)), slog.Int64("sessions", n))
	return n, nil
}

// PurgeHistory removes the finished sessions past the retention, if there is one.
func (s *Service) PurgeHistory(ctx context.Context) (int64, error) {
	days, err := s.store.HistoryRetention(ctx)
	if err != nil || days == nil {
		return 0, err
	}
	before := s.now().UTC().Add(-time.Duration(*days) * 24 * time.Hour)
	return s.store.DeleteEnded(ctx, &before)
}
