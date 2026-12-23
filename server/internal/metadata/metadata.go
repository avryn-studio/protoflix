// Package metadata defines what the catalogue expects from a metadata
// provider (ADR 0016), independently of any service. Adapters live in
// sub-packages (metadata/tmdb).
package metadata

import (
	"context"
	"errors"
)

// Kind of work searched.
type Kind string

// Kinds.
const (
	Movie  Kind = "movie"
	Series Kind = "series"
)

// Candidate is a search result.
type Candidate struct {
	ID            string // provider id
	Title         string
	OriginalTitle string
	EnglishTitle  string // when it differs: "Money Heist" for "La Casa de Papel"
	Year          int
	Popularity    float64
	Overview      string
	PosterPath    string // "" for none
	// AltTitles are its other names (countries, re-releases), when read:
	// AlternativeTitles fills them for the few candidates worth it.
	AltTitles []AltTitle
}

// AltTitle is another name of a work: "Avengers Endgame: Encore", the
// re-release of "Avengers: Endgame".
type AltTitle struct {
	Title string
	// ReRelease: the name of a later release, which gives a file its own
	// year (that of the re-release, not of the work).
	ReRelease bool
}

// AltTitler is a provider that knows the other names of a work (optional).
type AltTitler interface {
	AlternativeTitles(ctx context.Context, kind Kind, id string) ([]AltTitle, error)
}

// Image is an image at the provider.
type Image struct {
	Kind     string // poster, backdrop, still, logo
	Path     string // provider-relative path, fetched through Images
	Language string // ISO 639-1, "" for none
	Width    int
	Height   int
}

// Roles of a person on a work.
const (
	RoleActor    = "actor"
	RoleDirector = "director"
	RoleWriter   = "writer"
	RoleCreator  = "creator"
)

// Credit is a person on a work, most prominent first.
type Credit struct {
	ID        string // provider id of the person
	Name      string
	Role      string
	Character string // actors
	PhotoPath string // provider-relative, "" for none
}

// CollectionRef is the saga of a film.
type CollectionRef struct {
	ID, Name                 string
	PosterPath, BackdropPath string
}

// Details of a film or a series.
type Details struct {
	ID            string
	Title         string
	OriginalTitle string
	Year          int
	Overview      string
	AgeMin        *int // normalised (0, 10, 12, 16, 18); nil: unknown
	Genres        []string
	IDs           map[string]string // other providers: imdb, tvdb
	Images        []Image
	Credits       []Credit
	Collection    *CollectionRef // nil: none
	// Seasons of a series, when the source lists them with it.
	Seasons []SeasonRef
}

// SeasonRef names a season of a series; 0 is the specials.
type SeasonRef struct {
	Number   int
	Title    string
	Episodes int
	Year     int // 0: unknown
}

// Episode of a season.
type Episode struct {
	Number   int
	Title    string
	Overview string
	Still    *Image
}

// SeasonDetails of a series.
type SeasonDetails struct {
	Number   int
	Title    string
	Overview string
	Poster   *Image
	Episodes []Episode
}

// Provider is a metadata source.
type Provider interface {
	// Name is the source tag, e.g. "tmdb" (stored as "provider:tmdb").
	Name() string
	Search(ctx context.Context, kind Kind, title string, year int) ([]Candidate, error)
	Details(ctx context.Context, kind Kind, id string) (Details, error)
	Season(ctx context.Context, seriesID string, number int) (SeasonDetails, error)
	// FindByExternal resolves another provider's id (e.g. an IMDb id from an
	// NFO) to this provider's id; "" when unknown.
	FindByExternal(ctx context.Context, kind Kind, provider, id string) (string, error)
	// Images lists what a work could show, the provider's order: posters,
	// backdrops, logos.
	Images(ctx context.Context, kind Kind, id string) ([]Image, error)
	// Image fetches an image (bounded size).
	Image(ctx context.Context, path, size string) ([]byte, string, error)
}

// Video is a video of a work at a provider.
type Video struct {
	Key      string // on YouTube
	Kind     string // trailer, teaser
	Name     string
	Language string // ISO 639-1, "" when unknown
	Official bool
}

// VideoProvider also knows the videos of works.
type VideoProvider interface {
	Name() string
	// Videos lists the videos of a work, most interesting first.
	Videos(ctx context.Context, kind Kind, id string) ([]Video, error)
}

// MusicRelease is an edition of an album at a provider.
type MusicRelease struct {
	ID, GroupID   string
	Title, Artist string
	Date          string // YYYY, YYYY-MM or YYYY-MM-DD; "" when unknown
	Score         int    // the provider's confidence, of 100
	Tracks        int
}

// MusicSource knows albums and their pictures.
type MusicSource interface {
	Name() string
	Search(ctx context.Context, album, artist string) ([]MusicRelease, error)
	// Cover fetches a picture: ErrNotFound when there is none.
	Cover(ctx context.Context, kind, id string) ([]byte, error)
}

// Errors.
var (
	ErrNotFound     = errors.New("metadata: not found at the provider")
	ErrUnauthorized = errors.New("metadata: the provider refused the API key")
	ErrUnavailable  = errors.New("metadata: provider unavailable")
)

// PersonDetails is what a person's page tells beyond the works. Dates are
// YYYY-MM-DD, "" when unknown.
type PersonDetails struct {
	Biography          string
	Birthday, Deathday string
	Birthplace         string
}

// PersonSource knows about people (Credit.ID).
type PersonSource interface {
	Person(ctx context.Context, id string) (PersonDetails, error)
}

// SagaPart is a work of a saga at the provider.
type SagaPart struct {
	ID         string // provider id of the film
	Title      string
	Year       int // 0: unknown
	PosterPath string
}

// SagaSource lists the works of a saga (CollectionRef.ID), in their order.
type SagaSource interface {
	Saga(ctx context.Context, id string) ([]SagaPart, error)
}
