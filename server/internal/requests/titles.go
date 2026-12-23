package requests

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// Titles looked for at the source (TMDB).

const (
	searchesPerMinute = 30
	// lookupsPerMinute bounds the details asked to the source for one account.
	lookupsPerMinute = 90
	// checkedForAge: a limited account is shown at most this many titles, each one's age read at the source.
	checkedForAge = 10
	searchShown   = 24
	searchKept    = 10 * time.Minute
	titleKept     = 24 * time.Hour
	cacheMax      = 2000
)

// TitleID is a work's public name here: "movie-603", "series-1399".
func TitleID(ref catalog.WorkRef) string { return string(ref.Kind) + "-" + ref.TMDB }

var titleID = regexp.MustCompile(`^(movie|series)-([1-9][0-9]{0,11})$`)

func parseTitleID(s string) (catalog.WorkRef, bool) {
	m := titleID.FindStringSubmatch(s)
	if m == nil {
		return catalog.WorkRef{}, false
	}
	return catalog.WorkRef{Kind: catalog.Kind(m[1]), TMDB: m[2], Season: catalog.WholeWork}, true
}

func posterURL(ref catalog.WorkRef, path string) *string {
	if path == "" {
		return nil
	}
	u := "/api/v1/me/requests/titles/" + url.PathEscape(TitleID(ref)) + "/poster"
	return &u
}

// title is a work at the source.
type title struct {
	Ref        catalog.WorkRef
	Title      string
	Year       int
	Overview   string
	PosterPath string
	// full: its details were read, so AgeMin and Seasons are what the source knows.
	full    bool
	AgeMin  *int
	Seasons []metadata.SeasonRef
}

func (t title) hasSeason(n int) bool {
	if t.Ref.Kind != catalog.Series || n < 0 || n > 1000 {
		return false
	}
	// A source that lists none (a module's): the number is taken as given.
	return len(t.Seasons) == 0 || slices.ContainsFunc(t.Seasons, func(s metadata.SeasonRef) bool { return s.Number == n })
}

// titleCache keeps what the source said, in memory only.
type titleCache struct {
	mu       sync.Mutex
	titles   map[catalog.WorkRef]kept[title]
	searches map[string]kept[[]catalog.WorkRef]
}

type kept[T any] struct {
	v  T
	at time.Time
}

func (c *titleCache) get(ref catalog.WorkRef, now time.Time) (title, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k, ok := c.titles[ref]
	return k.v, ok && now.Sub(k.at) < titleKept
}

func (c *titleCache) put(t title, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.titles) >= cacheMax || c.titles == nil {
		c.titles = map[catalog.WorkRef]kept[title]{}
	}
	// What a search gives never replaces the details.
	if old, ok := c.titles[t.Ref]; ok && old.v.full && !t.full && now.Sub(old.at) < titleKept {
		return
	}
	c.titles[t.Ref] = kept[title]{t, now}
}

func (c *titleCache) search(q string, now time.Time) ([]title, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k, ok := c.searches[q]
	if !ok || now.Sub(k.at) >= searchKept {
		return nil, false
	}
	var out []title
	for _, ref := range k.v {
		t, ok := c.titles[ref]
		if !ok {
			return nil, false
		}
		out = append(out, t.v)
	}
	return out, true
}

func (c *titleCache) keepSearch(q string, list []title, now time.Time) {
	refs := make([]catalog.WorkRef, len(list))
	for i, t := range list {
		refs[i] = t.Ref
		c.put(t, now)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.searches) >= cacheMax || c.searches == nil {
		c.searches = map[string]kept[[]catalog.WorkRef]{}
	}
	c.searches[q] = kept[[]catalog.WorkRef]{refs, now}
}

func (c *titleCache) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.titles, c.searches = nil, nil
}

// rates counts what each account asks of the source, by minute.
type rates struct {
	mu     sync.Mutex
	minute int64
	n      map[string]int
}

func (r *rates) allow(what string, account id.ID, limit int, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := now.Unix() / 60; m != r.minute || r.n == nil {
		r.minute, r.n = m, map[string]int{}
	}
	k := what + string(account.Bytes())
	r.n[k]++
	return r.n[k] <= limit
}

func (s *Service) source(o Options) (metadata.Provider, error) {
	if o.Source != nil {
		if p := o.Source(); p != nil {
			return p, nil
		}
	}
	return nil, ErrNoSource
}

