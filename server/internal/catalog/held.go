package catalog

import (
	"context"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// WholeWork is the season of a WorkRef that names a film, or a series as a whole.
const WholeWork = -1

// WorkRef names a work at TMDB, held here or not. The kind counts: a film and
// a series may have the same number there.
type WorkRef struct {
	Kind   Kind // Movie, Series
	TMDB   string
	Season int // WholeWork, or a season's number
}

// Held says which of these works p can open now, by the item to open: in a
// library it sees, under its age limit, with a whole file (one still being
// downloaded is not there yet). A series is held from its first episode, a
// season from one of its own.
//
// Private spaces never count, p's own included: what they hold must not show
// in a request, nor in anything else that waits for a title.
func (s *Service) Held(ctx context.Context, p identity.Principal, refs []WorkRef) (map[WorkRef]id.ID, error) {
	if len(refs) == 0 {
		return map[WorkRef]id.ID{}, nil
	}
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return nil, err
	}
	if len(q.Libraries) == 0 {
		return map[WorkRef]id.ID{}, nil
	}
	return s.store.HeldWorks(ctx, refs, q)
}
