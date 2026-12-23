package catalog

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// MatchItem is a top-level item to match at a provider.
type MatchItem struct {
	ID    id.ID
	Kind  Kind
	Title string
	Year  int
	IDs   map[string]string
}

// Artwork is an image reference to store.
type Artwork struct {
	Kind, Path, Language string
	Width, Height        int
}

// ChildRef is a season or an episode of a matched series.
type ChildRef struct {
	ID    id.ID
	Index int
}

// MatchUpdate is what a provider gave for one item.
type MatchUpdate struct {
	ItemID  id.ID
	Source  string // provider:tmdb
	Values  []Value
	IDs     map[string]string // replaces the provider's ids
	Artwork []Artwork
	// Credits and Collection replace those of the item when Replace is set.
	Credits    []metadata.Credit
	Collection *metadata.CollectionRef
	Replace    bool
	State      MatchState // auto, pending_review, unmatched (child updates: "")
	Candidates []metadata.Candidate
	Scores     []float64
	// Unfinished: seasons and episodes are still to come. Until MatchFinished,
	// the series is asked again later, whatever stopped it.
	Unfinished bool
	Now        time.Time
}

// MatchStore persists matching.
type MatchStore interface {
	ToMatch(ctx context.Context, libraryID id.ID, now, retryBefore time.Time, limit int) ([]MatchItem, error)
	// ApplyMatch replaces the provider's values, ids, artwork and
	// candidates of an item, sets its match state and checked time, and
	// recomputes what is shown, in one transaction.
	ApplyMatch(ctx context.Context, u MatchUpdate) error
	// Reunite puts a film or a series into the one of its library that already has this
	// provider id, if any, and returns the one to go on with.
	Reunite(ctx context.Context, itemID id.ID, provider, externalID string, now time.Time) (id.ID, error)
	// MatchFinished records that the seasons and episodes of a series came too.
	MatchFinished(ctx context.Context, itemID id.ID) error
	Children(ctx context.Context, parentID id.ID) ([]Item, error)
	// PurgeUnusedCredits forgets people and sagas no work refers to any more,
	// and what the provider said of the others before the given time.
	PurgeUnusedCredits(ctx context.Context, before time.Time) error
}

// PurgeUnused forgets people and sagas no work refers to any more, and what
// was said of the others too long ago: their page asks for it again.
func (m *Matcher) PurgeUnused(ctx context.Context) error {
	return m.store.PurgeUnusedCredits(ctx, m.now().UTC().Add(-KeptAtMost))
}

// Matcher completes items with a metadata provider.
type Matcher struct {
	store MatchStore
	log   *slog.Logger
	now   func() time.Time
}

// NewMatcher returns a matcher.
func NewMatcher(store MatchStore, log *slog.Logger) *Matcher {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Matcher{store: store, log: log, now: time.Now}
}

// MatchCounters of one run.
type MatchCounters struct {
	Matched   int `json:"matched"`
	Ambiguous int `json:"ambiguous"`
	NotFound  int `json:"not_found"`
}

// retryAfter: unmatched and ambiguous items are asked again after this.
const retryAfter = 30 * 24 * time.Hour

// TMDB's terms allow keeping what it says for six months at most: a matched
// work and its images are asked again a month earlier, which leaves time for a
// server or a provider that is away.
const (
	RefreshAfter = 150 * 24 * time.Hour
	KeptAtMost   = 180 * 24 * time.Hour
)

// MatchLibrary matches the pending items of a library. Errors of the
// provider itself (refused key, service down) stop the run; an item the
// provider does not know is recorded as checked.
func (m *Matcher) MatchLibrary(ctx context.Context, p metadata.Provider, libraryID id.ID, progress func(done int)) (MatchCounters, error) {
	var c MatchCounters
	done := 0
	for {
		now := m.now().UTC()
		items, err := m.store.ToMatch(ctx, libraryID, now, now.Add(-retryAfter), 50)
		if err != nil || len(items) == 0 {
			return c, err
		}
		for _, it := range items {
			if err := ctx.Err(); err != nil {
				return c, err
			}
			state, err := m.matchOne(ctx, p, it)
			if err != nil {
				return c, err
			}
			switch state {
			case Auto:
				c.Matched++
			case PendingReview:
				c.Ambiguous++
			default:
				c.NotFound++
			}
			done++
			if progress != nil {
				progress(done)
			}
		}
	}
}