// sourceError hides what the source said, which may hold a key.
func sourceError(err error) error {
	switch {
	case errors.Is(err, metadata.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	return ErrSourceFails
}

// details reads a work at the source, or what was read of it a day ago at most.
func (s *Service) details(ctx context.Context, o Options, p identity.Principal, ref catalog.WorkRef) (title, error) {
	now := o.Now()
	if t, ok := s.titles.get(ref, now); ok && t.full {
		return t, nil
	}
	prov, err := s.source(o)
	if err != nil {
		return title{}, err
	}
	if !s.rates.allow("details", p.AccountID, lookupsPerMinute, now) {
		return title{}, ErrTooFast
	}
	d, err := prov.Details(ctx, metadata.Kind(ref.Kind), ref.TMDB)
	if err != nil {
		return title{}, sourceError(err)
	}
	t := title{Ref: ref, Title: bounded(d.Title, 300), Year: d.Year, Overview: d.Overview, full: true, AgeMin: d.AgeMin, Seasons: d.Seasons}
	if t.Title == "" {
		return title{}, ErrNotFound
	}
	for _, im := range d.Images {
		if im.Kind == "poster" {
			t.PosterPath = im.Path
			break
		}
	}
	s.titles.put(t, now)
	return t, nil
}

// title gives a work p may hear of, by its public name.
func (s *Service) title(ctx context.Context, o Options, p identity.Principal, tid string) (title, error) {
	ref, ok := parseTitleID(tid)
	if !ok {
		return title{}, ErrNotFound
	}
	t, err := s.details(ctx, o, p, ref)
	if err != nil {
		return title{}, err
	}
	if !allowed(p, t.AgeMin) {
		return title{}, ErrNotFound
	}
	return t, nil
}

// AskRef is what p already asks of a title.
type AskRef struct {
	ID     string `json:"id"`
	Season *int   `json:"season"`
	State  State  `json:"state"`
}

// TitleView is a work found (RequestTitle in the contract).
type TitleView struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	Title     string  `json:"title"`
	Year      *int    `json:"year"`
	Overview  string  `json:"overview"`
	PosterURL *string `json:"poster_url"`
	// ItemID: here already, and p can open it.
	ItemID *string  `json:"item_id"`
	Asked  []AskRef `json:"asked"`
}

// SeasonView is a season of a series found.
type SeasonView struct {
	Number   int    `json:"number"`
	Title    string `json:"title"`
	Year     *int   `json:"year"`
	Episodes int    `json:"episodes"`
	// Here: p can open episodes of it.
	Here bool `json:"here"`
}

// TitleDetail is a work with its seasons (RequestTitleDetail in the contract).
type TitleDetail struct {
	TitleView
	Seasons []SeasonView `json:"seasons"`
}

// asks gives what p asks for, by work.
func (s *Service) asks(ctx context.Context, o Options, p identity.Principal) (map[catalog.WorkRef][]AskRef, error) {
	list, err := o.Store.Of(ctx, p.AccountID, ListMax)
	if err != nil {
		return nil, err
	}
	out := map[catalog.WorkRef][]AskRef{}
	for _, m := range list {
		v := s.view(p, m, nil)
		if v.State == Arrived {
			continue
		}
		whole := m.Ref
		whole.Season = catalog.WholeWork
		out[whole] = append(out[whole], AskRef{ID: v.ID, Season: v.Season, State: v.State})
	}
	return out, nil
}

func (t title) view(held map[catalog.WorkRef]id.ID, asks map[catalog.WorkRef][]AskRef) TitleView {
	v := TitleView{ID: TitleID(t.Ref), Kind: string(t.Ref.Kind), Title: t.Title, Year: ptrIf(t.Year), Overview: t.Overview, PosterURL: posterURL(t.Ref, t.PosterPath), Asked: asks[t.Ref]}
	if v.Asked == nil {
		v.Asked = []AskRef{}
	}
	if item, ok := held[t.Ref]; ok {
		i := id.Encode(id.Item, item)
		v.ItemID = &i
	}
	return v
}

// Search looks for films and series by name, a year after it if any.
func (s *Service) Search(ctx context.Context, p identity.Principal, q string) ([]TitleView, error) {
	o, err := s.check(p)
	if err != nil {
		return nil, err
	}
	q = strings.Join(strings.Fields(q), " ")
	if n := utf8.RuneCountInString(q); n < 1 || n > 200 {
		return nil, ErrQuery
	}
	now := o.Now()
	if !s.rates.allow("search", p.AccountID, searchesPerMinute, now) {
		return nil, ErrTooFast
	}
	key := strings.ToLower(q)
	found, ok := s.titles.search(key, now)
	if !ok {
		if found, err = s.find(ctx, o, q, now); err != nil {
			return nil, err
		}
		s.titles.keepSearch(key, found, now)
	}
	if catalog.AgeLimitValue(string(p.Policy.AgeLimit)) < 99 {
		if found, err = s.underAge(ctx, o, p, found); err != nil {
			return nil, err
		}
	}
	refs := make([]catalog.WorkRef, len(found))
	for i, t := range found {
		refs[i] = t.Ref
	}
	held, err := o.Titles.Held(ctx, p, refs)
	if err != nil {
		return nil, err
	}
	asks, err := s.asks(ctx, o, p)
	if err != nil {
		return nil, err
	}
	out := make([]TitleView, len(found))
	for i, t := range found {
		out[i] = t.view(held, asks)
	}
	return out, nil
}

// underAge keeps, of the first titles, those the source gives an age p's limit lets through.
func (s *Service) underAge(ctx context.Context, o Options, p identity.Principal, found []title) ([]title, error) {
	var out []title
	for _, t := range found[:min(len(found), checkedForAge)] {
		full, err := s.details(ctx, o, p, t.Ref)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if allowed(p, full.AgeMin) {
			out = append(out, full)
		}
	}
	return out, nil
}

var trailingYear = regexp.MustCompile(`^(.+?) \(?((?:18|19|20)[0-9]{2})\)?$`)

// find asks the source. "Dune 2021" is Dune, of 2021; when that finds nothing the year was in the name ("Blade Runner 2049").
func (s *Service) find(ctx context.Context, o Options, q string, now time.Time) ([]title, error) {
	prov, err := s.source(o)
	if err != nil {
		return nil, err
	}
	if m := trailingYear.FindStringSubmatch(q); m != nil {
		if y, _ := strconv.Atoi(m[2]); y >= 1880 && y <= now.Year()+3 {
			list, err := s.both(ctx, prov, m[1], y)
			if err != nil || len(list) > 0 {
				return list, err
			}
		}
	}
	return s.both(ctx, prov, q, 0)
}

// both looks among films and series, the closest name first.
func (s *Service) both(ctx context.Context, prov metadata.Provider, name string, year int) ([]title, error) {
	type scored struct {
		title
		score, popularity float64
	}
	var all []scored
	for _, kind := range []catalog.Kind{catalog.Movie, catalog.Series} {
		cands, err := prov.Search(ctx, metadata.Kind(kind), name, year)
		if err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return nil, sourceError(err)
		}
		ranked, scores := catalog.Rank(name, year, cands)
		for i, c := range ranked {
			ref, ok := parseTitleID(string(kind) + "-" + c.ID)
			if !ok || c.Title == "" {
				continue
			}
			all = append(all, scored{title{Ref: ref, Title: bounded(c.Title, 300), Year: c.Year, Overview: c.Overview, PosterPath: c.PosterPath}, scores[i], c.Popularity})
		}
	}
	slices.SortStableFunc(all, func(a, b scored) int {
		switch {
		case a.score != b.score:
			return compare(b.score, a.score)
		default:
			return compare(b.popularity, a.popularity)
		}
	})
	out := make([]title, 0, min(len(all), searchShown))
	for _, t := range all[:min(len(all), searchShown)] {
		out = append(out, t.title)
	}
	return out, nil
}

