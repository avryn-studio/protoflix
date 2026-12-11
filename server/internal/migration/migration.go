// Package migration brings a household over from another media server
// (ADR 0031): Jellyfin, Emby and Plex.
//
// A source is read, never written: its reader only sends GET requests (or
// opens a database read-only). What it gives is a Snapshot in a neutral
// shape; the service matches the snapshot's files and works against the
// catalogue, shows the administrator a dry run, then writes what was
// matched. Writing again is safe: every write is an upsert that keeps newer
// ProtoFlix state, so an interrupted import is resumed by running it again.
package migration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// SourceKind names a server we migrate from.
type SourceKind string

const (
	Jellyfin SourceKind = "jellyfin"
	Emby     SourceKind = "emby"
	Plex     SourceKind = "plex"
)

// Snapshot is what a source holds, in a neutral shape.
type Snapshot struct {
	Server    ServerInfo
	Users     []User
	Libraries []Library
	Items     []Item
	// States are per user and per item: played, position, favourite.
	States []State
	// PlexTV says how asking plex.tv went, when it was agreed: ok, refused or
	// unreachable; "" when it was not asked.
	PlexTV string
}

// ServerInfo identifies the source server.
type ServerInfo struct {
	Kind    SourceKind `json:"kind"`
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Version string     `json:"version"`
}

// User is an account of the source. Its password is never read: no source
// gives it back, and a hash from another server could not be checked anyway.
type User struct {
	ID       string
	Name     string
	Admin    bool
	Disabled bool
	// AllLibraries, or the source library IDs in Libraries.
	AllLibraries bool
	Libraries    []string
	RemoteAccess bool
	// Partial: the source gives this user's watched items with their dates,
	// but not their resume positions (Plex accounts other than its owner).
	Partial bool
}

// Library is a source library and its folders, as the source sees them.
type Library struct {
	ID    string
	Name  string
	Kind  string // movies, series, music, other
	Paths []string
}

// ItemKind is what an item is in the source.
type ItemKind string

const (
	Movie   ItemKind = "movie"
	Series  ItemKind = "series"
	Episode ItemKind = "episode"
)

// Item is a film, a series or an episode of the source.
type Item struct {
	ID        string
	Kind      ItemKind
	Title     string
	Year      int
	Path      string            // file (film, episode) or folder (series)
	Size      int64             // bytes; 0 when the source does not say
	Providers map[string]string // tmdb, imdb, tvdb
	// Episodes: their series (an Item of kind Series) and numbers.
	SeriesID string
	Season   *int
	Number   *int
	// DurationMs is the runtime when known.
	DurationMs int64
	// Locked is what the source's administrator fixed by hand; nil for none.
	Locked *Locked
}

// Locked holds the metadata a source keeps from its own refreshes: only the
// fields locked there are set. They become ProtoFlix's manual, locked values.
type Locked struct {
	Title         *string
	OriginalTitle *string
	SortTitle     *string
	Synopsis      *string
	Year          *int
	Genres        []string // nil: not locked
}

// values gives the locked fields in ProtoFlix's names and JSON shapes, with
// the bounds a manual correction has; a value out of them is left out, and so
// is an empty one: a source locks a whole item to keep its title or poster,
// and an empty locked synopsis would hide the provider's here.
func (l *Locked) values() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if l == nil {
		return out
	}
	text := func(field string, v *string, max int) {
		if v == nil {
			return
		}
		t := strings.TrimSpace(strings.ToValidUTF8(*v, ""))
		if t == "" || len(t) > max {
			return
		}
		out[field], _ = json.Marshal(t)
	}
	text("title", l.Title, 300)
	text("original_title", l.OriginalTitle, 300)
	text("sort_title", l.SortTitle, 300)
	text("synopsis", l.Synopsis, 10000)
	if l.Year != nil && *l.Year >= 1880 && *l.Year <= 2200 {
		out["year"], _ = json.Marshal(*l.Year)
	}
	if l.Genres != nil {
		g := []string{}
		for _, x := range l.Genres {
			if x = strings.TrimSpace(x); x != "" && len(x) <= 64 && len(g) < 20 {
				g = append(g, x)
			}
		}
		if len(g) > 0 {
			out["genres"], _ = json.Marshal(g)
		}
	}
	return out
}

// State is one user's state on one item.
type State struct {
	UserID     string
	ItemID     string
	Played     bool
	PositionMs int64
	PlayCount  int
	Favorite   bool
	LastPlayed time.Time // zero when unknown
}

// Reader reads a source. It must never change it.
type Reader interface {
	Read(ctx context.Context) (Snapshot, error)
}

