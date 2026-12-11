package migration

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// plexReader reads a Plex Media Server through its local API, with the
// owner's token (X-Plex-Token). It only ever sends GET requests, and only to
// that server, unless the administrator agreed to ask plex.tv (ADR 0031).
//
// The token belongs to the server's owner, so the films, series and
// episodes come with the owner's state (viewCount, viewOffset,
// lastViewedAt). The other accounts (managed users, friends) have their own
// tokens, which only plex.tv gives: from them the server's own history is
// read, which says what they watched to the end and when, not where they
// stopped.
//
// With the administrator's agreement (plexTV set), one more GET goes to
// plex.tv: the server's share list, which holds each friend's token for this
// server. A friend's state is then read like the owner's, with positions,
// through this server, and the tokens are forgotten with the reader. Managed
// users (Plex Home) are not in that list: their token comes only from a POST
// to plex.tv (switching user), which a migration does not send.
type plexReader struct {
	base   string
	token  string
	plexTV string // plex.tv's address when agreed, else ""
	client *http.Client
}

// PlexTV is plex.tv's address.
const PlexTV = "https://plex.tv"

// NewPlex returns a reader for a Plex Media Server; plexTV, plex.tv's
// address or "", says whether friends' tokens may be asked from it.
func NewPlex(rawURL, token, plexTV string, client *http.Client) (Reader, error) {
	base, token, err := checkSource(rawURL, token)
	if err != nil {
		return nil, err
	}
	return &plexReader{base: base, token: token, plexTV: strings.TrimSuffix(plexTV, "/"), client: client}, nil
}

// plexOwner is the local ID of the server's owner, whose token reads it.
const plexOwner = "1"

func (p *plexReader) get(ctx context.Context, path string, q url.Values, out any) error {
	return p.fetch(ctx, path, q, p.token, out)
}

// fetch sends one GET with a token, or none for /identity.
func (p *plexReader) fetch(ctx context.Context, path string, q url.Values, token string, out any) error {
	u := p.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	req.Header.Set("X-Plex-Product", "ProtoFlix migration")
	req.Header.Set("X-Plex-Client-Identifier", "protoflix-migration")
	return getJSON(p.client, req, path, "Plex", out)
}

// plexBool reads Plex's flags, sent as true, 1 or "1" depending on the route.
type plexBool bool

func (b *plexBool) UnmarshalJSON(d []byte) error {
	s := strings.Trim(string(d), `"`)
	*b = plexBool(s == "true" || s == "1")
	return nil
}

type plexRoot struct {
	MediaContainer struct {
		FriendlyName      string `json:"friendlyName"`
		MachineIdentifier string `json:"machineIdentifier"`
		Version           string `json:"version"`
	}
}

type plexSections struct {
	MediaContainer struct {
		Directory []struct {
			Key      string `json:"key"`
			Type     string `json:"type"` // movie, show, artist, photo
			Title    string `json:"title"`
			Location []struct {
				Path string `json:"path"`
			} `json:"Location"`
		} `json:"Directory"`
	}
}

type plexTag struct {
	Tag string `json:"tag"`
}

type plexItem struct {
	RatingKey            string `json:"ratingKey"`
	Type                 string `json:"type"` // movie, show, episode
	Title                string `json:"title"`
	OriginalTitle        string `json:"originalTitle"`
	TitleSort            string `json:"titleSort"`
	Summary              string `json:"summary"`
	Year                 int    `json:"year"`
	GUID                 string `json:"guid"`
	Duration             int64  `json:"duration"`
	ViewCount            int    `json:"viewCount"`
	ViewOffset           int64  `json:"viewOffset"`
	LastViewedAt         int64  `json:"lastViewedAt"`
	GrandparentRatingKey string `json:"grandparentRatingKey"`
	ParentIndex          *int   `json:"parentIndex"`
	Index                *int   `json:"index"`
	GUIDs                []struct {
		ID string `json:"id"`
	} `json:"Guid"`
	Media []struct {
		Part []struct {
			File string `json:"file"`
			Size int64  `json:"size"`
		} `json:"Part"`
	} `json:"Media"`
	Location []struct {
		Path string `json:"path"`
	} `json:"Location"`
	Genre []plexTag `json:"Genre"`
	Field []struct {
		Name   string   `json:"name"`
		Locked plexBool `json:"locked"`
	} `json:"Field"`
}

