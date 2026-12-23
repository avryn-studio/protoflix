package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// Item is a catalogue entry as stored.
type Item struct {
	ID, LibraryID, RootID          id.ID
	Kind                           Kind
	ParentID                       *id.ID
	Index                          *int
	Title, OriginalTitle, Synopsis string
	Year, AgeMin                   *int
	Genres                         []string
	MatchState                     MatchState
	AddedAt                        time.Time
}

// Sort orders of the browsing list.
const (
	SortAdded = "added_desc"
	SortTitle = "title_asc"
	SortYear  = "year_desc"
)

// Query filters the browsing list. Libraries and AgeLimit are set by the
// service from the caller's rights, never by the client.
type Query struct {
	Libraries []id.ID
	Kind      Kind
	Genre     string
	YearMin   int    // 0: none
	YearMax   int    // 0: none
	Quality   string // Quality2160p, QualityHDR, "": any
	Person    *id.ID // credited on the work
	Saga      *id.ID // the work belongs to it
	// Text: words of the title, original title, genres or credits, the
	// last one as a prefix, or a fragment of a title (as GET /search).
	Text string
	// Origin: "" any; OriginMine, OriginShared, or a link's public id (ADR 0050).
	Origin string
	// Hidden: works left out, held twice (twins.go).
	Hidden   []id.ID
	AgeLimit int64 // 99: none
	Sort     string
	Cursor   string
	Limit    int
}

// FileInfo is a live file under an item, with what views need.
type FileInfo struct {
	RootID, ItemID, EditionID, VersionID, FileID id.ID
	EditionLabel                                 string
	Presence                                     string
	// Arriving: still downloading, watched as it comes (ADR 0048).
	Arriving     bool
	Size         int64
	SourceOnline bool
	Analysed     bool // ffprobe read it (status ok)
	Container    string
	// Where the file lives: internal only, never in a view.
	SourceID   id.ID
	SourceRoot string
	RelPath    string
	MTime      int64
	Duration   time.Duration
	BitRate    int64
	AnalyzedAt *time.Time
	Streams    []ma.Stream
}

