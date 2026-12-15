package catalog

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// What an administrator does by hand with a provider: look for a work under
// another name, choose among its images, leave an ambiguous work as it is.

// CurateStore persists those choices.
type CurateStore interface {
	ExternalIDs(ctx context.Context, itemID id.ID) (map[string]string, error)
	ManualFields(ctx context.Context, itemID id.ID) ([]string, error)
	// SetArtworkChoice replaces an image and locks it: matching leaves it.
	SetArtworkChoice(ctx context.Context, itemID id.ID, kind, source string, im metadata.Image, now time.Time) error
	UnlockArtwork(ctx context.Context, itemID id.ID, kind string) error
	// DismissReview takes a work out of the queue, as named. False: it was not there.
	DismissReview(ctx context.Context, itemID id.ID, now time.Time) (bool, error)
}

// Errors of these actions.
var (
	errNoProvider     = &Error{"module_disabled", 403, "no metadata provider is enabled"}
	errProvider       = &Error{"provider_unavailable", 502, "the metadata provider did not answer"}
	errNotIdentified  = &Error{"validation_failed", 422, "this work is not identified at the provider: choose a match first"}
	errNotInReview    = &Error{"validation_failed", 422, "this work is not waiting to be identified"}
	errUnknownImage   = &Error{"validation_failed", 422, "this image is not one of the work's images at the provider"}
	errBadArtworkKind = &Error{"validation_failed", 422, "kind: poster, backdrop or logo"}
)

// SetCuration enables these actions (admin).
func (s *Service) SetCuration(store CurateStore, providers func(source string) metadata.Provider) {
	s.curate, s.providers = store, providers
}

func (s *Service) tmdb() (metadata.Provider, error) {
	if s.providers == nil {
		return nil, errNoProvider
	}
	p := s.providers("provider:tmdb")
	if p == nil {
		return nil, errNoProvider
	}
	return p, nil
}

func providerError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return errProvider // the details, which may hold a key, stay out of the answer
}

// ProviderMatch is a work found at a provider.
type ProviderMatch struct {
	Provider      string  `json:"provider"`
	ExternalID    string  `json:"external_id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title,omitempty"`
	Year          *int    `json:"year"`
	Overview      string  `json:"overview,omitempty"`
	PosterURL     string  `json:"poster_url,omitempty"`
	Score         float64 `json:"score"`
}

// ProviderImageURL is where the interface reads an image not attached to a
// work yet, through the server.
func ProviderImageURL(provider, path string) string {
	if path == "" {
		return ""
	}
	return "/api/v1/admin/metadata/image?provider=" + url.QueryEscape(provider) + "&path=" + url.QueryEscape(path)
}

// SearchProvider looks for a work by name (admin), best first.
func (s *Service) SearchProvider(ctx context.Context, p identity.Principal, kind Kind, q string, year int) ([]ProviderMatch, error) {
	if !p.IsAdmin() {
		return nil, errForbidden
	}
	q = strings.TrimSpace(q)
	if q == "" || len(q) > 200 {
		return nil, invalidField("q", "1 to 200 characters")
	}
	if kind != Movie && kind != Series {
		return nil, invalidField("kind", "movie or series")
	}
	prov, err := s.tmdb()
	if err != nil {
		return nil, err
	}
	cands, err := prov.Search(ctx, mkind(kind), q, year)
	if err != nil {
		return nil, providerError(err)
	}
	cands, scores := Rank(q, year, cands)
	out := make([]ProviderMatch, len(cands))
	for i, c := range cands {
		out[i] = ProviderMatch{Provider: prov.Name(), ExternalID: c.ID, Title: c.Title, OriginalTitle: c.OriginalTitle,
			Overview: c.Overview, PosterURL: ProviderImageURL(prov.Name(), c.PosterPath), Score: scores[i]}
		if c.Year > 0 {
			y := c.Year
			out[i].Year = &y
		}
	}
	return out, nil
}