// Error is a migration error with a stable API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

func badRequest(msg string) error {
	return &Error{Code: "bad_request", Status: http.StatusBadRequest, Msg: msg}
}

// ErrRunning: one migration at a time.
var ErrRunning = &Error{Code: "migration_running", Status: http.StatusConflict, Msg: "a migration is already running"}

// sourceError wraps a failure to read the source: its message is shown to
// the administrator, who must tell a wrong key from an unreachable server.
func sourceError(code, msg string) error {
	return &Error{Code: code, Status: http.StatusBadGateway, Msg: msg}
}

// PathMap rewrites a source folder into one the ProtoFlix server sees.
type PathMap struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Auto: proposed by the server, not typed by the administrator.
	Auto bool `json:"auto,omitempty"`
}

// Request is what the administrator asks for, for a dry run or an import.
type Request struct {
	Kind   SourceKind
	URL    string
	APIKey string
	// PathMap is applied longest prefix first. Folders the administrator did
	// not map get a proposal when one is obvious (same last folder name).
	PathMap []PathMap
	// Users maps a source user ID to a ProtoFlix account ID; an empty value
	// skips the user. A user left out gets the account of the same name, if any.
	Users map[string]string
	// PlexTV: the administrator agrees that plex.tv is asked for the tokens
	// of the Plex server's friends (one GET; nothing kept, nothing written).
	PlexTV bool
}

// Store is the server's side: the catalogue to match against, and the
// writes of an import.
type Store interface {
	Index(ctx context.Context) (Index, error)
	Accounts(ctx context.Context) ([]Account, error)
	Apply(ctx context.Context, account id.ID, writes []Write) (Written, error)
	// Lock writes a work's locked values as manual ones, except the fields
	// ProtoFlix already has a manual value for: those are kept and counted.
	// It returns the work's library when something was written.
	Lock(ctx context.Context, item id.ID, values map[string]json.RawMessage) (Written, id.ID, error)
}

// Account is a ProtoFlix account a source user may be matched with.
type Account struct {
	ID    id.ID
	Name  string
	Email string
	Admin bool
}

// WriteKind is one kind of state an import writes.
type WriteKind int

const (
	WriteProgress WriteKind = iota // resume position or finished
	WriteHistory                   // one viewing in the history
	WriteList                      // in « Ma liste »
)

// Write is one change for one account.
type Write struct {
	Kind       WriteKind
	Item       id.ID
	PositionMs int64
	DurationMs int64
	Completed  bool
	At         time.Time
}

// Written counts what an import changed; Kept counts what ProtoFlix already
// had, newer or the same, and kept.
type Written struct {
	Progress int `json:"progress"`
	History  int `json:"history"`
	List     int `json:"list"`
	// Locked counts metadata fields written as manual, locked values.
	Locked int `json:"locked"`
	Kept   int `json:"kept"`
}

func (w *Written) add(o Written) {
	w.Progress += o.Progress
	w.History += o.History
	w.List += o.List
	w.Locked += o.Locked
	w.Kept += o.Kept
}

// Options configure the service.
type Options struct {
	// Open returns the reader of a request; nil uses the built-in readers.
	Open func(Request) (Reader, error)
	// HTTPClient reaches the source; nil uses a client with timeouts.
	HTTPClient *http.Client
	Now        func() time.Time
	// PlexTVURL is plex.tv's address; "" is the real one. Tests change it.
	PlexTVURL string
	// Changed is told of each library where locked metadata was written, as
	// after an administrator's correction; nil tells no one.
	Changed func(libraryID id.ID)
}

// Service runs dry runs and imports.
type Service struct {
	store Store
	o     Options
	mu    sync.Mutex
}

// NewService returns the migration service.
func NewService(store Store, o Options) *Service {
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 2 * time.Minute}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.PlexTVURL == "" {
		o.PlexTVURL = PlexTV
	}
	s := &Service{store: store, o: o}
	if s.o.Open == nil {
		s.o.Open = s.open
	}
	return s
}

func (s *Service) open(r Request) (Reader, error) {
	switch r.Kind {
	case Jellyfin, Emby:
		return NewJellyfin(r.Kind, r.URL, r.APIKey, s.o.HTTPClient)
	case Plex:
		plexTV := ""
		if r.PlexTV {
			plexTV = s.o.PlexTVURL
		}
		return NewPlex(r.URL, r.APIKey, plexTV, s.o.HTTPClient)
	}
	return nil, badRequest("unknown source kind")
}

// Preview reads the source and reports what an import would do, writing nothing.
func (s *Service) Preview(ctx context.Context, r Request) (Report, error) {
	return s.run(ctx, r, true)
}