// ReadStore reads the catalogue.
type ReadStore interface {
	// ListTop returns a page of top-level items and the next cursor ("" at
	// the end). It returns ErrBadQuery for a malformed cursor.
	ListTop(ctx context.Context, q Query) ([]Item, string, error)
	// CountTop counts what ListTop lists, all pages together.
	CountTop(ctx context.Context, q Query) (int, error)
	// FacetRows returns what the choices of a list are counted from, within
	// q's libraries, kind and age limit; the other filters are left out.
	FacetRows(ctx context.Context, q Query) ([]FacetRow, error)
	Item(ctx context.Context, itemID id.ID) (Item, error) // ErrNotFound
	Children(ctx context.Context, parentID id.ID) ([]Item, error)
	ChildCounts(ctx context.Context, ids []id.ID) (map[id.ID]int, error)
	// Credits of a work, in the provider's order.
	Credits(ctx context.Context, itemID id.ID) ([]Credit, error)
	// CollectionOf returns the saga of a work, nil for none.
	CollectionOf(ctx context.Context, itemID id.ID) (*Collection, error)
	// VisiblePerson returns a person credited on a work within q's rights (ErrNotFound).
	VisiblePerson(ctx context.Context, personID id.ID, q Query) (Person, error)
	// SearchPeople finds people by name credited on a work within q's rights, Works counted.
	SearchPeople(ctx context.Context, q Query, text string, limit int) ([]Person, error)
	// SearchGenres lists the kind and genres of works within q's rights whose
	// genres hold every word of text (the last one a prefix).
	SearchGenres(ctx context.Context, q Query, text string) ([]GenreRow, error)
	// AddWish keeps a wish of an account's (once).
	AddWish(ctx context.Context, account id.ID, w Wish) error
	// RemoveWish forgets one.
	RemoveWish(ctx context.Context, account id.ID, provider, externalID string) error
	// CountWishes counts an account's wishes.
	CountWishes(ctx context.Context, account id.ID) (int, error)
	// Wishers lists the accounts with a wish they were not told of yet.
	Wishers(ctx context.Context) ([]id.ID, error)
	// WishTold keeps that the account was told its wish arrived.
	WishTold(ctx context.Context, account id.ID, provider, externalID string, at time.Time) error
	// WishesOf lists an account's wishes, the latest first, with the work
	// answering each within q's rights.
	WishesOf(ctx context.Context, account id.ID, q Query) ([]Wish, error)
	// HeldWorks gives the item of each of these works within q's rights, with a whole file.
	HeldWorks(ctx context.Context, refs []WorkRef, q Query) (map[WorkRef]id.ID, error)
	// WishedParts names the parts of a saga an account wished for.
	WishedParts(ctx context.Context, account, collectionID id.ID) (map[string]bool, error)
	// ChosenCards names, among items, those chosen by hand to make their card.
	ChosenCards(ctx context.Context, items []id.ID) (map[id.ID]bool, error)
	// ChooseCard makes item its group's card, forgetting its twins' choice.
	ChooseCard(ctx context.Context, item id.ID, twins []id.ID) error
	// ClearCard forgets the choice of these items.
	ClearCard(ctx context.Context, items []id.ID) error
	// PersonCredits lists what a person did on each work within q's rights.
	PersonCredits(ctx context.Context, personID id.ID, q Query) ([]PersonCredit, error)
	// SetPersonDetails keeps what the provider says of a person (nil: nothing).
	SetPersonDetails(ctx context.Context, personID id.ID, d *metadata.PersonDetails, now time.Time) error
	// SagaInfo gives a saga's provider id and when its works were asked (ErrNotFound).
	SagaInfo(ctx context.Context, collectionID id.ID) (string, *time.Time, error)
	// SetSagaParts replaces the works the provider lists in a saga.
	SetSagaParts(ctx context.Context, collectionID id.ID, parts []metadata.SagaPart, now time.Time) error
	// SagaParts lists a saga's works at the provider, with the one held within q's rights.
	SagaParts(ctx context.Context, collectionID id.ID, q Query) ([]SagaPart, error)
	// Collections lists the sagas with a work within q's rights, by name.
	Collections(ctx context.Context, q Query) ([]Collection, error)
	// VisibleCollection returns a saga with a work within q's rights (ErrNotFound).
	VisibleCollection(ctx context.Context, collectionID id.ID, q Query) (Collection, error)
	// Markers of a file, in order.
	Markers(ctx context.Context, fileID id.ID) ([]Marker, error)
	// Chapters of a file, in order.
	Chapters(ctx context.Context, fileID id.ID) ([]ChapterView, error)
	// FilesUnder returns the live files of every item under the roots.
	FilesUnder(ctx context.Context, roots []id.ID) ([]FileInfo, error)
	// Arrivals of files still downloading, among ids (ADR 0048).
	Arrivals(ctx context.Context, ids []id.ID) (map[id.ID]Arrival, error)
	// Artwork returns the images of items.
	Artwork(ctx context.Context, items []id.ID) (map[id.ID][]ArtworkRef, error)
	// ArtworkByID returns one image (ErrNotFound).
	ArtworkByID(ctx context.Context, artID id.ID) (ArtworkRef, error)
	// ArtworkToAnalyze returns images without a tone, after an id, in order.
	ArtworkToAnalyze(ctx context.Context, after id.ID, limit int) ([]ArtworkRef, error)
	// SetArtworkTone keeps the tone of an image, if path is still its image.
	SetArtworkTone(ctx context.Context, artID id.ID, path string, tone ImageTone, at time.Time) error
	// Search finds top-level items matching text within q's rights,
	// best first, from offset; more reports a next page.
	Search(ctx context.Context, q Query, text string, offset int) (items []Item, more bool, err error)
	// SetManual writes (or clears, nil) locked manual values.
	SetManual(ctx context.Context, itemID id.ID, values map[string]json.RawMessage, now time.Time) error
	// MarkFilesDeleted records files removed from the disk (delete.go).
	MarkFilesDeleted(ctx context.Context, files []id.ID, now time.Time) error
	// What belongs to an account, within q's rights (personal.go).
	AddToList(ctx context.Context, account, item id.ID, now time.Time) error
	RemoveFromList(ctx context.Context, account, item id.ID) error
	ListOf(ctx context.Context, account id.ID, q Query) ([]Item, string, error)
	ResumePoints(ctx context.Context, account id.ID, q Query) ([]PersonalRow, error)
	NextEpisode(ctx context.Context, account, root id.ID, season, episode int) (PersonalRow, bool, error)
	HistoryOf(ctx context.Context, account id.ID, q Query) ([]PersonalRow, string, error)
	ClearHistory(ctx context.Context, account id.ID) error
	// RemoveFromHistory: ErrNotFound when the entry is not the account's.
	RemoveFromHistory(ctx context.Context, account, entryID id.ID) error
}

