package catalog

import (
	"context"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Wishes (V2, catalogue): the films an account does not have yet and would
// like, picked among a saga's missing works. Every call acts on p's own
// account, like its list.

// Wish is a wish as stored, with the work that now answers it, if any.
type Wish struct {
	Provider, ExternalID, Title string
	Year                        int
	CollectionID                *id.ID
	// PosterPath: the saga part's, while the saga still lists it.
	PosterPath string
	AddedAt    time.Time
	// ItemID: a work with this id, held now and visible to the account.
	ItemID *id.ID
}

// WishView is a wish in the API (Wish in the contract).
type WishView struct {
	// ID names the wish, for DELETE /me/wishes/{id}: "<provider>-<id>".
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Year         *int      `json:"year"`
	PosterURL    *string   `json:"poster_url"`
	CollectionID *string   `json:"collection_id"`
	ItemID       *string   `json:"item_id"`
	AddedAt      time.Time `json:"added_at"`
}

// ErrNotWishable refuses a wish for a work the saga does not list.
var ErrNotWishable = &Error{"not_found", 404, "no such missing work in this saga"}

// wishesAtMost bounds an account's wishes.
const wishesAtMost = 500

// ErrTooManyWishes refuses a wish past the bound.
var ErrTooManyWishes = &Error{"validation_failed", 422, "500 wishes at most"}

func wishID(provider, ext string) string { return provider + "-" + ext }

// parseWishID splits "<provider>-<id>"; ok is false for anything else.
func parseWishID(s string) (provider, ext string, ok bool) {
	provider, ext, ok = strings.Cut(s, "-")
	switch provider {
	case "tmdb", "imdb", "tvdb":
	default:
		return "", "", false
	}
	return provider, ext, ok && ext != "" && len(ext) <= 32
}

// providerOf is the provider a saga's source names ("provider:tmdb" → tmdb).
func providerOf(source string) string { return strings.TrimPrefix(source, "provider:") }

// AddWish keeps a saga's missing work in p's wishes. Adding it twice changes
// nothing.
func (s *Service) AddWish(ctx context.Context, p identity.Principal, collectionID id.ID, partID string) error {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return err
	}
	if len(q.Libraries) == 0 {
		return ErrNotFound
	}
	c, err := s.store.VisibleCollection(ctx, collectionID, q)
	if err != nil {
		return err
	}
	parts, err := s.store.SagaParts(ctx, collectionID, q)
	if err != nil {
		return err
	}
	for _, pt := range parts {
		if pt.ExternalID != partID {
			continue
		}
		provider := providerOf(c.Source)
		if _, _, ok := parseWishID(wishID(provider, pt.ExternalID)); !ok {
			return ErrNotWishable
		}
		n, err := s.store.CountWishes(ctx, p.AccountID)
		if err != nil {
			return err
		}
		if n >= wishesAtMost {
			return ErrTooManyWishes
		}
		return s.store.AddWish(ctx, p.AccountID, Wish{Provider: provider, ExternalID: pt.ExternalID, Title: pt.Title, Year: pt.Year,
			CollectionID: &collectionID, AddedAt: time.Now().UTC()})
	}
	return ErrNotWishable
}

// RemoveWish forgets a wish of p's; one not there changes nothing.
func (s *Service) RemoveWish(ctx context.Context, p identity.Principal, wish string) error {
	provider, ext, ok := parseWishID(wish)
	if !ok {
		return ErrNotFound
	}
	return s.store.RemoveWish(ctx, p.AccountID, provider, ext)
}

// Wishes lists p's wishes, the latest first, each with the work that now
// answers it when p can see one.
func (s *Service) Wishes(ctx context.Context, p identity.Principal) ([]WishView, error) {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return nil, err
	}
	list, err := s.store.WishesOf(ctx, p.AccountID, q)
	if err != nil {
		return nil, err
	}
	out := make([]WishView, 0, len(list))
	for _, w := range list {
		v := WishView{ID: wishID(w.Provider, w.ExternalID), Title: w.Title, AddedAt: w.AddedAt}
		if w.Year > 0 {
			y := w.Year
			v.Year = &y
		}
		if w.CollectionID != nil {
			c := id.Encode(id.Collection, *w.CollectionID)
			v.CollectionID = &c
			v.PosterURL = partPosterURL(*w.CollectionID, w.ExternalID, w.PosterPath)
		}
		if w.ItemID != nil {
			it := id.Encode(id.Item, *w.ItemID)
			v.ItemID = &it
		}
		out = append(out, v)
	}
	return out, nil
}