// Import reads the source again and writes what is matched. Running it
// twice is harmless: the second run writes nothing new.
func (s *Service) Import(ctx context.Context, r Request) (Report, error) {
	return s.run(ctx, r, false)
}

func (s *Service) run(ctx context.Context, r Request, dry bool) (Report, error) {
	if !s.mu.TryLock() {
		return Report{}, ErrRunning
	}
	defer s.mu.Unlock()
	rd, err := s.o.Open(r)
	if err != nil {
		return Report{}, err
	}
	snap, err := rd.Read(ctx)
	if err != nil {
		return Report{}, err
	}
	idx, err := s.store.Index(ctx)
	if err != nil {
		return Report{}, err
	}
	accounts, err := s.store.Accounts(ctx)
	if err != nil {
		return Report{}, err
	}
	paths := effectiveMap(r.PathMap, snap.Libraries, idx.Roots())
	m := newMatcher(idx, paths)
	rep := Report{DryRun: dry, Source: snap.Server, PathMap: paths, PlexTV: snap.PlexTV}
	rep.Libraries = libraryReport(snap.Libraries, paths, idx.Roots())

	matched := map[string]id.ID{}
	items := map[string]Item{}
	for _, it := range snap.Items {
		items[it.ID] = it
	}
	for _, it := range snap.Items {
		res := m.match(it, items)
		rep.Items.Total++
		switch res.by {
		case byPath:
			rep.Items.ByPath++
		case byIDs:
			rep.Items.ByIDs++
		case byName:
			rep.Items.ByName++
		default:
			rep.Items.Unmatched++
			if len(rep.Unmatched) < maxUnmatched {
				rep.Unmatched = append(rep.Unmatched, Unmatched{Kind: it.Kind, Title: it.Title, Year: it.Year,
					Series: seriesTitle(it, items), Season: it.Season, Number: it.Number, Path: it.Path, Tried: res.tried})
			}
			continue
		}
		matched[it.ID] = res.item
	}
	rep.UnmatchedTotal = rep.Items.Unmatched

	// Locked metadata belongs to the works, not to a user: written first, once.
	changed := map[id.ID]bool{}
	defer func() {
		if s.o.Changed != nil {
			for lib := range changed {
				s.o.Changed(lib)
			}
		}
	}()
	for _, it := range snap.Items {
		vals := it.Locked.values()
		if len(vals) == 0 {
			continue
		}
		rep.Locked.Total++
		target, ok := matched[it.ID]
		if !ok {
			continue
		}
		rep.Locked.Matched++
		if dry {
			continue
		}
		w, lib, err := s.store.Lock(ctx, target, vals)
		if err != nil {
			return rep, err
		}
		if w.Locked > 0 {
			changed[lib] = true
		}
		rep.Written.add(w)
	}

	byUser := map[string][]State{}
	for _, st := range snap.States {
		byUser[st.UserID] = append(byUser[st.UserID], st)
	}
	owner := soleAdmins(snap.Users, r.Users, accounts)
	for _, u := range snap.Users {
		ur := UserReport{ID: u.ID, Name: u.Name, Admin: u.Admin, Disabled: u.Disabled, Partial: u.Partial}
		acc, auto, ok, err := pickAccount(u, r.Users, accounts)
		if err != nil {
			return Report{}, err
		}
		if ok && auto {
			ur.AutoBy = "name"
		}
		if !ok && owner != nil && owner.user == u.ID {
			acc, auto, ok = owner.account, true, true
			ur.AutoBy = "admin"
		}
		if ok {
			ur.AccountID, ur.AccountName, ur.Auto = id.Encode(id.Account, acc.ID), acc.Name, auto
		}
		writes := s.plan(byUser[u.ID], matched, items, &ur)
		if ok && !dry && len(writes) > 0 {
			w, err := s.store.Apply(ctx, acc.ID, writes)
			if err != nil {
				return rep, err
			}
			ur.Written = &w
			rep.Written.add(w)
		}
		rep.Users = append(rep.Users, ur)
	}
	return rep, nil
}

