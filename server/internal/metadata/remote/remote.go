// Package remote is the port of films and series metadata through a module (a
// graph, ADR 0038): the same requests as the provider the server holds
// (metadata.Provider), and the answers checked the same way before the
// catalogue reads them. The catalogue keeps TMDB's ids: a module in this role
// speaks them, whatever service it asks. Both sides of the protocol are here.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/modules/protocol"
)

// The calls a metadata module answers.
const (
	MethodSearch  = "metadata.search"
	MethodDetails = "metadata.details"
	MethodSeason  = "metadata.season"
	MethodFind    = "metadata.find"
	MethodImages  = "metadata.images"
	MethodImage   = "metadata.image"
	MethodVideos  = "metadata.videos"
)

// Refusal codes a module gives.
const (
	CodeNotFound     = "metadata_not_found"
	CodeUnauthorized = "metadata_unauthorized"
)

// Limits on what comes back.
const (
	callLimit     = 45 * time.Second
	maxCandidates = 40
	maxImages     = 200
	maxCredits    = 60
	maxGenres     = 20
	maxEpisodes   = 500
	maxVideos     = 50
	maxText       = 4000
	maxImage      = 8 << 20
)

var (
	// ImagePath is what an image's path may be: it names a file of the cache.
	ImagePath = regexp.MustCompile(`^/[A-Za-z0-9_\-]+\.(jpg|png|webp)$`)
	// ImageSize is a size the server asks for.
	ImageSize = regexp.MustCompile(`^(w\d{2,4}|h\d{2,4}|original)$`)
	idPattern = regexp.MustCompile(`^[0-9]{1,12}$`)
	extID     = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)
	videoKey  = regexp.MustCompile(`^[A-Za-z0-9_\-]{1,32}$`)
)

type candidate struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title,omitempty"`
	EnglishTitle  string  `json:"english_title,omitempty"`
	Year          int     `json:"year,omitempty"`
	Popularity    float64 `json:"popularity,omitempty"`
	Overview      string  `json:"overview,omitempty"`
	PosterPath    string  `json:"poster_path,omitempty"`
}

