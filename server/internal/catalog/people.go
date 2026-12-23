package catalog

import (
	"context"
	"errors"
	"slices"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// What a person's page and a saga's page say beyond the works held here is
// asked of the provider the first time the page is opened, then once a month
// (revue V1, 2.7 and 2.8). A page never waits more than a few seconds for it,
// and a provider that failed is left alone a while.
const (
	askedEvery   = 30 * 24 * time.Hour
	askAgainIn   = 10 * time.Minute
	askingAtMost = 5 * time.Second
)

// mayAsk says whether the provider can be asked about key now.
func (s *Service) mayAsk(key string, at *time.Time) bool {
	if at != nil && time.Since(*at) < askedEvery {
		return false
	}
	if t, ok := s.failed.Load(key); ok && time.Since(t.(time.Time)) < askAgainIn {
		return false
	}
	return true
}

func (s *Service) source(name string) any {
	if s.providers == nil {
		return nil
	}
	if p := s.providers(name); p != nil {
		return p
	}
	return nil
}

// askPerson fills r with what the provider says of them, kept for next time.
func (s *Service) askPerson(ctx context.Context, r *Person) {
	key := "person:" + r.ID.String()
	if r.ExternalID == "" || !s.mayAsk(key, r.DetailsAt) {
		return
	}
	src, ok := s.source(r.Source).(metadata.PersonSource)
	if !ok {
		return
	}
	actx, cancel := context.WithTimeout(ctx, askingAtMost)
	defer cancel()
	d, err := src.Person(actx, r.ExternalID)
	now := time.Now().UTC()
	switch {
	case err == nil:
		if s.store.SetPersonDetails(ctx, r.ID, &d, now) == nil {
			r.Biography, r.Birthday, r.Deathday, r.Birthplace = d.Biography, d.Birthday, d.Deathday, d.Birthplace
		}
	case errors.Is(err, metadata.ErrNotFound):
		_ = s.store.SetPersonDetails(ctx, r.ID, nil, now)
	default:
		s.failed.Store(key, time.Now())
	}
}

// GetPerson returns a person p may see, with what they did on each work p
// may see. Their works: GET /items?person_id=.
func (s *Service) GetPerson(ctx context.Context, p identity.Principal, personID id.ID) (PersonView, error) {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return PersonView{}, err
	}
	if len(q.Libraries) == 0 {
		return PersonView{}, ErrNotFound
	}
	r, err := s.store.VisiblePerson(ctx, personID, q)
	if err != nil {
		return PersonView{}, err
	}
	s.askPerson(ctx, &r)
	credits, err := s.store.PersonCredits(ctx, personID, q)
	if err != nil {
		return PersonView{}, err
	}
	v := PersonView{ID: id.Encode(id.Person, r.ID), Name: r.Name, PhotoURL: photoURL(r.ID, r.PhotoPath),
		Biography: r.Biography, Birthday: r.Birthday, Deathday: r.Deathday, Birthplace: r.Birthplace,
		Credits: make([]PersonCreditView, 0, len(credits))}
	for _, c := range credits {
		v.Credits = append(v.Credits, PersonCreditView{ItemID: id.Encode(id.Item, c.ItemID), Role: c.Role, Character: c.Character})
	}
	return v, nil
}

// searchPeople finds people by name, credited on a work within q's rights.
func (s *Service) searchPeople(ctx context.Context, q Query, text string) ([]PersonView, error) {
	found, err := s.store.SearchPeople(ctx, q, text, 8)
	if err != nil {
		return nil, err
	}
	out := make([]PersonView, 0, len(found))
	for _, r := range found {
		out = append(out, PersonView{ID: id.Encode(id.Person, r.ID), Name: r.Name, PhotoURL: photoURL(r.ID, r.PhotoPath), WorkCount: r.Works})
	}
	return out, nil
}

