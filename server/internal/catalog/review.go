package catalog

import (
	"context"
	"slices"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Candidate is a proposal for an ambiguous item.
type Candidate struct {
	Provider   string  `json:"provider"`
	ExternalID string  `json:"external_id"`
	Title      string  `json:"title"`
	Year       *int    `json:"year"`
	Score      float64 `json:"score"`
	Overview   string  `json:"overview,omitempty"`
	PosterURL  string  `json:"poster_url,omitempty"`
}

// ReviewStore reads ambiguous items.
type ReviewStore interface {
	PendingReview(ctx context.Context, limit int) ([]Item, error)
	Candidates(ctx context.Context, itemID id.ID) ([]Candidate, error)
}

// Chooser applies a provider id chosen by an administrator.
type Chooser func(ctx context.Context, itemID id.ID, kind Kind, provider, externalID string) (id.ID, error)

// ReviewEntry is an ambiguous item with its candidates.
type ReviewEntry struct {
	Item       Summary     `json:"item"`
	Candidates []Candidate `json:"candidates"`
}

// SetReview enables the review queue (admin).
func (s *Service) SetReview(store ReviewStore, choose Chooser) {
	s.review, s.choose = store, choose
}

var errForbidden = &Error{"forbidden", 403, "not allowed"}

// Review lists ambiguous items and their candidates (admin).
func (s *Service) Review(ctx context.Context, p identity.Principal) ([]ReviewEntry, error) {
	if !p.IsAdmin() {
		return nil, errForbidden
	}
	out := []ReviewEntry{}
	if s.review == nil {
		return out, nil
	}
	items, err := s.review.PendingReview(ctx, 200)
	if err != nil {
		return nil, err
	}
	// Through the libraries the administrator sees, as every list: none holds another account's private
	// space, should one ever hold films or series (ADR 0018, audit V1 2.2).
	libs, err := s.visible(ctx, p)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(it Item) bool { return !slices.Contains(libs, it.LibraryID) })
	sums, err := s.summaries(ctx, p, items)
	if err != nil {
		return nil, err
	}
	for i, it := range items {
		c, err := s.review.Candidates(ctx, it.ID)
		if err != nil {
			return nil, err
		}
		if c == nil {
			c = []Candidate{}
		}
		out = append(out, ReviewEntry{Item: sums[i], Candidates: c})
	}
	return out, nil
}

// Choose identifies an item with a provider id (admin): from the review
// queue, or to correct a wrong match.
func (s *Service) Choose(ctx context.Context, p identity.Principal, itemID id.ID, provider, externalID string) (Detail, error) {
	if !p.IsAdmin() {
		return Detail{}, errForbidden
	}
	it, err := s.adminItem(ctx, p, itemID)
	if err != nil {
		return Detail{}, err
	}
	if it.ParentID != nil || (it.Kind != Movie && it.Kind != Series) {
		return Detail{}, &Error{"validation_failed", 422, "only films and series are matched"}
	}
	if s.choose == nil {
		return Detail{}, &Error{"module_disabled", 403, "no metadata provider is enabled"}
	}
	// The work it joined, if the library already had it under another name.
	if itemID, err = s.choose(ctx, itemID, it.Kind, provider, externalID); err != nil {
		return Detail{}, err
	}
	s.changed(ctx, itemID)
	return s.Get(ctx, p, itemID)
}
