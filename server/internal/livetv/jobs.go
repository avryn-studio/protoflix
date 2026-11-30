package livetv

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/jobs"
)

// Job types of the live TV service.
const (
	JobRefreshChannels = "livetv.channels_refresh"
	JobRefreshGuide    = "livetv.epg_refresh"
)

// Recurring returns the periodic jobs to declare with queue.EnsureRecurring:
// type, label shown in the admin, interval.
func Recurring() []struct {
	Type, Label string
	Every       time.Duration
} {
	return []struct {
		Type, Label string
		Every       time.Duration
	}{
		{JobRefreshChannels, "Chaînes de la Freebox", 24 * time.Hour},
		{JobRefreshGuide, "Guide des programmes TV", 12 * time.Hour},
	}
}

// JobHandlers runs the refreshes of every source: the Freebox (when
// paired) and the active playlists. They are idempotent (an import replaces
// the previous one). They need the coordinator: the database, and the box
// on its LAN.
func (s *Service) JobHandlers() []jobs.HandlerSpec {
	run := func(freebox, playlists func(context.Context) error) jobs.Handler {
		return func(ctx context.Context, _ jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
			var errs error
			if src, ok, err := s.cfg.Store.Freebox(ctx); err != nil {
				return nil, err
			} else if ok && src.State == StateLinked && s.kindOn(KindFreebox) {
				if err := freebox(ctx); err != nil {
					s.recordBackground(ctx, err)
					errs = errors.Join(errs, err)
				}
			}
			if err := playlists(ctx); err != nil {
				errs = errors.Join(errs, err)
			}
			if errs != nil {
				return nil, errs
			}
			return json.RawMessage(`{"done":true}`), nil
		}
	}
	guide := func(ctx context.Context) error {
		src, _, err := s.cfg.Store.Freebox(ctx)
		if err != nil {
			return err
		}
		if !src.EPG || src.XMLTVURL == "" {
			return nil
		}
		return s.refreshGuide(ctx)
	}
	channels := func(ctx context.Context) error {
		err := s.importChannels(ctx)
		if errors.Is(err, ErrFreeboxNotPaired) {
			return nil // unpaired between the check and the import
		}
		return err
	}
	return []jobs.HandlerSpec{
		{Type: JobRefreshChannels, Handler: run(channels, func(ctx context.Context) error { return s.refreshPlaylists(ctx, false) }),
			Timeout: 5 * time.Minute, LocalOnly: true},
		{Type: JobRefreshGuide, Handler: run(guide, func(ctx context.Context) error { return s.refreshPlaylists(ctx, true) }),
			Timeout: 20 * time.Minute, LocalOnly: true},
	}
}