func compare(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Title gives a work and its seasons, to choose what to ask for.
func (s *Service) Title(ctx context.Context, p identity.Principal, tid string) (TitleDetail, error) {
	o, err := s.check(p)
	if err != nil {
		return TitleDetail{}, err
	}
	t, err := s.title(ctx, o, p, tid)
	if err != nil {
		return TitleDetail{}, err
	}
	refs := []catalog.WorkRef{t.Ref}
	for _, se := range t.Seasons {
		refs = append(refs, catalog.WorkRef{Kind: t.Ref.Kind, TMDB: t.Ref.TMDB, Season: se.Number})
	}
	held, err := o.Titles.Held(ctx, p, refs)
	if err != nil {
		return TitleDetail{}, err
	}
	asks, err := s.asks(ctx, o, p)
	if err != nil {
		return TitleDetail{}, err
	}
	out := TitleDetail{TitleView: t.view(held, asks), Seasons: []SeasonView{}}
	for i, se := range t.Seasons {
		_, here := held[refs[i+1]]
		out.Seasons = append(out.Seasons, SeasonView{Number: se.Number, Title: se.Title, Year: ptrIf(se.Year), Episodes: se.Episodes, Here: here})
	}
	return out, nil
}

// Poster gives the source's path of a work's poster, for one p may hear of.
func (s *Service) Poster(ctx context.Context, p identity.Principal, tid string) (string, error) {
	o, err := s.check(p)
	if err != nil {
		return "", err
	}
	ref, ok := parseTitleID(tid)
	if !ok {
		return "", ErrNotFound
	}
	path := ""
	if catalog.AgeLimitValue(string(p.Policy.AgeLimit)) >= 99 {
		// Nothing to check: what a search or a request kept is enough, without asking the source again.
		if t, ok := s.titles.get(ref, o.Now()); ok {
			path = t.PosterPath
		} else if path, err = o.Store.Poster(ctx, ref); err != nil {
			return "", err
		}
	}
	if path == "" {
		t, err := s.title(ctx, o, p, tid)
		if err != nil {
			return "", err
		}
		path = t.PosterPath
	}
	if path == "" {
		return "", ErrNotFound
	}
	return path, nil
}

func bounded(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