// ArtworkRef is an image of an item at a provider.
type ArtworkRef struct {
	ID, ItemID    id.ID
	Kind, Source  string
	Path          string // provider path
	Locked        bool   // chosen by an administrator
	Width, Height int
	Language      string // "": the provider gives no language, the image carries no text
	Analyzed      bool   // the tone below was worked out, or could not be
	DominantColor string
	FocusX        *float64
}

// ArtworkView is an image as served (Artwork in the contract).
type ArtworkView struct {
	Kind   string `json:"kind"`
	URL    string `json:"url"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	// HasText: the image carries words, in Language. A client may want a backdrop
	// without any to set a logo on, and a poster with its title for a thumbnail.
	HasText  bool    `json:"has_text"`
	Language *string `json:"language"`
	// Known once the image was downloaded; absent before that, or if unreadable.
	DominantColor string   `json:"dominant_color,omitempty"`
	FocusX        *float64 `json:"focus_x,omitempty"`
}

// Service serves the catalogue to clients.
type Service struct {
	// privateOf finds the caller's own library: reachable by id, but kept out
	// of what the catalogue shows unless asked for.
	privateOf func(ctx context.Context, p identity.Principal) (id.ID, bool)
	// origins says which libraries came from linked servers (ADR 0050).
	origins   func(ctx context.Context) (map[id.ID]Origin, error)
	twinsOf   func(ctx context.Context, libs []id.ID) ([]Twin, error)
	twinCache twinCache
	totals    keptCache[int]
	facets    keptCache[Facets]
	music     *MusicOptions
	store     ReadStore
	visible   func(ctx context.Context, p identity.Principal) ([]id.ID, error)
	onChange  func(libraryID id.ID)
	previews  PreviewSource
	review    ReviewStore
	choose    Chooser
	curate    CurateStore
	saved     func(fileID id.ID) []Sidecar
	providers func(source string) metadata.Provider
	// progress reads the caller's resume points (private to the account).
	progress func(ctx context.Context, accountID id.ID, items []id.ID) (map[id.ID]Progress, error)
	trailers TrailerOptions
	wake     func(root, rel string) // nil: no wake-up
	// failed: when asking a provider about a person or a saga last failed.
	failed sync.Map
}

// Progress is where the caller stands in an item.
type Progress struct {
	PositionMs int64 `json:"position_ms"`
	Completed  bool  `json:"completed"`
}

// SetProgress plugs the resume points into the views.
func (s *Service) SetProgress(f func(ctx context.Context, accountID id.ID, items []id.ID) (map[id.ID]Progress, error)) {
	s.progress = f
}

// NewService returns a catalogue service. visible lists the libraries a
// caller may see.
func NewService(store ReadStore, visible func(ctx context.Context, p identity.Principal) ([]id.ID, error)) *Service {
	return &Service{store: store, visible: visible}
}

// Page of summaries.
type Page struct {
	Items      []Summary `json:"items"`
	NextCursor *string   `json:"next_cursor"`
	// Total counts every page; only the first page of a list carries it.
	Total *int `json:"total,omitempty"`
	// People: on the first page of a search, the people found by name.
	People []PersonView `json:"people,omitempty"`
	// Sagas and Genres: on the first page of a search, those found by name.
	Sagas  []CollectionView `json:"sagas,omitempty"`
	Genres []GenreHit       `json:"genres,omitempty"`
}

// Badge values: only properties proven by the analysis.
const (
	Badge2160p      = "2160p"
	Badge1080p      = "1080p"
	BadgeAtmos      = "dolby_atmos"
	BadgeSurround51 = "5.1"
	BadgeSurround71 = "7.1"
	AvailAvailable  = "available"
	AvailOffline    = "source_offline"
	AvailMissing    = "missing"
	// AvailArriving: still downloading, playable up to what has arrived
	// (ADR 0048).
	AvailArriving = "arriving"
)

// Summary is the list view of an item (ItemSummary in the contract).
type Summary struct {
	ID          string `json:"id"`
	Kind        Kind   `json:"kind"`
	Title       string `json:"title"`
	Year        *int   `json:"year,omitempty"`
	IndexNumber *int   `json:"index_number,omitempty"`
	// Untitled: a season or an episode nothing named; Title is the server's
	// stand-in ("Saison 2", "Épisode 3"), clients say it in their language.
	Untitled     bool          `json:"untitled,omitempty"`
	Genres       []string      `json:"genres"`
	DurationMs   *int64        `json:"duration_ms,omitempty"`
	ChildCount   *int          `json:"child_count,omitempty"`
	Badges       []string      `json:"badges"`
	Artwork      []ArtworkView `json:"artwork"`
	Availability string        `json:"availability"`
	Progress     *Progress     `json:"progress"`
	// Arrival: a film or an episode still downloading (availability
	// "arriving"), how far it is, for its card (ADR 0048).
	Arrival *ArrivalView `json:"arrival,omitempty"`
	// Origin: shared by a linked server (ADR 0050); absent for this server's own.
	Origin *Origin `json:"origin,omitempty"`
}

// SetPrivate says how to find an account's own library.
func (s *Service) SetPrivate(f func(ctx context.Context, p identity.Principal) (id.ID, bool)) {
	s.privateOf = f
}

// withoutOwn drops the caller's own library: on a shared screen, what is
// private stays out of what the catalogue shows, until asked for by its id.
func (s *Service) withoutOwn(ctx context.Context, p identity.Principal, libs []id.ID) []id.ID {
	if s.privateOf == nil {
		return libs
	}
	own, ok := s.privateOf(ctx, p)
	if !ok {
		return libs
	}
	return slices.DeleteFunc(slices.Clone(libs), func(l id.ID) bool { return l == own })
}

// adminItem reads an item for an administrator's action: what is in an
// account's own library does not exist for them.
func (s *Service) adminItem(ctx context.Context, p identity.Principal, itemID id.ID) (Item, error) {
	it, err := s.store.Item(ctx, itemID)
	if err != nil {
		return Item{}, err
	}
	libs, err := s.visible(ctx, p)
	if err != nil {
		return Item{}, err
	}
	if !slices.Contains(libs, it.LibraryID) {
		return Item{}, ErrNotFound
	}
	return it, nil
}

// scoped checks the filters of a list and brings it within p's rights. No
// library left means nothing to list.
func (s *Service) scoped(ctx context.Context, p identity.Principal, q Query) (Query, error) {
	libs, err := s.visible(ctx, p)
	if err != nil {
		return q, err
	}
	if len(q.Libraries) == 0 {
		libs = s.withoutOwn(ctx, p, libs)
	}
	if len(q.Libraries) > 0 { // a library filter narrows, never widens
		var keep []id.ID
		for _, l := range q.Libraries {
			if slices.Contains(libs, l) {
				keep = append(keep, l)
			}
		}
		libs = keep
	}
	// Held twice among the libraries listed: a list of one shows it all. A
	// received copy of a film held here stays out of the shared ones too.
	q.Hidden = s.hiddenTwins(ctx, libs, q.Origin)
	if q.Origin != "" {
		libs = byOrigin(libs, s.originsOf(ctx), q.Origin)
	}
	switch q.Kind {
	case "", Movie, Series, PersonalVideo:
	default:
		return q, fmt.Errorf("%w: kind", ErrBadQuery)
	}
	switch q.Quality {
	case "", Quality2160p, QualityHDR:
	default:
		return q, fmt.Errorf("%w: quality", ErrBadQuery)
	}
	if q.YearMin > 0 && q.YearMax > 0 && q.YearMin > q.YearMax {
		return q, fmt.Errorf("%w: year_min after year_max", ErrBadQuery)
	}
	q.Text = strings.TrimSpace(q.Text)
	if utf8.RuneCountInString(q.Text) > 200 {
		return q, fmt.Errorf("%w: q holds 200 characters at most", ErrBadQuery)
	}
	q.Libraries, q.AgeLimit = libs, AgeLimitValue(string(p.Policy.AgeLimit))
	return q, nil
}

// SetOnChange gives who is told that an administrator changed a work.
func (s *Service) SetOnChange(f func(libraryID id.ID)) { s.onChange = f }

// changed tells of a change already made: its failure must not undo the answer.
func (s *Service) changed(ctx context.Context, itemID id.ID) {
	if s.onChange == nil {
		return
	}
	if it, err := s.store.Item(ctx, itemID); err == nil {
		s.onChange(it.LibraryID)
	}
}

// List returns a page of top-level items visible to p.
func (s *Service) List(ctx context.Context, p identity.Principal, q Query) (Page, error) {
	q, err := s.scoped(ctx, p, q)
	if err != nil {
		return Page{}, err
	}
	first := q.Cursor == ""
	if len(q.Libraries) == 0 {
		page := Page{Items: []Summary{}}
		if first {
			page.Total = new(int)
		}
		return page, nil
	}
	switch q.Sort {
	case "":
		q.Sort = SortAdded
	case SortAdded, SortTitle, SortYear:
	default:
		return Page{}, fmt.Errorf("%w: sort", ErrBadQuery)
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	items, next, err := s.store.ListTop(ctx, q)
	if err != nil {
		return Page{}, err
	}
	sums, err := s.summaries(ctx, p, items)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: sums}
	if next != "" {
		page.NextCursor = &next
	}
	if first {
		total, err := s.total(ctx, q)
		if err != nil {
			return Page{}, err
		}
		page.Total = &total
	}
	return page, nil
}

// visibleRoot loads an item and checks that p may see its root.
func (s *Service) visibleRoot(ctx context.Context, p identity.Principal, itemID id.ID) (Item, Item, error) {
	it, err := s.store.Item(ctx, itemID)
	if err != nil {
		return Item{}, Item{}, err
	}
	root := it
	if it.RootID != it.ID {
		if root, err = s.store.Item(ctx, it.RootID); err != nil {
			return Item{}, Item{}, err
		}
	}
	libs, err := s.visible(ctx, p)
	if err != nil {
		return Item{}, Item{}, err
	}
	limit := AgeLimitValue(string(p.Policy.AgeLimit))
	if !slices.Contains(libs, root.LibraryID) || (limit < 99 && (root.AgeMin == nil || int64(*root.AgeMin) > limit)) {
		return Item{}, Item{}, ErrNotFound // indistinguishable from absent
	}
	return it, root, nil
}

// WorkOf is the film or series itemID belongs to; ErrNotFound when p does not see it.
func (s *Service) WorkOf(ctx context.Context, p identity.Principal, itemID id.ID) (id.ID, error) {
	_, root, err := s.visibleRoot(ctx, p, itemID)
	return root.ID, err
}

// UpNext is the episode p goes on with in a series; nil for a film, or once everything is seen.
func (s *Service) UpNext(ctx context.Context, p identity.Principal, series id.ID) (*id.ID, error) {
	return s.nextEpisodeOf(ctx, p, series)
}

// Children lists the seasons of a series or the episodes of a season.
func (s *Service) Children(ctx context.Context, p identity.Principal, itemID id.ID) (Page, error) {
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return Page{}, err
	}
	if it.Kind == Album || it.Kind == Track {
		return Page{}, ErrNotFound // /api/v1/music
	}
	kids, err := s.store.Children(ctx, it.ID)
	if err != nil {
		return Page{}, err
	}
	sums, err := s.summaries(ctx, p, kids)
	if err != nil {
		return Page{}, err
	}
	// Hide children with no file left (e.g. an episode removed from the disk).
	out := sums[:0]
	for _, sm := range sums {
		if sm.Availability != "" && sm.Availability != AvailMissing {
			out = append(out, sm)
		}
	}
	return Page{Items: out}, nil
}

// summaries builds the list views of items (any level).
func (s *Service) summaries(ctx context.Context, p identity.Principal, items []Item) ([]Summary, error) {
	out := make([]Summary, 0, len(items))
	if len(items) == 0 {
		return out, nil
	}
	roots, parents := []id.ID{}, []id.ID{}
	for _, it := range items {
		if !slices.Contains(roots, it.RootID) {
			roots = append(roots, it.RootID)
		}
		if it.Kind == Series || it.Kind == Season {
			parents = append(parents, it.ID)
		}
	}
	files, err := s.store.FilesUnder(ctx, roots)
	if err != nil {
		return nil, err
	}
	ids := make([]id.ID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	art, err := s.store.Artwork(ctx, ids)
	if err != nil {
		return nil, err
	}
	resume := map[id.ID]Progress{}
	if s.progress != nil && p.AccountID != (id.ID{}) {
		if resume, err = s.progress(ctx, p.AccountID, ids); err != nil {
			return nil, err
		}
	}
	counts, err := s.store.ChildCounts(ctx, parents)
	if err != nil {
		return nil, err
	}
	// Files per item: a top-level item owns every file of its tree; a
	// season owns its episodes' files.
	under := map[id.ID][]FileInfo{}
	parentOf := map[id.ID]id.ID{}
	for _, it := range items {
		if it.Kind == Season {
			kids, err := s.store.Children(ctx, it.ID)
			if err != nil {
				return nil, err
			}
			for _, k := range kids {
				parentOf[k.ID] = it.ID
			}
		}
	}
	// Files still arriving, for the cards of films and episodes.
	var arriving []id.ID
	for _, f := range files {
		if f.Arriving {
			arriving = append(arriving, f.FileID)
		}
	}
	arrivals := map[id.ID]Arrival{}
	if len(arriving) > 0 {
		if arrivals, err = s.store.Arrivals(ctx, arriving); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		under[f.RootID] = append(under[f.RootID], f)
		if f.ItemID != f.RootID {
			under[f.ItemID] = append(under[f.ItemID], f)
		}
		if season, ok := parentOf[f.ItemID]; ok {
			under[season] = append(under[season], f)
		}
	}
	origins := s.originsOf(ctx)
	for _, it := range items {
		fs := under[it.ID]
		sm := Summary{ID: id.Encode(id.Item, it.ID), Kind: it.Kind, Title: it.Title, Year: it.Year, IndexNumber: it.Index,
			Genres: nonNil(it.Genres), Badges: []string{}, Artwork: []ArtworkView{}, Availability: availability(fs)}
		sm.Untitled = (it.Kind == Season || it.Kind == Episode) && naming.IsDefaultTitle(it.Title)
		if o, ok := origins[it.LibraryID]; ok {
			sm.Origin = &o
		}
		for _, a := range shownArtwork(art[it.ID]) {
			view := ArtworkView{Kind: a.Kind, URL: "/api/v1/artwork/" + id.Encode(id.Artwork, a.ID), Width: a.Width, Height: a.Height,
				DominantColor: a.DominantColor, FocusX: a.FocusX}
			if a.Language != "" {
				lang := a.Language
				view.HasText, view.Language = true, &lang
			}
			sm.Artwork = append(sm.Artwork, view)
		}
		if r, ok := resume[it.ID]; ok {
			sm.Progress = &r
		}
		if sm.Availability == AvailArriving && it.Kind != Series && it.Kind != Season {
			for _, v := range versions(fs) {
				if a, ok := arrivals[v.main.FileID]; ok && v.main.Arriving {
					av := a.View(v.main.Duration.Milliseconds())
					sm.Arrival = &av
					break
				}
			}
		}
		if it.Kind == Series || it.Kind == Season {
			n := counts[it.ID]
			sm.ChildCount = &n
		}
		if vs := versions(fs); len(vs) > 0 {
			best := vs[0]
			sm.Badges = best.badges()
			if it.Kind != Series && it.Kind != Season && best.main.Duration > 0 {
				d := best.main.Duration.Milliseconds()
				sm.DurationMs = &d
			}
		}
		out = append(out, sm)
	}
	return out, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// availability of a set of files: available if one is present on an
// online source; source_offline if present ones are all on offline
// sources; missing otherwise. "" when there is no file at all.
func availability(fs []FileInfo) string {
	if len(fs) == 0 {
		return ""
	}
	offline, arriving := false, false
	for _, f := range fs {
		if f.Presence == "present" {
			if f.SourceOnline {
				return AvailAvailable
			}
			offline = true
		}
		if f.Arriving && f.SourceOnline {
			arriving = true
		}
	}
	switch {
	case arriving:
		return AvailArriving
	case offline:
		return AvailOffline
	}
	return AvailMissing
}

// version groups the files of one version.
type version struct {
	id, edition  id.ID
	editionLabel string
	files        []FileInfo
	main         FileInfo // the file shown and played: available first
	video        *ma.Stream
}

// versions groups files by version, best quality first.
func versions(fs []FileInfo) []*version {
	idx := map[id.ID]*version{}
	var out []*version
	for _, f := range fs {
		v := idx[f.VersionID]
		if v == nil {
			v = &version{id: f.VersionID, edition: f.EditionID, editionLabel: f.EditionLabel}
			idx[f.VersionID] = v
			out = append(out, v)
		}
		v.files = append(v.files, f)
	}
	for _, v := range out {
		v.main = v.files[0]
		for _, f := range v.files {
			if availability([]FileInfo{f}) == AvailAvailable {
				v.main = f
				break
			}
		}
		if availability([]FileInfo{v.main}) != AvailAvailable {
			for _, f := range v.files {
				if availability([]FileInfo{f}) == AvailArriving {
					v.main = f // what is still downloading, rather than nothing
					break
				}
			}
		}
		for i, st := range v.main.Streams {
			if st.Kind == ma.Video {
				v.video = &v.main.Streams[i]
				break
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *version) int {
		if c := cmp.Compare(b.rank(), a.rank()); c != 0 {
			return c
		}
		return cmp.Compare(b.main.BitRate, a.main.BitRate)
	})
	return out
}

// rank orders versions: resolution class, then HDR.
func (v *version) rank() int {
	if v.video == nil {
		return 0
	}
	r := resolutionClass(v.video.Width, v.video.Height) * 10
	switch {
	case v.video.HDR == ma.DolbyVision: // V2: Dolby Vision before HDR10, at a same resolution
		r += 6
	case v.video.HDR != "" && v.video.HDR != ma.SDR:
		r += 5
	}
	return r
}

// resolutionClass: 4 = 2160p, 3 = 1080p, 2 = 720p, 1 = SD. Widths count
// too: a 1920×800 scope film is 1080p.
func resolutionClass(w, h int) int {
	switch {
	case w >= 3200 || h >= 1800:
		return 4
	case w >= 1700 || h >= 1000:
		return 3
	case w >= 1100 || h >= 700:
		return 2
	case w > 0 || h > 0:
		return 1
	}
	return 0
}

// label describes a version from its analysis ("4K Dolby Vision", "1080p").
func (v *version) label() string {
	if !v.main.Analysed || v.video == nil {
		return "Analyse en attente"
	}
	parts := []string{[]string{"", "SD", "720p", "1080p", "4K"}[resolutionClass(v.video.Width, v.video.Height)]}
	switch v.video.HDR {
	case ma.HDR10:
		parts = append(parts, "HDR10")
	case ma.HLG:
		parts = append(parts, "HLG")
	case ma.DolbyVision:
		parts = append(parts, "Dolby Vision")
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// badges lists only properties proven by the analysis.
func (v *version) badges() []string {
	out := []string{}
	if v.video != nil {
		switch resolutionClass(v.video.Width, v.video.Height) {
		case 4:
			out = append(out, Badge2160p)
		case 3:
			out = append(out, Badge1080p)
		}
		switch v.video.HDR {
		case ma.HDR10, ma.HLG, ma.DolbyVision:
			out = append(out, string(v.video.HDR))
		}
	}
	channels, atmos := 0, false
	for _, st := range v.main.Streams {
		if st.Kind == ma.Audio {
			channels = max(channels, st.Channels)
			atmos = atmos || strings.Contains(strings.ToLower(st.Profile), "atmos")
		}
	}
	if atmos {
		out = append(out, BadgeAtmos)
	}
	switch {
	case channels >= 8:
		out = append(out, BadgeSurround71)
	case channels == 6:
		out = append(out, BadgeSurround51)
	}
	return out
}

// Place says where a playable item sits, for what p sees: its title (the series of an episode), and an
// episode's season and number. Synced playback (ADR 0064) names the room's media with it.
type Place struct {
	Kind            Kind
	Title           string
	RootID          id.ID
	Season, Episode int
}

// PlaceOf finds itemID's place; ErrNotFound when p does not see it, or nothing of it is left on disk.
func (s *Service) PlaceOf(ctx context.Context, p identity.Principal, itemID id.ID) (Place, error) {
	d, err := s.Get(ctx, p, itemID) // the same checks as the title page: visibility, age, files present
	if err != nil {
		return Place{}, err
	}
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return Place{}, err
	}
	pl := Place{Kind: it.Kind, Title: d.Title, RootID: it.RootID}
	if it.Kind == Episode {
		if it.Index != nil {
			pl.Episode = *it.Index
		}
		if it.ParentID != nil {
			if season, err := s.store.Item(ctx, *it.ParentID); err == nil && season.Index != nil {
				pl.Season = *season.Index
			}
		}
	}
	return pl, nil
}