// confident says the best candidate needs no one to choose it: far ahead, the only
// one of exactly this name, or by far the better known of those with it. A file
// named "Dark" means the series everyone knows, not a recent homonym nobody does.
// Two close ones with the same name still wait for an administrator.
func confident(title string, cands []metadata.Candidate, scores []float64) bool {
	if scores[0] < 0.85 {
		return false
	}
	if len(scores) == 1 || scores[0]-scores[1] >= 0.15 {
		return true
	}
	if !sameName(title, cands[0]) {
		return false
	}
	if !sameName(title, cands[1]) {
		return true
	}
	return scores[0] > scores[1] || (cands[0].Popularity > 0 && cands[0].Popularity >= popularityLead*cands[1].Popularity)
}

// Best is the candidate the catalogue would take without asking, if any: the
// ranking of Rank, and the same certainty as matching (a download's name is
// recognised as a file's would be).
func Best(title string, year int, cands []metadata.Candidate) (metadata.Candidate, bool) {
	cands, scores := Rank(title, year, cands)
	if len(cands) == 0 || !confident(title, cands, scores) {
		return metadata.Candidate{}, false
	}
	return cands[0], true
}

// popularityLead: how much better known a homonym must be to go without asking.
const popularityLead = 2

func sameName(title string, c metadata.Candidate) bool {
	return max(similarity(title, c.Title), similarity(title, c.OriginalTitle), similarity(title, c.EnglishTitle)) == 1
}