// plan turns a user's states into writes, counting what has no match.
func (s *Service) plan(states []State, matched map[string]id.ID, items map[string]Item, ur *UserReport) []Write {
	var out []Write
	for _, st := range states {
		it := items[st.ItemID]
		target, ok := matched[st.ItemID]
		if st.Played {
			ur.Played.Total++
		} else if st.PositionMs > 0 {
			ur.InProgress.Total++
		}
		if st.Favorite {
			ur.Favorites.Total++
		}
		if !ok {
			continue
		}
		switch {
		case st.Played && it.Kind != Series:
			ur.Played.Matched++
			out = append(out, Write{Kind: WriteProgress, Item: target, Completed: true, DurationMs: it.DurationMs, At: st.LastPlayed})
			if !st.LastPlayed.IsZero() {
				out = append(out, Write{Kind: WriteHistory, Item: target, At: st.LastPlayed})
			}
		case st.Played:
			// A whole series marked played: its episodes carry their own state.
			ur.Played.Matched++
		case st.PositionMs > 0 && it.Kind != Series:
			ur.InProgress.Matched++
			out = append(out, Write{Kind: WriteProgress, Item: target, PositionMs: st.PositionMs, DurationMs: it.DurationMs, At: st.LastPlayed})
		}
		if st.Favorite {
			// « Ma liste » holds works: a favourite episode has no place there.
			if it.Kind == Episode {
				ur.Favorites.NotTaken++
				continue
			}
			ur.Favorites.Matched++
			out = append(out, Write{Kind: WriteList, Item: target, At: st.LastPlayed})
		}
	}
	return out
}

type ownerLink struct {
	user    string
	account Account
}

// soleAdmins links the source's only administrator with ProtoFlix's only
// administrator, when the names do not: a Plex owner is often « Administrator »
// and the one migrating is that same person. Nothing is linked when either
// side has several, when the administrator chose for that user, or when that
// account already belongs to another source user by name.
func soleAdmins(users []User, chosen map[string]string, accounts []Account) *ownerLink {
	var admins []User
	for _, u := range users {
		if u.Admin && !u.Disabled {
			admins = append(admins, u)
		}
	}
	var accs []Account
	for _, a := range accounts {
		if a.Admin {
			accs = append(accs, a)
		}
	}
	if len(admins) != 1 || len(accs) != 1 {
		return nil
	}
	if _, ok := chosen[admins[0].ID]; ok {
		return nil
	}
	for _, u := range users {
		if a, _, ok, _ := pickAccount(u, chosen, accounts); ok && a.ID == accs[0].ID {
			return nil
		}
	}
	return &ownerLink{user: admins[0].ID, account: accs[0]}
}

// pickAccount finds the ProtoFlix account of a source user: the
// administrator's choice, or else the account of the same name.
func pickAccount(u User, chosen map[string]string, accounts []Account) (Account, bool, bool, error) {
	if v, ok := chosen[u.ID]; ok {
		if v == "" {
			return Account{}, false, false, nil
		}
		want, err := id.Decode(id.Account, v)
		if err != nil {
			return Account{}, false, false, badRequest("unknown account " + v)
		}
		for _, a := range accounts {
			if a.ID == want {
				return a, false, true, nil
			}
		}
		return Account{}, false, false, badRequest("unknown account " + v)
	}
	name := strings.ToLower(strings.TrimSpace(u.Name))
	var found []Account
	for _, a := range accounts {
		local, _, _ := strings.Cut(strings.ToLower(a.Email), "@")
		if strings.ToLower(strings.TrimSpace(a.Name)) == name || local == name {
			found = append(found, a)
		}
	}
	if len(found) == 1 {
		return found[0], true, true, nil
	}
	return Account{}, false, false, nil
}

func seriesTitle(it Item, items map[string]Item) string {
	if it.Kind != Episode {
		return ""
	}
	return items[it.SeriesID].Title
}

// Report is the dry run or the import's outcome.
type Report struct {
	DryRun    bool         `json:"dry_run"`
	Source    ServerInfo   `json:"source"`
	PathMap   []PathMap    `json:"path_map"`
	Libraries []LibReport  `json:"libraries"`
	Users     []UserReport `json:"users"`
	Items     ItemCounts   `json:"items"`
	// Locked counts the works whose metadata the source locked, and how many
	// found their ProtoFlix work.
	Locked    Count       `json:"locked"`
	Unmatched []Unmatched `json:"unmatched"`
	// UnmatchedTotal can exceed len(Unmatched), which is capped.
	UnmatchedTotal int     `json:"unmatched_total"`
	Written        Written `json:"written"`
	// PlexTV: how asking plex.tv for friends' tokens went (ok, refused,
	// unreachable); absent when it was not asked.
	PlexTV string `json:"plex_tv,omitempty"`
}

const maxUnmatched = 500

// LibReport is a source library and where its folders land.
type LibReport struct {
	Name    string         `json:"name"`
	Kind    string         `json:"kind"`
	Folders []FolderReport `json:"folders"`
}

