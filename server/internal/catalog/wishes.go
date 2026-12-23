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
	// Told: the account was told of its arrival.
	Told bool
	// Here: a file of that work can be played now; it is not still arriving, nor on a disk that is away.
	Here bool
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
	parts, err := s.sagaParts(ctx, collectionID, q)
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
		now := time.Now().UTC()
		if err := s.store.AddWish(ctx, p.AccountID, Wish{Provider: provider, ExternalID: pt.ExternalID, Title: pt.Title, Year: pt.Year,
			CollectionID: &collectionID, AddedAt: now}); err != nil || pt.ItemID == nil {
			return err
		}
		list, err := s.store.WishesOf(ctx, p.AccountID, q)
		if err != nil {
			return err
		}
		for _, w := range list {
			if w.Provider == provider && w.ExternalID == pt.ExternalID && w.Here {
				return s.store.WishTold(ctx, p.AccountID, provider, pt.ExternalID, now) // here already: no arrival to tell
			}
		}
		return nil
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

// Wishers lists the accounts still waiting for a wish.
func (s *Service) Wishers(ctx context.Context) ([]id.ID, error) { return s.store.Wishers(ctx) }

// ArrivedWish is a wish that just came true.
type ArrivedWish struct {
	Wish   Wish
	ItemID id.ID
}

// TellArrived calls tell once for each of p's wishes with a work p can now
// see, and never again for the same wish once tell took it.
func (s *Service) TellArrived(ctx context.Context, p identity.Principal, tell func(ArrivedWish) error) error {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return err
	}
	list, err := s.store.WishesOf(ctx, p.AccountID, q)
	if err != nil {
		return err
	}
	for _, w := range list {
		if w.Told || w.ItemID == nil || !w.Here {
			continue
		}
		if err := tell(ArrivedWish{Wish: w, ItemID: *w.ItemID}); err != nil {
			return err
		}
		if err := s.store.WishTold(ctx, p.AccountID, w.Provider, w.ExternalID, time.Now().UTC()); err != nil {
			return err
		}
	}
	return nil
}