func fatal(err error) bool {
	return errors.Is(err, metadata.ErrUnauthorized) || errors.Is(err, metadata.ErrUnavailable) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func mkind(k Kind) metadata.Kind {
	if k == Series {
		return metadata.Series
	}
	return metadata.Movie
}

// matchOne finds the provider id of an item (known id, other provider's
// id, else search and score), then applies the details.
func (m *Matcher) matchOne(ctx context.Context, p metadata.Provider, it MatchItem) (MatchState, error) {
	src := "provider:" + p.Name()
	now := m.now().UTC().Truncate(time.Millisecond)
	kind := mkind(it.Kind)
	extID := it.IDs[p.Name()]
	for _, other := range []string{"imdb", "tvdb"} {
		if extID != "" || it.IDs[other] == "" {
			continue
		}
		found, err := p.FindByExternal(ctx, kind, other, it.IDs[other])
		if err != nil && fatal(err) {
			return "", err
		}
		extID = found
	}
	var cands []metadata.Candidate
	var scores []float64
	if extID == "" {
		var err error
		cands, err = p.Search(ctx, kind, countrySuffix.ReplaceAllString(it.Title, ""), it.Year)
		if err == nil && len(cands) == 0 && it.Year > 0 {
			cands, err = p.Search(ctx, kind, it.Title, 0)
		}
		if bare := withoutBrand(it.Title); err == nil && len(cands) == 0 && bare != it.Title {
			cands, err = p.Search(ctx, kind, bare, it.Year)
		}
		if err == nil && len(cands) == 0 {
			cands, err = searchWithoutAWord(ctx, p, kind, it.Title)
		}
		if err != nil {
			if fatal(err) {
				return "", err
			}
			cands = nil
		}
		cands, scores = Rank(it.Title, it.Year, cands)
		if len(cands) > 0 && !confident(it.Title, cands, scores) {
			if cands, scores, err = withAltTitles(ctx, p, kind, it, cands); err != nil {
				return "", err
			}
		}
		switch {
		case len(cands) == 0 || scores[0] < 0.5:
			return Unmatched, m.store.ApplyMatch(ctx, MatchUpdate{ItemID: it.ID, Source: src, State: Unmatched, Now: now})
		case confident(it.Title, cands, scores):
			extID = cands[0].ID
		default:
			n := min(len(cands), 5)
			return PendingReview, m.store.ApplyMatch(ctx, MatchUpdate{ItemID: it.ID, Source: src, State: PendingReview,
				Candidates: cands[:n], Scores: scores[:n], Now: now})
		}
	}
	_, err := m.Apply(ctx, p, it.ID, it.Kind, extID)
	return Auto, err
}

// searchWithoutAWord searches again for a title that found nothing, leaving
// out each of its words in turn: a misspelt one ("Avengers Engdame Encore")
// makes the provider find nothing at all. The first that finds something.
func searchWithoutAWord(ctx context.Context, p metadata.Provider, kind metadata.Kind, title string) ([]metadata.Candidate, error) {
	words := strings.Fields(title)
	if len(words) < 2 || len(words) > 6 {
		return nil, nil
	}
	for i := range words {
		rest := strings.Join(slices.Concat(words[:i], words[i+1:]), " ")
		if len([]rune(strings.ReplaceAll(rest, " ", ""))) < 4 {
			continue
		}
		cands, err := p.Search(ctx, kind, rest, 0)
		if err != nil || len(cands) > 0 {
			return cands, err
		}
	}
	return nil, nil
}

// altTitlesOf: how many of the best candidates have their other names read
// when none is sure.
const altTitlesOf = 3

// withAltTitles reads the other names of the best candidates, when the
// provider knows them, and ranks again: a file may carry the name of a
// country's release or of a re-release ("Avengers Endgame: Encore").
func withAltTitles(ctx context.Context, p metadata.Provider, kind metadata.Kind, it MatchItem, cands []metadata.Candidate) ([]metadata.Candidate, []float64, error) {
	if at, ok := p.(metadata.AltTitler); ok {
		for i := range min(len(cands), altTitlesOf) {
			alts, err := at.AlternativeTitles(ctx, kind, cands[i].ID)
			if err != nil && fatal(err) {
				return nil, nil, err
			}
			cands[i].AltTitles = alts
		}
	}
	cands, scores := Rank(it.Title, it.Year, cands)
	return cands, scores, nil
}

// Apply fetches the details of a provider id and stores them on the item
// (and on the seasons and episodes of a series). Used by matching and by
// an administrator choosing a candidate. It returns the item that has them:
// another one if the library already had this work under another name.
func (m *Matcher) Apply(ctx context.Context, p metadata.Provider, itemID id.ID, kind Kind, extID string) (id.ID, error) {
	src := "provider:" + p.Name()
	now := m.now().UTC().Truncate(time.Millisecond)
	d, err := p.Details(ctx, mkind(kind), extID)
	if errors.Is(err, metadata.ErrNotFound) {
		return itemID, m.store.ApplyMatch(ctx, MatchUpdate{ItemID: itemID, Source: src, State: Unmatched, Now: now})
	}
	if err != nil {
		return itemID, err
	}
	kept, err := m.store.Reunite(ctx, itemID, p.Name(), d.ID, now)
	if err != nil {
		return itemID, err
	}
	if kept != itemID {
		m.log.InfoContext(ctx, "catalog: work reunited with the one already there", slog.String("title", d.Title))
		itemID = kept
	}
	ids := map[string]string{p.Name(): d.ID}
	for k, v := range d.IDs {
		ids[k] = v
	}
	u := MatchUpdate{ItemID: itemID, Source: src, State: Auto, IDs: ids, Now: now, Credits: d.Credits, Collection: d.Collection, Replace: true,
		Unfinished: kind == Series,
		Values: compact(V(FieldTitle, src, d.Title), V(FieldOriginalTitle, src, d.OriginalTitle), V(FieldYear, src, d.Year),
			V(FieldSynopsis, src, d.Overview), V(FieldAgeMin, src, d.AgeMin), V(FieldGenres, src, d.Genres))}
	for _, im := range d.Images {
		u.Artwork = append(u.Artwork, Artwork{Kind: im.Kind, Path: im.Path, Language: im.Language, Width: im.Width, Height: im.Height})
	}
	if err := m.store.ApplyMatch(ctx, u); err != nil {
		return itemID, err
	}
	if kind != Series {
		return itemID, nil
	}
	seasons, err := m.store.Children(ctx, itemID)
	if err != nil {
		return itemID, err
	}
	for _, s := range seasons {
		if s.Index == nil {
			continue
		}
		sd, err := p.Season(ctx, d.ID, *s.Index)
		if errors.Is(err, metadata.ErrNotFound) {
			continue
		}
		if err != nil {
			return itemID, err
		}
		su := MatchUpdate{ItemID: s.ID, Source: src, Now: now,
			Values: compact(V(FieldTitle, src, sd.Title), V(FieldSynopsis, src, sd.Overview))}
		if sd.Poster != nil {
			su.Artwork = []Artwork{{Kind: "poster", Path: sd.Poster.Path}}
		}
		if err := m.store.ApplyMatch(ctx, su); err != nil {
			return itemID, err
		}
		eps, err := m.store.Children(ctx, s.ID)
		if err != nil {
			return itemID, err
		}
		for _, e := range eps {
			i := slices.IndexFunc(sd.Episodes, func(x metadata.Episode) bool { return e.Index != nil && x.Number == *e.Index })
			if i < 0 {
				continue
			}
			x := sd.Episodes[i]
			eu := MatchUpdate{ItemID: e.ID, Source: src, Now: now,
				Values: compact(V(FieldTitle, src, x.Title), V(FieldSynopsis, src, x.Overview))}
			if x.Still != nil {
				eu.Artwork = []Artwork{{Kind: "still", Path: x.Still.Path}}
			}
			if err := m.store.ApplyMatch(ctx, eu); err != nil {
				return itemID, err
			}
		}
	}
	return itemID, m.store.MatchFinished(ctx, itemID)
}

func compact(vs ...*Value) []Value {
	var out []Value
	for _, v := range vs {
		if v != nil {
			out = append(out, *v)
		}
	}
	return out
}

// Rank scores candidates against a title and year, best first. A score
// combines title similarity (70 %) and year agreement (30 %); popularity
// only breaks ties.
func Rank(title string, year int, cands []metadata.Candidate) ([]metadata.Candidate, []float64) {
	type scored struct {
		c metadata.Candidate
		s float64
	}
	list := make([]scored, 0, len(cands))
	for _, c := range cands {
		t := max(similarity(title, c.Title), similarity(title, c.OriginalTitle), similarity(title, c.EnglishTitle))
		// Another name may say it better: a re-release's carries its own
		// year, so the file's is not held against the work's.
		reRelease := false
		for _, a := range c.AltTitles {
			if at := similarity(title, a.Title); at > t || (at == t && a.ReRelease && !reRelease) {
				t, reRelease = at, a.ReRelease
			}
		}
		y := 0.5 // unknown year on either side
		switch {
		case year == 0 || c.Year == 0 || reRelease:
		case c.Year == year:
			y = 1
		case c.Year == year-1 || c.Year == year+1:
			y = 0.7
		default:
			y = 0
		}
		list = append(list, scored{c, 0.7*t + 0.3*y})
	}
	slices.SortStableFunc(list, func(a, b scored) int {
		switch {
		case a.s > b.s:
			return -1
		case a.s < b.s:
			return 1
		case a.c.Popularity > b.c.Popularity:
			return -1
		case a.c.Popularity < b.c.Popularity:
			return 1
		}
		return 0
	})
	out, scores := make([]metadata.Candidate, len(list)), make([]float64, len(list))
	for i, x := range list {
		out[i], scores[i] = x.c, x.s
	}
	return out, scores
}

// sameWord: the same word, or typed with two neighbouring letters swapped
// ("Engdame" for "Endgame"), in a word long enough not to make another one.
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) != len(rb) || len(ra) < 5 {
		return false
	}
	i := 0
	for i < len(ra) && ra[i] == rb[i] {
		i++
	}
	return i+1 < len(ra) && ra[i] == rb[i+1] && ra[i+1] == rb[i] && string(ra[i+2:]) == string(rb[i+2:])
}