// FolderReport tells where one source folder is on this server.
type FolderReport struct {
	Path string `json:"path"`
	// MappedTo is the folder after the path map; Found: it is in (or is) a
	// ProtoFlix library folder.
	MappedTo string `json:"mapped_to"`
	Found    bool   `json:"found"`
}

// ItemCounts counts films, series and episodes by how they were matched.
type ItemCounts struct {
	Total     int `json:"total"`
	ByPath    int `json:"by_path"`
	ByIDs     int `json:"by_ids"`
	ByName    int `json:"by_name"`
	Unmatched int `json:"unmatched"`
}

// Unmatched is a source item with no ProtoFlix counterpart.
type Unmatched struct {
	Kind   ItemKind `json:"kind"`
	Title  string   `json:"title"`
	Year   int      `json:"year,omitempty"`
	Series string   `json:"series,omitempty"`
	Season *int     `json:"season,omitempty"`
	Number *int     `json:"number,omitempty"`
	Path   string   `json:"path"`
	// Tried is the path looked for on this server.
	Tried string `json:"tried,omitempty"`
}

// UserReport is one source user's part.
type UserReport struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Admin       bool   `json:"admin"`
	Disabled    bool   `json:"disabled"`
	Partial     bool   `json:"partial,omitempty"`
	AccountID   string `json:"account_id,omitempty"`
	AccountName string `json:"account_name,omitempty"`
	Auto        bool   `json:"auto,omitempty"`
	// AutoBy says how an account was found alone: "name", or "admin" (the
	// only administrator on both sides).
	AutoBy     string   `json:"auto_by,omitempty"`
	Played     Count    `json:"played"`
	InProgress Count    `json:"in_progress"`
	Favorites  Count    `json:"favorites"`
	Written    *Written `json:"written,omitempty"`
}

// Count is how many states a user had, and how many found their item.
type Count struct {
	Total   int `json:"total"`
	Matched int `json:"matched"`
	// NotTaken: matched but with no place in ProtoFlix (a favourite episode).
	NotTaken int `json:"not_taken,omitempty"`
}

func libraryReport(libs []Library, paths []PathMap, roots []Root) []LibReport {
	out := make([]LibReport, 0, len(libs))
	for _, l := range libs {
		lr := LibReport{Name: l.Name, Kind: l.Kind, Folders: []FolderReport{}}
		for _, p := range l.Paths {
			to := applyMap(paths, p)
			_, _, found := rootOf(roots, to)
			if !found {
				found = hasRootUnder(roots, to)
			}
			lr.Folders = append(lr.Folders, FolderReport{Path: p, MappedTo: to, Found: found})
		}
		out = append(out, lr)
	}
	return out
}

// effectiveMap is the administrator's map plus a proposal for each source
// folder that it leaves out and that has one obvious counterpart here.
func effectiveMap(given []PathMap, libs []Library, roots []Root) []PathMap {
	out := make([]PathMap, 0, len(given))
	for _, p := range given {
		if strings.TrimSpace(p.From) == "" {
			continue
		}
		out = append(out, PathMap{From: p.From, To: p.To})
	}
	for _, l := range libs {
		for _, folder := range l.Paths {
			to := applyMap(out, folder)
			if _, _, ok := rootOf(roots, to); ok || hasRootUnder(roots, to) {
				continue
			}
			var cands []Root
			for _, r := range roots {
				if strings.EqualFold(lastElem(r.Path), lastElem(folder)) {
					cands = append(cands, r)
				}
			}
			if len(cands) == 1 {
				out = append(out, PathMap{From: folder, To: cands[0].Path, Auto: true})
			}
		}
	}
	return out
}

// sortMap orders a path map longest source prefix first.
func sortMap(m []PathMap) []PathMap {
	c := append([]PathMap(nil), m...)
	sort.SliceStable(c, func(i, j int) bool { return len(norm(c[i].From)) > len(norm(c[j].From)) })
	return c
}

// applyMap rewrites a source path with the longest matching prefix.
func applyMap(m []PathMap, p string) string {
	np := norm(p)
	for _, e := range sortMap(m) {
		from := strings.TrimSuffix(norm(e.From), "/")
		if np == from || strings.HasPrefix(np, from+"/") {
			return strings.TrimSuffix(norm(e.To), "/") + np[len(from):]
		}
	}
	return np
}

// norm uses forward slashes, as rel_path does, so that a Windows source and
// a Linux server (or the reverse) compare.
func norm(p string) string { return strings.ReplaceAll(strings.TrimSpace(p), `\`, "/") }

func lastElem(p string) string {
	p = strings.TrimSuffix(norm(p), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// String for logs: never the key.
func (r Request) String() string { return fmt.Sprintf("%s %s", r.Kind, r.URL) }
