// Package tmdb is the TMDB adapter of metadata.Provider (ADR 0016).
//
// The administrator enables it with their own API key (v3 key or v4 read
// access token) and accepts TMDB's terms. Requests go through the
// restricted outbound client (api.themoviedb.org and image.tmdb.org only),
// spaced to stay well under TMDB's rate limits. Images are fetched by the
// server and cached: clients never contact TMDB.
//
// Attribution required by TMDB: the constant Attribution, in the words of its
// terms of use.
package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/catalog/rating"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/outbound"
)

// Hosts called by the adapter (module manifest).
const (
	APIHost   = "api.themoviedb.org"
	ImageHost = "image.tmdb.org"
)

// Attribution must be shown wherever TMDB data is used.
const Attribution = "This product uses TMDB and the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB."

// Options configure a Client.
type Options struct {
	Key      string // v3 API key (32 hex) or v4 read access token
	Language string // e.g. "fr-FR"
	// Base URLs, for tests; default https://api.themoviedb.org/3 and
	// https://image.tmdb.org/t/p.
	APIBase, ImageBase string
	HTTP               *outbound.Client // default: restricted client on the TMDB hosts
}

// Client talks to TMDB.
type Client struct {
	o       Options
	http    *outbound.Client
	country string // certification country, from the language (FR, US…)
}

var v3Key = regexp.MustCompile(`^[0-9a-f]{32}$`)

// New returns a TMDB client.

// youTubeKey is what a YouTube video id looks like: nothing else goes into a player address (audit V1, 4.2).
var youTubeKey = regexp.MustCompile(`^[A-Za-z0-9_\-]{1,32}$`)

func New(o Options) *Client {
	if o.APIBase == "" {
		o.APIBase = "https://" + APIHost + "/3"
	}
	if o.ImageBase == "" {
		o.ImageBase = "https://" + ImageHost + "/t/p"
	}
	if o.Language == "" {
		o.Language = "fr-FR"
	}
	if o.HTTP == nil {
		// ~4 requests per second: far below TMDB's limits.
		o.HTTP = outbound.New(outbound.Options{Hosts: []string{APIHost, ImageHost}, MinInterval: 250 * time.Millisecond,
			MaxBody: 8 << 20, UserAgent: "ProtoFlix (+metadata)"})
	}
	c := &Client{o: o, http: o.HTTP, country: "US"}
	if _, cc, ok := strings.Cut(o.Language, "-"); ok && len(cc) == 2 {
		c.country = strings.ToUpper(cc)
	}
	return c
}

var _ metadata.Provider = (*Client)(nil)

// Name is the source tag.
func (c *Client) Name() string { return "tmdb" }

// get calls an API path and decodes JSON into v.
func (c *Client) get(ctx context.Context, path string, q url.Values, v any) error {
	if q == nil {
		q = url.Values{}
	}
	h := http.Header{"Accept": {"application/json"}}
	key := strings.TrimSpace(c.o.Key)
	if v3Key.MatchString(key) {
		q.Set("api_key", key)
	} else {
		h.Set("Authorization", "Bearer "+key)
	}
	u := c.o.APIBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	resp, err := c.http.Get(ctx, u, h)
	if err != nil {
		return fmt.Errorf("%w: %w", metadata.ErrUnavailable, err)
	}
	switch {
	case resp.Status == http.StatusUnauthorized:
		return metadata.ErrUnauthorized
	case resp.Status == http.StatusNotFound:
		return metadata.ErrNotFound
	case resp.Status != http.StatusOK:
		return fmt.Errorf("%w: TMDB answered %d", metadata.ErrUnavailable, resp.Status)
	}
	if err := json.Unmarshal(resp.Body, v); err != nil {
		return fmt.Errorf("%w: unexpected TMDB answer: %v", metadata.ErrUnavailable, err)
	}
	return nil
}

