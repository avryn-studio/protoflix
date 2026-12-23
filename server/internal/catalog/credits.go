package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// Credit is a person on a work, as stored.
type Credit struct {
	PersonID          id.ID
	Name, Role        string
	Character         string
	Source, PhotoPath string
}

// Person as stored.
type Person struct {
	ID                      id.ID
	Name, Source, PhotoPath string
	ExternalID              string
	// What the provider says beyond the works; DetailsAt: when asked, nil never.
	Biography, Birthday, Deathday, Birthplace string
	DetailsAt                                 *time.Time
	// Works: how many works within the rights credit them (search).
	Works int
}

// PersonCredit is what a person did on a work.
type PersonCredit struct {
	ItemID          id.ID
	Role, Character string
}

// SagaPart is a work of a saga at the provider; ItemID, the one held here
// within the rights, nil when none.
type SagaPart struct {
	ExternalID, Title, PosterPath string
	Year                          int
	ItemID                        *id.ID
}

// Collection as stored, with the works visible under the query that read it.
type Collection struct {
	ID                                     id.ID
	Name, Source, PosterPath, BackdropPath string
	Items                                  int
}

// CreditView is a person on the detail of a work.
type CreditView struct {
	PersonID  string  `json:"person_id"`
	Name      string  `json:"name"`
	Role      string  `json:"role"`
	Character string  `json:"character,omitempty"`
	PhotoURL  *string `json:"photo_url"`
}

// CollectionRef places a work in its saga.
type CollectionRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PersonView is a person (GET /people/{id}, and found by GET /search).
type PersonView struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	PhotoURL *string `json:"photo_url"`
	// WorkCount: works within the rights that credit them (search only).
	WorkCount int `json:"work_count,omitempty"`
	// On GET /people/{id} only: what the provider says, "" when unknown;
	// dates YYYY-MM-DD.
	Biography  string `json:"biography,omitempty"`
	Birthday   string `json:"birthday,omitempty"`
	Deathday   string `json:"deathday,omitempty"`
	Birthplace string `json:"birthplace,omitempty"`
	// Credits: what they did on each work p may see, by work.
	Credits []PersonCreditView `json:"credits,omitempty"`
}

// PersonCreditView is what a person did on a work: roles of the work's
// credits (actor, director, writer, creator), the character for an actor.
type PersonCreditView struct {
	ItemID    string `json:"item_id"`
	Role      string `json:"role"`
	Character string `json:"character,omitempty"`
}

// CollectionView is a saga and how many of its works p may see.
type CollectionView struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	PosterURL   *string `json:"poster_url"`
	BackdropURL *string `json:"backdrop_url"`
	ItemCount   int     `json:"item_count"`
	// On GET /collections/{id} only: the saga's works at the provider, in
	// order, held here or not; absent while unknown.
	Parts []SagaPartView `json:"parts,omitempty"`
}

// SagaPartView is a work of a saga: ItemID when held here and visible.
type SagaPartView struct {
	// ID names the work in the saga (PUT /me/wishes).
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Year      *int    `json:"year"`
	PosterURL *string `json:"poster_url"`
	ItemID    *string `json:"item_id"`
	// Wished: a missing work the account keeps in its wishes.
	Wished bool `json:"wished,omitempty"`
}

func photoURL(personID id.ID, path string) *string {
	if path == "" {
		return nil
	}
	u := "/api/v1/people/" + id.Encode(id.Person, personID) + "/photo"
	return &u
}

func collectionArtURL(c Collection, kind, path string) *string {
	if path == "" {
		return nil
	}
	u := "/api/v1/collections/" + id.Encode(id.Collection, c.ID) + "/artwork/" + kind
	return &u
}

func collectionView(c Collection) CollectionView {
	return CollectionView{ID: id.Encode(id.Collection, c.ID), Name: c.Name, ItemCount: c.Items,
		PosterURL: collectionArtURL(c, "poster", c.PosterPath), BackdropURL: collectionArtURL(c, "backdrop", c.BackdropPath)}
}

