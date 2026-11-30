package downloads

import (
	"context"
	"log/slog"
	"time"

	"protoflix/server/internal/identity"
)

// FailedKept is how long a failed download stays in the list before it is
// forgotten, as « Oublier » would: its partial files go with it. The user
// (2026-11-28) wants failures gone quickly; the error was seen meanwhile.
const FailedKept = 10 * time.Minute

// DropKept is how long a drop the browser left waits for the rest of its files before it is forgotten,
// with what arrived: a week. Without it, a drop abandoned half-way held its disk space for ever, and an
// account could fill a disk with them (audit V1, 3.3).
const DropKept = 7 * 24 * time.Hour

// ForgetFailed forgets the downloads that failed more than FailedKept ago,
// and says how many.
func (s *Service) ForgetFailed(ctx context.Context) (int, error) {
	if !s.isEnabled() {
		return 0, nil
	}
	list, err := s.o.Store.List(ctx, nil)
	if err != nil {
		return 0, err
	}
	cut, dropCut := s.now().Add(-FailedKept), s.now().Add(-DropKept)
	n := 0
	for _, d := range list {
		at := d.UpdatedAt
		if d.FinishedAt != nil {
			at = *d.FinishedAt
		}
		failed := d.State == Failed && at.Before(cut)
		abandoned := d.SourceKind == SourceUpload && d.State == Paused && d.ErrCode == uploadWaitCode && d.UpdatedAt.Before(dropCut)
		if !failed && !abandoned {
			continue
		}
		// As its owner: a download in « Ma bibliothèque » is hidden from everyone else.
		if err := s.Delete(ctx, identity.Principal{AccountID: d.Owner}, d.ID); err != nil {
			s.log.WarnContext(ctx, "failed download not forgotten", slog.Any("error", err))
			continue
		}
		n++
	}
	return n, nil
}

// RunExpiry forgets failed downloads every minute, until ctx ends.
func (s *Service) RunExpiry(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := s.ForgetFailed(ctx); err != nil && ctx.Err() == nil {
				s.log.WarnContext(ctx, "failed downloads not forgotten", slog.Any("error", err))
			}
		}
	}
}