// Check validates the key (module health).
func (c *Client) Check(ctx context.Context) error {
	var v struct{}
	return c.get(ctx, "/configuration", nil, &v)
}

func year(date string) int {
	if len(date) >= 4 {
		y, _ := strconv.Atoi(date[:4])
		return y
	}
	return 0
}

// Search finds films or series by title, optionally by year.
func (c *Client) Search(ctx context.Context, kind metadata.Kind, title string, yr int) ([]metadata.Candidate, error) {
	out, err := c.search(ctx, kind, title, yr, c.o.Language)
	if err != nil {
		return nil, err
	}
	// A name in another language than the catalogue's finds nothing, or the wrong
	// film: a file may well say "Money Heist" for "La Casa de Papel".
	if strings.HasPrefix(c.o.Language, "en") || slices.ContainsFunc(out, func(x metadata.Candidate) bool {
		return naming.Key(x.Title) == naming.Key(title) || naming.Key(x.OriginalTitle) == naming.Key(title)
	}) {
		return withoutEmpty(out), nil
	}
	english, err := c.search(ctx, kind, title, yr, "en-US")
	if err != nil {
		return nil, err
	}
	for _, e := range english {
		e.EnglishTitle, e.Title = e.Title, ""
		i := slices.IndexFunc(out, func(x metadata.Candidate) bool { return x.ID == e.ID })
		if i >= 0 {
			out[i].EnglishTitle = e.EnglishTitle
			continue
		}
		e.Title = first(e.OriginalTitle, e.EnglishTitle)
		out = append(out, e)
	}
	return withoutEmpty(out), nil
}

// withoutEmpty sets aside entries with nothing in them: a blank homonym must not
// beat the real work on its name alone. Unless there is nothing else.
func withoutEmpty(list []metadata.Candidate) []metadata.Candidate {
	kept := slices.DeleteFunc(slices.Clone(list), func(x metadata.Candidate) bool {
		return x.Year == 0 && x.PosterPath == "" && x.Overview == ""
	})
	if len(kept) == 0 {
		return list
	}
	return kept
}

func (c *Client) search(ctx context.Context, kind metadata.Kind, title string, yr int, language string) ([]metadata.Candidate, error) {
	q := url.Values{"query": {title}, "language": {language}, "include_adult": {"false"}}
	path := "/search/movie"
	if kind == metadata.Series {
		path = "/search/tv"
		if yr > 0 {
			q.Set("first_air_date_year", strconv.Itoa(yr))
		}
	} else if yr > 0 {
		q.Set("year", strconv.Itoa(yr))
	}
	var r struct {
		Results []struct {
			ID            int64   `json:"id"`
			Title         string  `json:"title"`
			Name          string  `json:"name"`
			OriginalTitle string  `json:"original_title"`
			OriginalName  string  `json:"original_name"`
			ReleaseDate   string  `json:"release_date"`
			FirstAirDate  string  `json:"first_air_date"`
			Popularity    float64 `json:"popularity"`
			Overview      string  `json:"overview"`
			PosterPath    string  `json:"poster_path"`
		} `json:"results"`
	}
	if err := c.get(ctx, path, q, &r); err != nil {
		return nil, err
	}
	out := make([]metadata.Candidate, 0, len(r.Results))
	for i, x := range r.Results {
		if i == 20 {
			break
		}
		out = append(out, metadata.Candidate{ID: strconv.FormatInt(x.ID, 10), Title: first(x.Title, x.Name),
			OriginalTitle: first(x.OriginalTitle, x.OriginalName), Year: year(first(x.ReleaseDate, x.FirstAirDate)),
			Popularity: x.Popularity, Overview: x.Overview, PosterPath: validImage(x.PosterPath)})
	}
	return out, nil
}

