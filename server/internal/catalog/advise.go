package catalog

import (
	"context"
	"errors"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// What titles advised between accounts ask of the catalogue (package advice).

// ErrNotAdvisable refuses a season, an episode, an album, or what is in the account's own space.
var ErrNotAdvisable = &Error{"validation_failed", 422, "only films and series of a shared library can be advised"}

// Advisable checks that p sees a title and can advise it: a whole work, out of its private space, which nobody else sees.
func (s *Service) Advisable(ctx context.Context, p identity.Principal, itemID id.ID) error {
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return err
	}
	if it.ParentID != nil || it.Kind == Album {
		return ErrNotAdvisable
	}
	if s.privateOf != nil {
		if own, ok := s.privateOf(ctx, p); ok && own == it.LibraryID {
			return ErrNotAdvisable
		}
	}
	return nil
}

// Seen gives the list view of those of these works p sees now, by their id: the others, and those
// with no file left, are absent.
func (s *Service) Seen(ctx context.Context, p identity.Principal, ids []id.ID) (map[id.ID]Summary, error) {
	var items []Item
	asked := map[id.ID]bool{}
	for _, i := range ids {
		if asked[i] {
			continue
		}
		asked[i] = true
		it, _, err := s.visibleRoot(ctx, p, i)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	sums, err := s.summaries(ctx, p, items)
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]Summary, len(sums))
	for i, sm := range sums {
		if sm.Availability != "" && sm.Availability != AvailMissing {
			out[items[i].ID] = sm
		}
	}
	return out, nil
}