var (
	brandPrefix = regexp.MustCompile(`(?i)^(?:marvel studios'?|marvel'?s|marvel\s*:|dc'?s|tom clancy'?s|disney'?s|pixar'?s)\s+`)
	// "The Office (US)": which one, not a part of its name.
	countrySuffix = regexp.MustCompile(`(?i)\s*\((?:us|uk|fr|au|ca|nz)\)$`)
	// "La Quatrième Dimension, le film": what tells it from the series, left out of file names.
	filmSuffix = regexp.MustCompile(`(?i)[\s:,(–—-]+(?:le film|the movie|the film)\)?$`)
)

// filmAside: the same name but for « le film ». Just under 1, so that a work of
// exactly this name still comes first.
const filmAside = 0.97

func withoutFilm(title string) string { return filmSuffix.ReplaceAllString(title, "") }

// withoutBrand removes a brand name in front of a title, present on a file and not
// at the provider, or the other way round: "Marvel's The Punisher".
func withoutBrand(title string) string {
	return countrySuffix.ReplaceAllString(brandPrefix.ReplaceAllString(strings.TrimSpace(title), ""), "")
}

// similarity of two titles: 1 when equal once normalised (case, accents,
// punctuation, leading article), else the share of common words.
func similarity(a, b string) float64 {
	a, b = withoutBrand(a), withoutBrand(b)
	ka, kb := SortKey(a), SortKey(b)
	if ka == "" || kb == "" {
		return 0
	}
	// Spaces do not count: a file name cannot hold the apostrophe of
	// "d'Amélie" and reads "d Amelie".
	if ka == kb || naming.Key(a) == naming.Key(b) || strings.ReplaceAll(naming.Key(a), " ", "") == strings.ReplaceAll(naming.Key(b), " ", "") {
		return 1
	}
	if fa, fb := withoutFilm(a), withoutFilm(b); (fa != a || fb != b) && naming.Key(fa) == naming.Key(fb) {
		return filmAside
	}
	wa, wb := strings.Fields(ka), strings.Fields(kb)
	common := 0
	for _, w := range wa {
		if slices.ContainsFunc(wb, func(x string) bool { return sameWord(w, x) }) {
			common++
		}
	}
	union := len(wa) + len(wb) - common
	if union == 0 {
		return 0
	}
	return float64(common) / float64(union)
}