type image struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Language string `json:"language,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

type credit struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Character string `json:"character,omitempty"`
	PhotoPath string `json:"photo_path,omitempty"`
}

type collection struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	PosterPath   string `json:"poster_path,omitempty"`
	BackdropPath string `json:"backdrop_path,omitempty"`
}

type details struct {
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	OriginalTitle string            `json:"original_title,omitempty"`
	Year          int               `json:"year,omitempty"`
	Overview      string            `json:"overview,omitempty"`
	AgeMin        *int              `json:"age_min,omitempty"`
	Genres        []string          `json:"genres,omitempty"`
	IDs           map[string]string `json:"ids,omitempty"`
	Images        []image           `json:"images,omitempty"`
	Credits       []credit          `json:"credits,omitempty"`
	Collection    *collection       `json:"collection,omitempty"`
}

type episode struct {
	Number   int    `json:"number"`
	Title    string `json:"title,omitempty"`
	Overview string `json:"overview,omitempty"`
	Still    *image `json:"still,omitempty"`
}

type season struct {
	Number   int       `json:"number"`
	Title    string    `json:"title,omitempty"`
	Overview string    `json:"overview,omitempty"`
	Poster   *image    `json:"poster,omitempty"`
	Episodes []episode `json:"episodes,omitempty"`
}

type video struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Name     string `json:"name,omitempty"`
	Language string `json:"language,omitempty"`
	Official bool   `json:"official,omitempty"`
}

type picture struct {
	Data        []byte `json:"data"`
	ContentType string `json:"content_type,omitempty"`
}

// Requests.
type (
	searchRequest struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		Year  int    `json:"year,omitempty"`
	}
	workRequest struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	seasonRequest struct {
		SeriesID string `json:"series_id"`
		Number   int    `json:"number"`
	}
	findRequest struct {
		Kind     string `json:"kind"`
		Provider string `json:"provider"`
		ID       string `json:"id"`
	}
	imageRequest struct {
		Path string `json:"path"`
		Size string `json:"size"`
	}
)

// Provider is the server's side: a metadata.Provider reached through a module.
type Provider struct {
	Call func(ctx context.Context, method string, params, result any) error
}

var (
	_ metadata.Provider      = Provider{}
	_ metadata.VideoProvider = Provider{}
)

// Name is the catalogue's: a module in this role speaks TMDB's ids.
func (Provider) Name() string { return "tmdb" }

func (p Provider) call(ctx context.Context, method string, params, result any) error {
	limited, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	err := p.Call(limited, method, params, result)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var e *protocol.Error
	if errors.As(err, &e) {
		switch e.Code {
		case CodeNotFound:
			return metadata.ErrNotFound
		case CodeUnauthorized:
			return metadata.ErrUnauthorized
		}
		return fmt.Errorf("%w: %s", metadata.ErrUnavailable, protocol.Text(e.Message))
	}
	return fmt.Errorf("%w: the module does not answer", metadata.ErrUnavailable)
}

func text(s string) string {
	s = protocol.Text(s)
	if len(s) > maxText {
		s = s[:maxText]
	}
	return s
}

func path(p string) string {
	if ImagePath.MatchString(p) {
		return p
	}
	return ""
}

func (im image) port() (metadata.Image, bool) {
	if !slices.Contains([]string{"poster", "backdrop", "still", "logo"}, im.Kind) || !ImagePath.MatchString(im.Path) || len(im.Language) > 8 {
		return metadata.Image{}, false
	}
	return metadata.Image{Kind: im.Kind, Path: im.Path, Language: protocol.Text(im.Language), Width: max(im.Width, 0), Height: max(im.Height, 0)}, true
}

func images(list []image) []metadata.Image {
	var out []metadata.Image
	for _, im := range list {
		if len(out) == maxImages {
			break
		}
		if x, ok := im.port(); ok {
			out = append(out, x)
		}
	}
	return out
}

// Search implements metadata.Provider.
func (p Provider) Search(ctx context.Context, kind metadata.Kind, title string, year int) ([]metadata.Candidate, error) {
	var a struct {
		Candidates []candidate `json:"candidates"`
	}
	if err := p.call(ctx, MethodSearch, searchRequest{string(kind), title, year}, &a); err != nil {
		return nil, err
	}
	out := []metadata.Candidate{}
	for _, c := range a.Candidates {
		if len(out) == maxCandidates {
			break
		}
		if !idPattern.MatchString(c.ID) {
			continue
		}
		out = append(out, metadata.Candidate{ID: c.ID, Title: text(c.Title), OriginalTitle: text(c.OriginalTitle), EnglishTitle: text(c.EnglishTitle),
			Year: max(c.Year, 0), Popularity: max(c.Popularity, 0), Overview: text(c.Overview), PosterPath: path(c.PosterPath)})
	}
	return out, nil
}

var ages = []int{0, 10, 12, 16, 18}

// Details implements metadata.Provider.
func (p Provider) Details(ctx context.Context, kind metadata.Kind, id string) (metadata.Details, error) {
	if !idPattern.MatchString(id) {
		return metadata.Details{}, metadata.ErrNotFound
	}
	var d details
	if err := p.call(ctx, MethodDetails, workRequest{string(kind), id}, &d); err != nil {
		return metadata.Details{}, err
	}
	if !idPattern.MatchString(d.ID) {
		return metadata.Details{}, fmt.Errorf("%w: the module gave no id", metadata.ErrUnavailable)
	}
	out := metadata.Details{ID: d.ID, Title: text(d.Title), OriginalTitle: text(d.OriginalTitle), Year: max(d.Year, 0), Overview: text(d.Overview),
		IDs: map[string]string{}, Images: images(d.Images)}
	if d.AgeMin != nil && slices.Contains(ages, *d.AgeMin) {
		a := *d.AgeMin
		out.AgeMin = &a
	}
	for _, g := range d.Genres {
		if len(out.Genres) < maxGenres && g != "" {
			out.Genres = append(out.Genres, text(g))
		}
	}
	for _, k := range []string{"imdb", "tvdb"} {
		if v := d.IDs[k]; extID.MatchString(v) {
			out.IDs[k] = v
		}
	}
	for _, c := range d.Credits {
		if len(out.Credits) == maxCredits {
			break
		}
		if !idPattern.MatchString(c.ID) || !slices.Contains([]string{metadata.RoleActor, metadata.RoleDirector, metadata.RoleWriter, metadata.RoleCreator}, c.Role) {
			continue
		}
		out.Credits = append(out.Credits, metadata.Credit{ID: c.ID, Name: text(c.Name), Role: c.Role, Character: text(c.Character), PhotoPath: path(c.PhotoPath)})
	}
	if c := d.Collection; c != nil && idPattern.MatchString(c.ID) {
		out.Collection = &metadata.CollectionRef{ID: c.ID, Name: text(c.Name), PosterPath: path(c.PosterPath), BackdropPath: path(c.BackdropPath)}
	}
	return out, nil
}

// Season implements metadata.Provider.
func (p Provider) Season(ctx context.Context, seriesID string, number int) (metadata.SeasonDetails, error) {
	if !idPattern.MatchString(seriesID) {
		return metadata.SeasonDetails{}, metadata.ErrNotFound
	}
	var s season
	if err := p.call(ctx, MethodSeason, seasonRequest{seriesID, number}, &s); err != nil {
		return metadata.SeasonDetails{}, err
	}
	out := metadata.SeasonDetails{Number: number, Title: text(s.Title), Overview: text(s.Overview)}
	if s.Poster != nil {
		s.Poster.Kind = "poster"
		if im, ok := s.Poster.port(); ok {
			out.Poster = &im
		}
	}
	for _, e := range s.Episodes {
		if len(out.Episodes) == maxEpisodes {
			break
		}
		ep := metadata.Episode{Number: max(e.Number, 0), Title: text(e.Title), Overview: text(e.Overview)}
		if e.Still != nil {
			e.Still.Kind = "still"
			if im, ok := e.Still.port(); ok {
				ep.Still = &im
			}
		}
		out.Episodes = append(out.Episodes, ep)
	}
	return out, nil
}

// FindByExternal implements metadata.Provider.
func (p Provider) FindByExternal(ctx context.Context, kind metadata.Kind, provider, id string) (string, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := p.call(ctx, MethodFind, findRequest{string(kind), provider, id}, &a); err != nil {
		return "", err
	}
	if a.ID != "" && !idPattern.MatchString(a.ID) {
		return "", nil
	}
	return a.ID, nil
}

// Images implements metadata.Provider.
func (p Provider) Images(ctx context.Context, kind metadata.Kind, id string) ([]metadata.Image, error) {
	if !idPattern.MatchString(id) {
		return nil, metadata.ErrNotFound
	}
	var a struct {
		Images []image `json:"images"`
	}
	if err := p.call(ctx, MethodImages, workRequest{string(kind), id}, &a); err != nil {
		return nil, err
	}
	return images(a.Images), nil
}

// Image implements metadata.Provider: the bytes are checked to be an image of a
// kind the server serves, whatever the module says they are.
func (p Provider) Image(ctx context.Context, path, size string) ([]byte, string, error) {
	if !ImagePath.MatchString(path) || !ImageSize.MatchString(size) {
		return nil, "", metadata.ErrNotFound
	}
	var a picture
	if err := p.call(ctx, MethodImage, imageRequest{path, size}, &a); err != nil {
		return nil, "", err
	}
	if len(a.Data) == 0 || len(a.Data) > maxImage {
		return nil, "", fmt.Errorf("%w: an empty or too large image", metadata.ErrUnavailable)
	}
	ct := http.DetectContentType(a.Data)
	if ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		return nil, "", fmt.Errorf("%w: not an image (%s)", metadata.ErrUnavailable, ct)
	}
	return a.Data, ct, nil
}

// Videos implements metadata.VideoProvider.
func (p Provider) Videos(ctx context.Context, kind metadata.Kind, id string) ([]metadata.Video, error) {
	var a struct {
		Videos []video `json:"videos"`
	}
	if err := p.call(ctx, MethodVideos, workRequest{string(kind), id}, &a); err != nil {
		return nil, err
	}
	var out []metadata.Video
	for _, v := range a.Videos {
		if len(out) == maxVideos {
			break
		}
		if !videoKey.MatchString(v.Key) {
			continue
		}
		if v.Kind != "trailer" && v.Kind != "teaser" {
			continue
		}
		out = append(out, metadata.Video{Key: v.Key, Kind: v.Kind, Name: text(v.Name), Language: text(v.Language), Official: v.Official})
	}
	return out, nil
}

// Handle answers the server's calls in a module, with the given provider: the
// module in Go side, used by the tests that compare a graph with it.
func Handle(ctx context.Context, p metadata.Provider, method string, params json.RawMessage) (any, error) {
	fail := func(err error) error {
		switch {
		case errors.Is(err, metadata.ErrNotFound):
			return protocol.Errorf(CodeNotFound, "%s", err.Error())
		case errors.Is(err, metadata.ErrUnauthorized):
			return protocol.Errorf(CodeUnauthorized, "%s", err.Error())
		}
		return protocol.Errorf(protocol.CodeUnavailable, "%s", err.Error())
	}
	read := func(v any) error { return json.Unmarshal(params, v) }
	switch method {
	case MethodSearch:
		var q searchRequest
		if err := read(&q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		list, err := p.Search(ctx, metadata.Kind(q.Kind), q.Title, q.Year)
		if err != nil {
			return nil, fail(err)
		}
		out := []candidate{}
		for _, c := range list {
			out = append(out, candidate{c.ID, c.Title, c.OriginalTitle, c.EnglishTitle, c.Year, c.Popularity, c.Overview, c.PosterPath})
		}
		return map[string]any{"candidates": out}, nil
	case MethodDetails:
		var q workRequest
		if err := read(&q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		d, err := p.Details(ctx, metadata.Kind(q.Kind), q.ID)
		if err != nil {
			return nil, fail(err)
		}
		out := details{ID: d.ID, Title: d.Title, OriginalTitle: d.OriginalTitle, Year: d.Year, Overview: d.Overview, AgeMin: d.AgeMin, Genres: d.Genres, IDs: d.IDs}
		for _, im := range d.Images {
			out.Images = append(out.Images, image(im))
		}
		for _, c := range d.Credits {
			out.Credits = append(out.Credits, credit(c))
		}
		if c := d.Collection; c != nil {
			out.Collection = &collection{c.ID, c.Name, c.PosterPath, c.BackdropPath}
		}
		return out, nil
	case MethodSeason:
		var q seasonRequest
		if err := read(&q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		s, err := p.Season(ctx, q.SeriesID, q.Number)
		if err != nil {
			return nil, fail(err)
		}
		out := season{Number: s.Number, Title: s.Title, Overview: s.Overview}
		if s.Poster != nil {
			im := image(*s.Poster)
			out.Poster = &im
		}
		for _, e := range s.Episodes {
			ep := episode{Number: e.Number, Title: e.Title, Overview: e.Overview}
			if e.Still != nil {
				im := image(*e.Still)
				ep.Still = &im
			}
			out.Episodes = append(out.Episodes, ep)
		}
		return out, nil
	case MethodFind:
		var q findRequest
		if err := read(&q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		id, err := p.FindByExternal(ctx, metadata.Kind(q.Kind), q.Provider, q.ID)
		if err != nil {
			return nil, fail(err)
		}
		return map[string]string{"id": id}, nil
	case MethodImages:
		var q workRequest
		if err := read(&q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		list, err := p.Images(ctx, metadata.Kind(q.Kind), q.ID)
		if err != nil {
			return nil, fail(err)
		}
		out := []image{}
		for _, im := range list {
			out = append(out, image(im))
		}
		return map[string]any{"images": out}, nil
	case MethodImage:
		var q imageRequest
		if err := read(&q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		data, ct, err := p.Image(ctx, q.Path, q.Size)
		if err != nil {
			return nil, fail(err)
		}
		return picture{data, ct}, nil
	case MethodVideos:
		vp, ok := p.(metadata.VideoProvider)
		if !ok {
			return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
		}
		var q workRequest
		if err := read(&q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		list, err := vp.Videos(ctx, metadata.Kind(q.Kind), q.ID)
		if err != nil {
			return nil, fail(err)
		}
		out := []video{}
		for _, v := range list {
			out = append(out, video(v))
		}
		return map[string]any{"videos": out}, nil
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
}