// ImageChoice is an image a work could use.
type ImageChoice struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	URL      string `json:"url"`
	Language string `json:"language,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	// Selected: the one in use. Locked: chosen by hand, matching leaves it.
	Selected bool `json:"selected"`
	Locked   bool `json:"locked"`
}

// topLevelForImages checks the rights and that the provider knows the work.
func (s *Service) identified(ctx context.Context, p identity.Principal, itemID id.ID) (Item, metadata.Provider, string, error) {
	if !p.IsAdmin() {
		return Item{}, nil, "", errForbidden
	}
	it, err := s.adminItem(ctx, p, itemID)
	if err != nil {
		return Item{}, nil, "", err
	}
	if it.ParentID != nil || (it.Kind != Movie && it.Kind != Series) {
		return Item{}, nil, "", &Error{"validation_failed", 422, "only films and series have images to choose"}
	}
	prov, err := s.tmdb()
	if err != nil {
		return Item{}, nil, "", err
	}
	if s.curate == nil {
		return Item{}, nil, "", errNoProvider
	}
	ids, err := s.curate.ExternalIDs(ctx, itemID)
	if err != nil {
		return Item{}, nil, "", err
	}
	ext := ids[prov.Name()]
	if ext == "" {
		return Item{}, nil, "", errNotIdentified
	}
	return it, prov, ext, nil
}

// ItemImages lists what a work could show (admin), the provider's order.
func (s *Service) ItemImages(ctx context.Context, p identity.Principal, itemID id.ID) ([]ImageChoice, error) {
	it, prov, ext, err := s.identified(ctx, p, itemID)
	if err != nil {
		return nil, err
	}
	images, err := prov.Images(ctx, mkind(it.Kind), ext)
	if err != nil {
		return nil, providerError(err)
	}
	current, err := s.store.Artwork(ctx, []id.ID{itemID})
	if err != nil {
		return nil, err
	}
	out := make([]ImageChoice, 0, len(images))
	for _, im := range images {
		c := ImageChoice{Kind: im.Kind, Path: im.Path, URL: ProviderImageURL(prov.Name(), im.Path) + "&kind=" + im.Kind, Language: im.Language, Width: im.Width, Height: im.Height}
		for _, a := range current[itemID] {
			if a.Kind == im.Kind && a.Path == im.Path {
				c.Selected, c.Locked = true, a.Locked
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func choosableKind(kind string) bool { return kind == "poster" || kind == "backdrop" || kind == "logo" }

// ChooseArtwork makes an image of the work's the one shown, for good (admin).
func (s *Service) ChooseArtwork(ctx context.Context, p identity.Principal, itemID id.ID, kind, path string) (Detail, error) {
	if !choosableKind(kind) {
		return Detail{}, errBadArtworkKind
	}
	it, prov, ext, err := s.identified(ctx, p, itemID)
	if err != nil {
		return Detail{}, err
	}
	images, err := prov.Images(ctx, mkind(it.Kind), ext)
	if err != nil {
		return Detail{}, providerError(err)
	}
	for _, im := range images {
		if im.Kind == kind && im.Path == path {
			if err := s.curate.SetArtworkChoice(ctx, itemID, kind, "provider:"+prov.Name(), im, time.Now().UTC()); err != nil {
				return Detail{}, err
			}
			s.changed(ctx, itemID)
			return s.Get(ctx, p, itemID)
		}
	}
	return Detail{}, errUnknownImage
}

// ResetArtwork gives an image back to the automatic choice (admin).
func (s *Service) ResetArtwork(ctx context.Context, p identity.Principal, itemID id.ID, kind string) (Detail, error) {
	if !choosableKind(kind) {
		return Detail{}, errBadArtworkKind
	}
	it, prov, ext, err := s.identified(ctx, p, itemID)
	if err != nil {
		return Detail{}, err
	}
	if err := s.curate.UnlockArtwork(ctx, itemID, kind); err != nil {
		return Detail{}, err
	}
	if s.choose != nil {
		if itemID, err = s.choose(ctx, itemID, it.Kind, prov.Name(), ext); err != nil {
			return Detail{}, providerError(err)
		}
	}
	s.changed(ctx, itemID)
	return s.Get(ctx, p, itemID)
}

// Dismiss leaves an ambiguous work as it is (admin): out of the queue, not
// asked again. Choosing a match later still works.
func (s *Service) Dismiss(ctx context.Context, p identity.Principal, itemID id.ID) (Detail, error) {
	if !p.IsAdmin() {
		return Detail{}, errForbidden
	}
	if s.curate == nil {
		return Detail{}, errNoProvider
	}
	if _, err := s.adminItem(ctx, p, itemID); err != nil {
		return Detail{}, err
	}
	ok, err := s.curate.DismissReview(ctx, itemID, time.Now().UTC())
	if err != nil {
		return Detail{}, err
	}
	if !ok {
		return Detail{}, errNotInReview
	}
	s.changed(ctx, itemID)
	return s.Get(ctx, p, itemID)
}

// AdminDetail is what only an administrator reads on a work.
type AdminDetail struct {
	MatchState   MatchState        `json:"match_state"`
	ManualFields []string          `json:"manual_fields"`
	ExternalIDs  map[string]string `json:"external_ids"`
	// Card: a work held twice here, whether it makes the card (V2).
	Card *CardChoice `json:"card,omitempty"`
}

func (s *Service) adminDetail(ctx context.Context, it Item) (*AdminDetail, error) {
	a := &AdminDetail{MatchState: it.MatchState, ManualFields: []string{}, ExternalIDs: map[string]string{}}
	if s.curate == nil {
		return a, nil
	}
	fields, err := s.curate.ManualFields(ctx, it.ID)
	if err != nil {
		return nil, err
	}
	ids, err := s.curate.ExternalIDs(ctx, it.ID)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		a.ManualFields = append(a.ManualFields, apiField(f))
	}
	slices.Sort(a.ManualFields)
	if ids != nil {
		a.ExternalIDs = ids
	}
	return a, nil
}

// apiField names a stored field as the API does.
func apiField(stored string) string {
	for name, field := range correctable {
		if field == stored {
			return name
		}
	}
	return stored
}

// ParseWidth reads the width asked for an image: 0 for the default size.
func ParseWidth(v string) (int, bool) {
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false
	}
	switch n {
	case 360, 720, 1440, 2880:
		return n, true
	}
	return 0, false
}