type plexPage struct {
	MediaContainer struct {
		Size      int        `json:"size"`
		TotalSize int        `json:"totalSize"`
		Metadata  []plexItem `json:"Metadata"`
	}
}

type plexAccounts struct {
	MediaContainer struct {
		Account []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"Account"`
	}
}

type plexHistory struct {
	MediaContainer struct {
		Size      int `json:"size"`
		TotalSize int `json:"totalSize"`
		Metadata  []struct {
			RatingKey string `json:"ratingKey"`
			ViewedAt  int64  `json:"viewedAt"`
			AccountID int64  `json:"accountID"`
		} `json:"Metadata"`
	}
}

// plexBatch is how many works one /library/metadata request reads whole.
const plexBatch = 100

// Plex's types in /library/sections/{key}/all?type=…
const (
	plexMovieType   = "1"
	plexShowType    = "2"
	plexEpisodeType = "4"
)

// Read takes the server, its libraries, every film, series and episode once
// with the owner's state, then the accounts and the server's history.
func (p *plexReader) Read(ctx context.Context) (Snapshot, error) {
	var snap Snapshot
	// Asked before the token is sent: another server (a Jellyfin chosen as
	// Plex) is said as such, not as a refused token.
	var ident plexRoot
	err := p.fetch(ctx, "/identity", nil, "", &ident)
	var me *Error
	if ctx.Err() != nil || (errors.As(err, &me) && me.Code == "source_unreachable") {
		return snap, err
	}
	if err != nil || ident.MediaContainer.MachineIdentifier == "" {
		return snap, sourceError("source_not_plex", "this server is not a Plex Media Server")
	}
	var root plexRoot
	if err := p.get(ctx, "/", nil, &root); err != nil {
		return snap, err
	}
	if root.MediaContainer.MachineIdentifier == "" {
		return snap, sourceError("source_unexpected", "this server does not answer as a Plex Media Server does")
	}
	snap.Server = ServerInfo{Kind: Plex, ID: root.MediaContainer.MachineIdentifier, Name: root.MediaContainer.FriendlyName,
		Version: root.MediaContainer.Version}

	var secs plexSections
	if err := p.get(ctx, "/library/sections", nil, &secs); err != nil {
		return snap, err
	}
	var works []string // films and series, read whole for their locks
	index := map[string]int{}
	for _, d := range secs.MediaContainer.Directory {
		lib := Library{ID: d.Key, Name: d.Title, Kind: plexLibraryKind(d.Type)}
		for _, l := range d.Location {
			lib.Paths = append(lib.Paths, l.Path)
		}
		snap.Libraries = append(snap.Libraries, lib)
		var types []string
		switch d.Type {
		case "movie":
			types = []string{plexMovieType}
		case "show":
			types = []string{plexShowType, plexEpisodeType}
		default:
			continue
		}
		for _, typ := range types {
			err := p.items(ctx, p.token, d.Key, typ, func(it plexItem) {
				out, ok := plexToItem(it)
				if !ok {
					return
				}
				if _, dup := index[out.ID]; dup {
					return
				}
				if out.Kind != Episode {
					works = append(works, out.ID)
				}
				index[out.ID] = len(snap.Items)
				snap.Items = append(snap.Items, out)
				if st, ok := plexState(it); ok && out.Kind != Series {
					snap.States = append(snap.States, st)
				}
			})
			if err != nil {
				return snap, err
			}
		}
	}

	// A listing has no Field elements (the locks) and no show folder, and
	// only some genres: films and series are read whole, by batches. Plex
	// gives several items for ratingKeys joined by commas. Episodes are left
	// out: their locks are rare, and there are many of them.
	for start := 0; start < len(works); start += plexBatch {
		keys := make([]string, 0, plexBatch)
		for _, k := range works[start:min(len(works), start+plexBatch)] {
			keys = append(keys, url.PathEscape(k))
		}
		var page plexPage
		if err := p.get(ctx, "/library/metadata/"+strings.Join(keys, ","), nil, &page); err != nil {
			return snap, err
		}
		for _, full := range page.MediaContainer.Metadata {
			i, ok := index[full.RatingKey]
			if !ok {
				continue
			}
			it := &snap.Items[i]
			it.Locked = plexLocked(full)
			if it.Kind == Series && it.Path == "" && len(full.Location) == 1 {
				it.Path = full.Location[0].Path
			}
		}
	}

	var accs plexAccounts
	if err := p.get(ctx, "/accounts", nil, &accs); err != nil {
		return snap, err
	}
	known := map[string]bool{}
	for _, a := range accs.MediaContainer.Account {
		uid := strconv.FormatInt(a.ID, 10)
		if a.ID <= 0 || strings.TrimSpace(a.Name) == "" {
			continue // 0 is the server itself
		}
		known[uid] = true
		snap.Users = append(snap.Users, User{ID: uid, Name: a.Name, Admin: uid == plexOwner, AllLibraries: uid == plexOwner,
			Partial: uid != plexOwner})
	}
	for i := range snap.States {
		snap.States[i].UserID = plexOwner
	}
	if !known[plexOwner] {
		// An owner the server does not list (older servers): still the token's.
		snap.Users = append([]User{{ID: plexOwner, Name: root.MediaContainer.FriendlyName, Admin: true, AllLibraries: true}}, snap.Users...)
	}

	// Friends whose token plex.tv gives: their state as the owner's, with positions.
	full := map[string]bool{plexOwner: true}
	if p.plexTV != "" {
		tokens, status := p.friendTokens(ctx, root.MediaContainer.MachineIdentifier)
		snap.PlexTV = status
		for i, u := range snap.Users {
			tok := tokens[u.ID]
			if tok == "" || u.ID == plexOwner {
				continue
			}
			states, err := p.friendStates(ctx, u.ID, tok, index)
			if err != nil {
				return snap, err
			}
			snap.States = append(snap.States, states...)
			snap.Users[i].Partial = false
			full[u.ID] = true
		}
	}

	states, err := p.history(ctx, known, full, index)
	if err != nil {
		return snap, err
	}
	snap.States = append(snap.States, states...)
	return snap, nil
}

// plexSharedServers is plex.tv's share list of one server (XML only).
type plexSharedServers struct {
	Shared []struct {
		UserID      string `xml:"userID,attr"`
		AccessToken string `xml:"accessToken,attr"`
	} `xml:"SharedServer"`
}

// friendTokens asks plex.tv, with the owner's token, for the share list of
// this server: one GET, nothing written there. The tokens live only as long
// as this reading. The status says how it went: ok, refused or unreachable.
func (p *plexReader) friendTokens(ctx context.Context, machineID string) (map[string]string, string) {
	u := p.plexTV + "/api/servers/" + url.PathEscape(machineID) + "/shared_servers"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "unreachable"
	}
	req.Header.Set("Accept", "application/xml")
	req.Header.Set("X-Plex-Token", p.token)
	req.Header.Set("X-Plex-Product", "ProtoFlix migration")
	req.Header.Set("X-Plex-Client-Identifier", "protoflix-migration")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, "unreachable"
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, "refused" // an unclaimed server, or another account's token
	case resp.StatusCode != http.StatusOK:
		return nil, "unreachable"
	}
	var list plexSharedServers
	if err := xml.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&list); err != nil {
		return nil, "unreachable"
	}
	out := map[string]string{}
	for _, s := range list.Shared {
		if s.UserID != "" && s.AccessToken != "" {
			out[s.UserID] = s.AccessToken
		}
	}
	return out, "ok"
}

// friendStates reads, with a friend's token, the sections shared with them
// and their state on each film and episode.
func (p *plexReader) friendStates(ctx context.Context, uid, token string, index map[string]int) ([]State, error) {
	var secs plexSections
	if err := p.fetch(ctx, "/library/sections", nil, token, &secs); err != nil {
		return nil, err
	}
	var out []State
	for _, d := range secs.MediaContainer.Directory {
		var typ string
		switch d.Type {
		case "movie":
			typ = plexMovieType
		case "show":
			typ = plexEpisodeType
		default:
			continue
		}
		err := p.items(ctx, token, d.Key, typ, func(it plexItem) {
			if _, ok := index[it.RatingKey]; !ok {
				return
			}
			if st, ok := plexState(it); ok {
				st.UserID = uid
				out = append(out, st)
			}
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// items pages through one section's films, series or episodes, as the
// token's account sees them.
func (p *plexReader) items(ctx context.Context, token, section, typ string, each func(plexItem)) error {
	q := url.Values{}
	q.Set("type", typ)
	q.Set("includeGuids", "1")
	q.Set("X-Plex-Container-Size", strconv.Itoa(pageSize))
	path := "/library/sections/" + url.PathEscape(section) + "/all"
	for start := 0; ; {
		q.Set("X-Plex-Container-Start", strconv.Itoa(start))
		var page plexPage
		if err := p.fetch(ctx, path, q, token, &page); err != nil {
			return err
		}
		for _, it := range page.MediaContainer.Metadata {
			each(it)
		}
		n := len(page.MediaContainer.Metadata)
		start += n
		if n == 0 || (page.MediaContainer.TotalSize > 0 && start >= page.MediaContainer.TotalSize) || (page.MediaContainer.TotalSize == 0 && n < pageSize) {
			return nil
		}
	}
}

// history reads the server's viewing history: each account other than the
// owner gets, per film or episode, « watched » with its last date and count.
// The owner's state (and that of friends read with their token, in full)
// comes from the listings, which also hold positions.
func (p *plexReader) history(ctx context.Context, accounts, full map[string]bool, items map[string]int) ([]State, error) {
	type key struct{ user, item string }
	seen := map[key]*State{}
	q := url.Values{}
	q.Set("sort", "viewedAt:desc")
	q.Set("X-Plex-Container-Size", strconv.Itoa(pageSize))
	for start := 0; ; {
		q.Set("X-Plex-Container-Start", strconv.Itoa(start))
		var page plexHistory
		if err := p.get(ctx, "/status/sessions/history/all", q, &page); err != nil {
			return nil, err
		}
		for _, h := range page.MediaContainer.Metadata {
			uid := strconv.FormatInt(h.AccountID, 10)
			if full[uid] || !accounts[uid] || h.RatingKey == "" {
				continue
			}
			if _, ok := items[h.RatingKey]; !ok {
				continue // music, or a file Plex has since forgotten
			}
			k := key{uid, h.RatingKey}
			st := seen[k]
			if st == nil {
				st = &State{UserID: uid, ItemID: h.RatingKey, Played: true}
				seen[k] = st
			}
			st.PlayCount++
			if at := time.Unix(h.ViewedAt, 0).UTC(); h.ViewedAt > 0 && at.After(st.LastPlayed) {
				st.LastPlayed = at
			}
		}
		n := len(page.MediaContainer.Metadata)
		start += n
		if n == 0 || (page.MediaContainer.TotalSize > 0 && start >= page.MediaContainer.TotalSize) || (page.MediaContainer.TotalSize == 0 && n < pageSize) {
			break
		}
	}
	out := make([]State, 0, len(seen))
	for _, st := range seen {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UserID != out[j].UserID {
			return out[i].UserID < out[j].UserID
		}
		return out[i].ItemID < out[j].ItemID
	})
	return out, nil
}

func plexToItem(it plexItem) (Item, bool) {
	out := Item{ID: it.RatingKey, Title: it.Title, Year: it.Year, DurationMs: it.Duration, Providers: plexProviders(it)}
	if out.ID == "" {
		return out, false
	}
	switch it.Type {
	case "movie":
		out.Kind = Movie
	case "show":
		out.Kind = Series
		if len(it.Location) == 1 {
			out.Path = it.Location[0].Path
		}
	case "episode":
		out.Kind = Episode
		out.SeriesID, out.Season, out.Number = it.GrandparentRatingKey, it.ParentIndex, it.Index
	default:
		return out, false
	}
	if out.Kind != Series {
		// A film in several versions has several files: the first is enough
		// to find the work.
		for _, m := range it.Media {
			if len(m.Part) > 0 && m.Part[0].File != "" {
				out.Path, out.Size = m.Part[0].File, m.Part[0].Size
				break
			}
		}
	}
	out.Locked = plexLocked(it)
	return out, true
}

// plexState is the state of the token's account on a film or an episode.
func plexState(it plexItem) (State, bool) {
	st := State{ItemID: it.RatingKey, Played: it.ViewCount > 0, PlayCount: it.ViewCount, PositionMs: it.ViewOffset}
	if it.LastViewedAt > 0 {
		st.LastPlayed = time.Unix(it.LastViewedAt, 0).UTC()
	}
	if st.PositionMs > 0 {
		// Watched before, started again and stopped half-way: the position
		// is the newer fact, as Plex shows it.
		st.Played = false
	}
	return st, st.Played || st.PositionMs > 0
}

// plexProviders reads the provider IDs: the Guid list of the current
// agents (imdb://tt…, tmdb://…, tvdb://…), else the legacy agents' guid
// (com.plexapp.agents.imdb://tt…?lang=en, …themoviedb://…, …thetvdb://…).
func plexProviders(it plexItem) map[string]string {
	out := map[string]string{}
	for _, g := range it.GUIDs {
		scheme, v, ok := strings.Cut(g.ID, "://")
		if ok && v != "" && (scheme == "imdb" || scheme == "tmdb" || scheme == "tvdb") {
			out[scheme] = v
		}
	}
	if len(out) > 0 {
		return out
	}
	scheme, v, ok := strings.Cut(it.GUID, "://")
	if !ok {
		return out
	}
	if it.Type != "movie" && it.Type != "show" {
		return out // an episode's legacy guid is series/season/episode: its series decides
	}
	v, _, _ = strings.Cut(v, "?")
	v, _, _ = strings.Cut(v, "/")
	if v == "" {
		return out
	}
	switch strings.TrimPrefix(scheme, "com.plexapp.agents.") {
	case "imdb":
		out["imdb"] = v
	case "themoviedb":
		out["tmdb"] = v
	case "thetvdb":
		out["tvdb"] = v
	}
	return out
}

// plexLocked is what an item keeps from Plex's refreshes: its Field
// elements with locked set (title, originalTitle, titleSort, summary, year
// or originallyAvailableAt, genre…), of which ProtoFlix keeps these.
func plexLocked(it plexItem) *Locked {
	var l Locked
	set := false
	for _, f := range it.Field {
		if !f.Locked {
			continue
		}
		switch f.Name {
		case "title":
			l.Title, set = &it.Title, true
		case "originalTitle":
			l.OriginalTitle, set = &it.OriginalTitle, true
		case "titleSort":
			l.SortTitle, set = &it.TitleSort, true
		case "summary":
			l.Synopsis, set = &it.Summary, true
		case "year", "originallyAvailableAt":
			if it.Year > 0 {
				l.Year, set = &it.Year, true
			}
		case "genre":
			l.Genres, set = tags(it.Genre), true
		}
	}
	if !set {
		return nil
	}
	return &l
}

func tags(t []plexTag) []string {
	out := []string{}
	for _, x := range t {
		out = append(out, x.Tag)
	}
	return out
}

func plexLibraryKind(t string) string {
	switch t {
	case "movie":
		return "movies"
	case "show":
		return "series"
	case "artist":
		return "music"
	}
	return "other"
}