// askSaga asks the provider for a saga's works when not known or old.
func (s *Service) askSaga(ctx context.Context, c Collection) {
	ext, at, err := s.store.SagaInfo(ctx, c.ID)
	key := "saga:" + c.ID.String()
	if err != nil || ext == "" || !s.mayAsk(key, at) {
		return
	}
	src, ok := s.source(c.Source).(metadata.SagaSource)
	if !ok {
		return
	}
	actx, cancel := context.WithTimeout(ctx, askingAtMost)
	defer cancel()
	parts, err := src.Saga(actx, ext)
	switch {
	case err == nil:
		_ = s.store.SetSagaParts(ctx, c.ID, parts, time.Now().UTC())
	case errors.Is(err, metadata.ErrNotFound):
		_ = s.store.SetSagaParts(ctx, c.ID, nil, time.Now().UTC())
	default:
		s.failed.Store(key, time.Now())
	}
}

func partPosterURL(collectionID id.ID, ext, path string) *string {
	if path == "" {
		return nil
	}
	u := "/api/v1/collections/" + id.Encode(id.Collection, collectionID) + "/parts/" + ext + "/poster"
	return &u
}

// sagaParts are a saga's works as q may know them. Under an age limit, only those held and visible: nothing
// says the age of a work that is not here, and one held above the limit would show as missing.
func (s *Service) sagaParts(ctx context.Context, collectionID id.ID, q Query) ([]SagaPart, error) {
	parts, err := s.store.SagaParts(ctx, collectionID, q)
	if q.AgeLimit < 99 {
		parts = slices.DeleteFunc(parts, func(p SagaPart) bool { return p.ItemID == nil })
	}
	return parts, err
}

// GetCollection returns a saga p may see, with all its works at the
// provider, held here or not. Its works held: GET /items?collection_id=.
func (s *Service) GetCollection(ctx context.Context, p identity.Principal, collectionID id.ID) (CollectionView, error) {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return CollectionView{}, err
	}
	if len(q.Libraries) == 0 {
		return CollectionView{}, ErrNotFound
	}
	c, err := s.store.VisibleCollection(ctx, collectionID, q)
	if err != nil {
		return CollectionView{}, err
	}
	s.askSaga(ctx, c)
	parts, err := s.sagaParts(ctx, collectionID, q)
	if err != nil {
		return CollectionView{}, err
	}
	wished, err := s.store.WishedParts(ctx, p.AccountID, collectionID)
	if err != nil {
		return CollectionView{}, err
	}
	v := collectionView(c)
	for _, pt := range parts {
		pv := SagaPartView{ID: pt.ExternalID, Title: pt.Title, PosterURL: partPosterURL(collectionID, pt.ExternalID, pt.PosterPath),
			Wished: pt.ItemID == nil && wished[pt.ExternalID]}
		if pt.Year > 0 {
			y := pt.Year
			pv.Year = &y
		}
		if pt.ItemID != nil {
			e := id.Encode(id.Item, *pt.ItemID)
			pv.ItemID = &e
		}
		v.Parts = append(v.Parts, pv)
	}
	return v, nil
}

// SagaPartPoster returns the poster of a work of a saga p may see, held here
// or not.
func (s *Service) SagaPartPoster(ctx context.Context, p identity.Principal, cache *ArtworkCache, collectionID id.ID, ext string, width int) (Image, error) {
	q, err := s.scoped(ctx, p, Query{})
	if err != nil {
		return Image{}, err
	}
	if len(q.Libraries) == 0 {
		return Image{}, ErrNotFound
	}
	c, err := s.store.VisibleCollection(ctx, collectionID, q)
	if err != nil {
		return Image{}, err
	}
	parts, err := s.sagaParts(ctx, collectionID, q)
	if err != nil {
		return Image{}, err
	}
	for _, pt := range parts {
		if pt.ExternalID == ext {
			return cache.remote(ctx, c.Source, pt.PosterPath, "poster", width)
		}
	}
	return Image{}, ErrNotFound
}