// AlternativeTitles lists a work's other names: in other countries, and of
// its re-releases (type "re-release", "Infinity Vision re-release"…).
func (c *Client) AlternativeTitles(ctx context.Context, kind metadata.Kind, id string) ([]metadata.AltTitle, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, metadata.ErrNotFound
	}
	path := "/movie/" + id + "/alternative_titles"
	if kind == metadata.Series {
		path = "/tv/" + id + "/alternative_titles"
	}
	type alt struct {
		Title string `json:"title"`
		Type  string `json:"type"`
	}
	var r struct {
		Titles  []alt `json:"titles"`  // films
		Results []alt `json:"results"` // series
	}
	if err := c.get(ctx, path, nil, &r); err != nil {
		return nil, err
	}
	var out []metadata.AltTitle
	for _, a := range append(r.Titles, r.Results...) {
		if a.Title == "" || len(out) == 100 {
			continue
		}
		out = append(out, metadata.AltTitle{Title: a.Title, ReRelease: strings.Contains(strings.ToLower(a.Type), "re-release")})
	}
	return out, nil
}

type imageList struct {
	FilePath string  `json:"file_path"`
	Lang     *string `json:"iso_639_1"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
}

// Details reads a film or a series, with certification and other ids.
func (c *Client) Details(ctx context.Context, kind metadata.Kind, id string) (metadata.Details, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return metadata.Details{}, metadata.ErrNotFound
	}
	lang := strings.SplitN(c.o.Language, "-", 2)[0]
	q := url.Values{"language": {c.o.Language}, "include_image_language": {lang + ",en,null"}}
	var r struct {
		ID            int64  `json:"id"`
		Title         string `json:"title"`
		Name          string `json:"name"`
		OriginalTitle string `json:"original_title"`
		OriginalName  string `json:"original_name"`
		ReleaseDate   string `json:"release_date"`
		FirstAirDate  string `json:"first_air_date"`
		Overview      string `json:"overview"`
		PosterPath    string `json:"poster_path"`
		BackdropPath  string `json:"backdrop_path"`
		Genres        []struct {
			Name string `json:"name"`
		} `json:"genres"`
		ReleaseDates struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Dates   []struct {
					Certification string `json:"certification"`
				} `json:"release_dates"`
			} `json:"results"`
		} `json:"release_dates"`
		ContentRatings struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Rating  string `json:"rating"`
			} `json:"results"`
		} `json:"content_ratings"`
		ExternalIDs struct {
			IMDb string `json:"imdb_id"`
			TVDb *int64 `json:"tvdb_id"`
		} `json:"external_ids"`
		Credits struct {
			Cast []struct {
				tmdbPerson
				Character string `json:"character"`
			} `json:"cast"`
			Crew []struct {
				tmdbPerson
				Job string `json:"job"`
			} `json:"crew"`
		} `json:"credits"`
		CreatedBy []tmdbPerson `json:"created_by"`
		Seasons   []struct {
			Number   int    `json:"season_number"`
			Name     string `json:"name"`
			Episodes int    `json:"episode_count"`
			AirDate  string `json:"air_date"`
		} `json:"seasons"`
		Saga *struct {
			ID           int64  `json:"id"`
			Name         string `json:"name"`
			PosterPath   string `json:"poster_path"`
			BackdropPath string `json:"backdrop_path"`
		} `json:"belongs_to_collection"`
		Images struct {
			Posters   []imageList `json:"posters"`
			Backdrops []imageList `json:"backdrops"`
			Logos     []imageList `json:"logos"`
		} `json:"images"`
	}
	path := "/movie/" + id
	q.Set("append_to_response", "release_dates,external_ids,images,credits")
	if kind == metadata.Series {
		path = "/tv/" + id
		q.Set("append_to_response", "content_ratings,external_ids,images,credits")
	}
	if err := c.get(ctx, path, q, &r); err != nil {
		return metadata.Details{}, err
	}
	d := metadata.Details{ID: strconv.FormatInt(r.ID, 10), Title: first(r.Title, r.Name),
		OriginalTitle: first(r.OriginalTitle, r.OriginalName), Year: year(first(r.ReleaseDate, r.FirstAirDate)),
		Overview: r.Overview, IDs: map[string]string{}}
	for _, g := range r.Genres {
		d.Genres = append(d.Genres, c.localGenre(g.Name))
	}
	for _, s := range r.Seasons {
		if s.Number >= 0 && len(d.Seasons) < maxSeasons {
			d.Seasons = append(d.Seasons, metadata.SeasonRef{Number: s.Number, Title: s.Name, Episodes: max(s.Episodes, 0), Year: year(s.AirDate)})
		}
	}
	certs := map[string]string{}
	for _, rd := range r.ReleaseDates.Results {
		for _, x := range rd.Dates {
			if x.Certification != "" && certs[rd.Country] == "" {
				certs[rd.Country] = x.Certification
			}
		}
	}
	for _, cr := range r.ContentRatings.Results {
		if cr.Rating != "" {
			certs[cr.Country] = cr.Rating
		}
	}
	for _, cc := range []string{c.country, "FR", "US"} {
		if a := rating.Normalize(certs[cc]); a != nil {
			d.AgeMin = a
			break
		}
	}
	if r.ExternalIDs.IMDb != "" {
		d.IDs["imdb"] = r.ExternalIDs.IMDb
	}
	if r.ExternalIDs.TVDb != nil && *r.ExternalIDs.TVDb > 0 {
		d.IDs["tvdb"] = strconv.FormatInt(*r.ExternalIDs.TVDb, 10)
	}
	d.Images = append(d.Images, pick("poster", r.PosterPath, r.Images.Posters, lang)...)
	d.Images = append(d.Images, pick("backdrop", r.BackdropPath, r.Images.Backdrops, "")...)
	d.Images = append(d.Images, pick("logo", "", r.Images.Logos, lang)...)
	for _, p := range r.CreatedBy {
		d.Credits = append(d.Credits, p.credit(metadata.RoleCreator, ""))
	}
	directors, writers := 0, 0
	for _, p := range r.Credits.Crew {
		switch {
		case p.Job == "Director" && directors < maxDirectors:
			directors++
			d.Credits = append(d.Credits, p.credit(metadata.RoleDirector, ""))
		case (p.Job == "Screenplay" || p.Job == "Writer") && writers < maxWriters:
			writers++
			d.Credits = append(d.Credits, p.credit(metadata.RoleWriter, ""))
		}
	}
	for i, p := range r.Credits.Cast {
		if i == maxActors {
			break
		}
		d.Credits = append(d.Credits, p.credit(metadata.RoleActor, c.localRole(p.Character)))
	}
	if r.Saga != nil && r.Saga.ID > 0 {
		d.Collection = &metadata.CollectionRef{ID: strconv.FormatInt(r.Saga.ID, 10), Name: r.Saga.Name,
			PosterPath: validImage(r.Saga.PosterPath), BackdropPath: validImage(r.Saga.BackdropPath)}
	}
	return d, nil
}

// TMDB gives these in English whatever the language asked.
var (
	frenchGenres = map[string]string{"Action & Adventure": "Action & Aventure", "Sci-Fi & Fantasy": "Science-Fiction & Fantastique",
		"War & Politics": "Guerre & Politique", "Kids": "Enfants", "News": "Actualités", "Reality": "Téléréalité", "Soap": "Feuilleton", "Talk": "Talk-show"}
	frenchRoles = strings.NewReplacer("(voice)", "(voix)", "(uncredited)", "(non crédité)", "(archive footage)", "(images d'archives)")
)

// videoFallback: many works only have a trailer in English.
const videoFallback = "en-US"

// Videos lists the trailers and teasers of a work on YouTube: the configured
// language first, then English; official ones first, trailers before teasers.
func (c *Client) Videos(ctx context.Context, kind metadata.Kind, id string) ([]metadata.Video, error) {
	p := "/movie/" + url.PathEscape(id) + "/videos"
	if kind == metadata.Series {
		p = "/tv/" + url.PathEscape(id) + "/videos"
	}
	langs := []string{c.o.Language}
	if c.o.Language != videoFallback {
		langs = append(langs, videoFallback)
	}
	kinds := map[string]string{"Trailer": "trailer", "Teaser": "teaser"}
	var out []metadata.Video
	for _, l := range langs {
		var r struct {
			Results []struct {
				Language string `json:"iso_639_1"`
				Name     string `json:"name"`
				Key      string `json:"key"`
				Site     string `json:"site"`
				Type     string `json:"type"`
				Official bool   `json:"official"`
			} `json:"results"`
		}
		if err := c.get(ctx, p, url.Values{"language": {l}}, &r); err != nil {
			return nil, err
		}
		var some []metadata.Video
		for _, v := range r.Results {
			if v.Site == "YouTube" && kinds[v.Type] != "" && youTubeKey.MatchString(v.Key) {
				some = append(some, metadata.Video{Key: v.Key, Kind: kinds[v.Type], Name: v.Name, Language: v.Language, Official: v.Official})
			}
		}
		rank := func(v metadata.Video) int {
			n := 0
			if !v.Official {
				n += 2
			}
			if v.Kind != "trailer" {
				n++
			}
			return n
		}
		slices.SortStableFunc(some, func(a, b metadata.Video) int { return rank(a) - rank(b) })
		out = append(out, some...)
	}
	return out, nil
}

func (c *Client) french() bool { return strings.HasPrefix(c.o.Language, "fr") }

func (c *Client) localGenre(name string) string {
	if f, ok := frenchGenres[name]; ok && c.french() {
		return f
	}
	return name
}

func (c *Client) localRole(role string) string {
	if c.french() {
		return frenchRoles.Replace(role)
	}
	return role
}

// What a work keeps of its credits: who a viewer looks for, not the whole crew.
const (
	maxActors    = 20
	maxSeasons   = 200
	maxDirectors = 5
	maxWriters   = 5
)

type tmdbPerson struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	ProfilePath string `json:"profile_path"`
}

func (p tmdbPerson) credit(role, character string) metadata.Credit {
	return metadata.Credit{ID: strconv.FormatInt(p.ID, 10), Name: p.Name, Role: role, Character: character, PhotoPath: validImage(p.ProfilePath)}
}

// pick chooses one image: in the language when there is one, else the
// default path, else the first listed. Backdrops prefer no text.
func pick(kind, def string, list []imageList, lang string) []metadata.Image {
	// Only images the server can serve: many TMDB logos are SVG.
	list = slices.DeleteFunc(slices.Clone(list), func(im imageList) bool { return !imagePath.MatchString(im.FilePath) })
	if !imagePath.MatchString(def) {
		def = ""
	}
	choose := func(want string, null bool) *imageList {
		for i := range list {
			l := list[i].Lang
			if (null && l == nil) || (!null && l != nil && *l == want) {
				return &list[i]
			}
		}
		return nil
	}
	var im *imageList
	if lang != "" {
		im = choose(lang, false)
	} else {
		im = choose("", true)
	}
	if im == nil && def != "" {
		return []metadata.Image{{Kind: kind, Path: def}}
	}
	if im == nil && len(list) > 0 && kind != "logo" {
		im = &list[0]
	}
	if im == nil {
		return nil
	}
	out := metadata.Image{Kind: kind, Path: im.FilePath, Width: im.Width, Height: im.Height}
	if im.Lang != nil {
		out.Language = *im.Lang
	}
	return []metadata.Image{out}
}

func validImage(p string) string {
	if imagePath.MatchString(p) {
		return p
	}
	return ""
}

// imagesPerKind bounds a listing: a famous film has hundreds.
const imagesPerKind = 40

// Images lists the images of a film or a series: those the server can serve.
func (c *Client) Images(ctx context.Context, kind metadata.Kind, id string) ([]metadata.Image, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, metadata.ErrNotFound
	}
	lang := strings.SplitN(c.o.Language, "-", 2)[0]
	path := "/movie/" + id + "/images"
	if kind == metadata.Series {
		path = "/tv/" + id + "/images"
	}
	var r struct {
		Posters   []imageList `json:"posters"`
		Backdrops []imageList `json:"backdrops"`
		Logos     []imageList `json:"logos"`
	}
	if err := c.get(ctx, path, url.Values{"include_image_language": {lang + ",en,null"}}, &r); err != nil {
		return nil, err
	}
	var out []metadata.Image
	for _, g := range []struct {
		kind string
		list []imageList
	}{{"poster", r.Posters}, {"backdrop", r.Backdrops}, {"logo", r.Logos}} {
		n := 0
		for _, im := range g.list {
			if n == imagesPerKind || !imagePath.MatchString(im.FilePath) {
				continue
			}
			n++
			x := metadata.Image{Kind: g.kind, Path: im.FilePath, Width: im.Width, Height: im.Height}
			if im.Lang != nil {
				x.Language = *im.Lang
			}
			out = append(out, x)
		}
	}
	return out, nil
}

// Season reads one season of a series.
func (c *Client) Season(ctx context.Context, seriesID string, number int) (metadata.SeasonDetails, error) {
	if _, err := strconv.ParseInt(seriesID, 10, 64); err != nil {
		return metadata.SeasonDetails{}, metadata.ErrNotFound
	}
	var r struct {
		Name       string `json:"name"`
		Overview   string `json:"overview"`
		PosterPath string `json:"poster_path"`
		Episodes   []struct {
			Number    int    `json:"episode_number"`
			Name      string `json:"name"`
			Overview  string `json:"overview"`
			StillPath string `json:"still_path"`
		} `json:"episodes"`
	}
	if err := c.get(ctx, "/tv/"+seriesID+"/season/"+strconv.Itoa(number), url.Values{"language": {c.o.Language}}, &r); err != nil {
		return metadata.SeasonDetails{}, err
	}
	s := metadata.SeasonDetails{Number: number, Title: r.Name, Overview: r.Overview}
	if r.PosterPath != "" {
		s.Poster = &metadata.Image{Kind: "poster", Path: r.PosterPath}
	}
	for _, e := range r.Episodes {
		ep := metadata.Episode{Number: e.Number, Title: e.Name, Overview: e.Overview}
		if e.StillPath != "" {
			ep.Still = &metadata.Image{Kind: "still", Path: e.StillPath}
		}
		s.Episodes = append(s.Episodes, ep)
	}
	return s, nil
}

// FindByExternal resolves an IMDb or TVDB id.
func (c *Client) FindByExternal(ctx context.Context, kind metadata.Kind, provider, id string) (string, error) {
	source := map[string]string{"imdb": "imdb_id", "tvdb": "tvdb_id"}[provider]
	if source == "" || strings.ContainsAny(id, "/?#") {
		return "", nil
	}
	var r struct {
		Movies []struct {
			ID int64 `json:"id"`
		} `json:"movie_results"`
		TV []struct {
			ID int64 `json:"id"`
		} `json:"tv_results"`
	}
	if err := c.get(ctx, "/find/"+url.PathEscape(id), url.Values{"external_source": {source}}, &r); err != nil {
		return "", err
	}
	if kind == metadata.Series && len(r.TV) > 0 {
		return strconv.FormatInt(r.TV[0].ID, 10), nil
	}
	if kind == metadata.Movie && len(r.Movies) > 0 {
		return strconv.FormatInt(r.Movies[0].ID, 10), nil
	}
	return "", nil
}

// SVG is refused: served from our origin, it could carry script.
var imagePath = regexp.MustCompile(`^/[A-Za-z0-9_\-]+\.(jpg|png|webp)$`)
var imageSize = regexp.MustCompile(`^(w\d{2,4}|h\d{2,4}|original)$`)

// Image fetches an image; size is a TMDB size (w780, w1280, original).
func (c *Client) Image(ctx context.Context, path, size string) ([]byte, string, error) {
	if !imagePath.MatchString(path) || !imageSize.MatchString(size) {
		return nil, "", metadata.ErrNotFound
	}
	resp, err := c.http.Get(ctx, c.o.ImageBase+"/"+size+path, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", metadata.ErrUnavailable, err)
	}
	if resp.Status == http.StatusNotFound {
		return nil, "", metadata.ErrNotFound
	}
	if resp.Status != http.StatusOK {
		return nil, "", fmt.Errorf("%w: image answered %d", metadata.ErrUnavailable, resp.Status)
	}
	ct := resp.Header.Get("Content-Type")
	if ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		return nil, "", fmt.Errorf("%w: not an image (%s)", metadata.ErrUnavailable, ct)
	}
	return resp.Body, ct, nil
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

var _ metadata.PersonSource = (*Client)(nil)
var _ metadata.SagaSource = (*Client)(nil)

// Person reads what TMDB says of a person. A biography missing in the
// language is taken in English.
func (c *Client) Person(ctx context.Context, id string) (metadata.PersonDetails, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return metadata.PersonDetails{}, metadata.ErrNotFound
	}
	type person struct {
		Biography    string  `json:"biography"`
		Birthday     *string `json:"birthday"`
		Deathday     *string `json:"deathday"`
		PlaceOfBirth *string `json:"place_of_birth"`
	}
	var r person
	if err := c.get(ctx, "/person/"+id, url.Values{"language": {c.o.Language}}, &r); err != nil {
		return metadata.PersonDetails{}, err
	}
	if strings.TrimSpace(r.Biography) == "" && !strings.HasPrefix(c.o.Language, "en") {
		var en person
		if err := c.get(ctx, "/person/"+id, url.Values{"language": {"en-US"}}, &en); err == nil {
			r.Biography = en.Biography
		}
	}
	return metadata.PersonDetails{Biography: strings.TrimSpace(r.Biography), Birthday: isoDate(r.Birthday),
		Deathday: isoDate(r.Deathday), Birthplace: strings.TrimSpace(deref(r.PlaceOfBirth))}, nil
}

// Saga lists the films of a TMDB collection, by release date; those without
// one last.
func (c *Client) Saga(ctx context.Context, id string) ([]metadata.SagaPart, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, metadata.ErrNotFound
	}
	var r struct {
		Parts []struct {
			ID          int64  `json:"id"`
			Title       string `json:"title"`
			ReleaseDate string `json:"release_date"`
			PosterPath  string `json:"poster_path"`
		} `json:"parts"`
	}
	if err := c.get(ctx, "/collection/"+id, url.Values{"language": {c.o.Language}}, &r); err != nil {
		return nil, err
	}
	type dated struct {
		part metadata.SagaPart
		date string
	}
	var list []dated
	for _, p := range r.Parts {
		if p.ID <= 0 || strings.TrimSpace(p.Title) == "" {
			continue
		}
		list = append(list, dated{metadata.SagaPart{ID: strconv.FormatInt(p.ID, 10), Title: strings.TrimSpace(p.Title),
			Year: year(p.ReleaseDate), PosterPath: validImage(p.PosterPath)}, p.ReleaseDate})
	}
	slices.SortStableFunc(list, func(a, b dated) int {
		switch {
		case a.date == b.date:
			return 0
		case a.date == "":
			return 1
		case b.date == "":
			return -1
		}
		return strings.Compare(a.date, b.date)
	})
	out := make([]metadata.SagaPart, len(list))
	for i, d := range list {
		out[i] = d.part
	}
	return out, nil
}

var isoDay = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func isoDate(s *string) string {
	if s == nil || !isoDay.MatchString(*s) {
		return ""
	}
	return *s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