// creditsOf fills what a detail says about who made a work and its saga: only
// on the work itself, not on its seasons and episodes.
func (s *Service) creditsOf(ctx context.Context, it Item, d *Detail) error {
	d.Credits = []CreditView{}
	if it.ParentID != nil {
		return nil
	}
	credits, err := s.store.Credits(ctx, it.ID)
	if err != nil {
		return err
	}
	for _, c := range credits {
		d.Credits = append(d.Credits, CreditView{PersonID: id.Encode(id.Person, c.PersonID), Name: c.Name, Role: c.Role,
			Character: c.Character, PhotoURL: photoURL(c.PersonID, c.PhotoPath)})
	}
	col, err := s.store.CollectionOf(ctx, it.ID)
	if err != nil {
		return err
	}
	if col != nil {
		d.Collection = &CollectionRef{ID: id.Encode(id.Collection, col.ID), Name: col.Name}
	}
	return nil
}

// visiblePerson returns a person credited on a work p may see; else not found,
// like a person who does not exist.
func (s *Service) visiblePerson(ctx context.Context, p identity.Principal, personID id.ID) (Person, error) {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return Person{}, err
	}
	if len(q.Libraries) == 0 {
		return Person{}, ErrNotFound
	}
	return s.store.VisiblePerson(ctx, personID, q)
}

// PersonPhoto returns the photo of a person p may see.
func (s *Service) PersonPhoto(ctx context.Context, p identity.Principal, cache *ArtworkCache, personID id.ID, width int) (Image, error) {
	r, err := s.visiblePerson(ctx, p, personID)
	if err != nil {
		return Image{}, err
	}
	return cache.remote(ctx, r.Source, r.PhotoPath, "profile", width)
}

// Collections lists the sagas with at least one work p may see, by name.
func (s *Service) Collections(ctx context.Context, p identity.Principal, q Query) ([]CollectionView, error) {
	q, err := s.scoped(ctx, p, q)
	if err != nil {
		return nil, err
	}
	out := []CollectionView{}
	if len(q.Libraries) == 0 {
		return out, nil
	}
	list, err := s.store.Collections(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		out = append(out, collectionView(c))
	}
	return out, nil
}

func (s *Service) visibleCollection(ctx context.Context, p identity.Principal, collectionID id.ID) (Collection, error) {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return Collection{}, err
	}
	if len(q.Libraries) == 0 {
		return Collection{}, ErrNotFound
	}
	return s.store.VisibleCollection(ctx, collectionID, q)
}

// CollectionArtwork returns an image of a saga p may see.
func (s *Service) CollectionArtwork(ctx context.Context, p identity.Principal, cache *ArtworkCache, collectionID id.ID, kind string, width int) (Image, error) {
	c, err := s.visibleCollection(ctx, p, collectionID)
	if err != nil {
		return Image{}, err
	}
	switch kind {
	case "poster":
		return cache.remote(ctx, c.Source, c.PosterPath, kind, width)
	case "backdrop":
		return cache.remote(ctx, c.Source, c.BackdropPath, kind, width)
	}
	return Image{}, ErrNotFound
}

// remote serves an image known by its provider path, fetched on first use. A
// cached image stays served while the provider is disabled.
func (cache *ArtworkCache) remote(ctx context.Context, source, path, kind string, width int) (Image, error) {
	if cache == nil || path == "" {
		return Image{}, ErrNotFound
	}
	size := providerSize(kind, width)
	sum := sha256.Sum256([]byte(source + "|" + path + "|" + size))
	base := filepath.Join(cache.Dir, "remote-"+hex.EncodeToString(sum[:16]))
	var prov metadata.Provider
	if cache.Provider != nil {
		prov = cache.Provider(source)
	}
	if img, ok := cachedImage(base); ok {
		cache.renew(ctx, prov, path, size, base, img)
		return img, nil
	}
	if prov == nil {
		return Image{}, ErrNotFound
	}
	return cache.fetch(ctx, prov, path, size, base)
}
