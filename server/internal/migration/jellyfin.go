package migration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// jellyfinReader reads a Jellyfin (or Emby) server through its REST API,
// with an administrator's API key. It only ever sends GET requests.
//
// Formats checked on 2026-11-08 against the Jellyfin OpenAPI description
// (api.jellyfin.org) and jellyfin/jellyfin's controllers: see ADR 0031.
type jellyfinReader struct {
	kind   SourceKind
	base   string
	key    string
	client *http.Client
}

// pageSize bounds one /Items answer.
const pageSize = 500

// maxBody bounds one answer of the source: a page of 500 items is far below.
const maxBody = 64 << 20

// NewJellyfin returns a reader for a Jellyfin or Emby server.
func NewJellyfin(kind SourceKind, rawURL, key string, client *http.Client) (Reader, error) {
	base, key, err := checkSource(rawURL, key)
	if err != nil {
		return nil, err
	}
	return &jellyfinReader{kind: kind, base: base, key: key, client: client}, nil
}

// checkSource checks a source's address and key, as typed by the administrator.
func checkSource(rawURL, key string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", badRequest("the server address must be an http:// or https:// URL")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", badRequest("the server address must not carry a user, a query or a fragment")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", badRequest("an API key of the source server is required")
	}
	return strings.TrimSuffix(u.String(), "/"), key, nil
}

func (j *jellyfinReader) get(ctx context.Context, path string, q url.Values, out any) error {
	return j.fetch(ctx, path, q, true, out)
}

// fetch sends one GET; signed carries the API key, which a public route does
// not need.
func (j *jellyfinReader) fetch(ctx context.Context, path string, q url.Values, signed bool, out any) error {
	u := j.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	switch {
	case !signed:
	case j.kind == Emby:
		req.Header.Set("X-Emby-Token", j.key)
	default:
		// The scheme every Jellyfin since 10.7 accepts; the legacy headers and
		// the api_key query can be turned off on 10.11.
		req.Header.Set("Authorization", `MediaBrowser Client="ProtoFlix", Device="ProtoFlix migration", DeviceId="protoflix-migration", Version="1", Token="`+j.key+`"`)
	}
	return getJSON(j.client, req, path, string(j.kind), out)
}

// getJSON sends one GET to a source and decodes its answer, telling a wrong
// key from an unreachable server.
func getJSON(client *http.Client, req *http.Request, path, kind string, out any) error {
	ctx := req.Context()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return sourceError("source_unreachable", "the source server did not answer in time")
		}
		return sourceError("source_unreachable", "the source server cannot be reached at this address")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return sourceError("source_unauthorized", "the source server refused the API key")
	case resp.StatusCode == http.StatusForbidden:
		return sourceError("source_forbidden", "the API key is not an administrator's")
	case resp.StatusCode != http.StatusOK:
		return sourceError("source_unexpected", fmt.Sprintf("the source server answered %d to %s", resp.StatusCode, path))
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxBody))
	if err := dec.Decode(out); err != nil {
		return sourceError("source_unexpected", "the source server's answer to "+path+" is not what a "+kind+" server sends")
	}
	return nil
}

type jfInfo struct {
	ID          string `json:"Id"`
	ServerName  string
	Version     string
	ProductName string
}

// jfPublicInfo is /System/Info/Public, answered without a key by both.
// Jellyfin (10.x to 12.2, read on the Pixel's on 2026-11-29) sends
// ProductName "Jellyfin Server"; Emby 4.x sends no ProductName at all
// (dev.emby.media, PublicSystemInfo: LocalAddress(es), WanAddress,
// RemoteAddresses, ServerName, Version, Id).
type jfPublicInfo struct {
	ID          string `json:"Id"`
	Version     string
	ProductName string
}

// product tells Jellyfin from Emby by their public information; "" when it
// cannot say, and then the keyed requests decide.
func (p jfPublicInfo) product() SourceKind {
	name := strings.ToLower(p.ProductName)
	switch {
	case strings.Contains(name, "jellyfin"):
		return Jellyfin
	case strings.Contains(name, "emby"):
		return Emby
	case name != "" || p.ID == "":
		return ""
	}
	// No ProductName: Emby, whose versions are 3.x and 4.x; Jellyfin started at 10.
	major, err := strconv.Atoi(strings.SplitN(p.Version, ".", 2)[0])
	if err == nil && major < 10 {
		return Emby
	}
	return ""
}

// checkProduct asks the source what it is before any key is sent, so that a
// Jellyfin read as an Emby (or the reverse) is said as such instead of as a
// refused key: the two send the key differently.
func (j *jellyfinReader) checkProduct(ctx context.Context) error {
	var pub jfPublicInfo
	err := j.fetch(ctx, "/System/Info/Public", nil, false, &pub)
	var me *Error
	if ctx.Err() != nil || (errors.As(err, &me) && me.Code == "source_unreachable") {
		return err
	}
	if err != nil {
		return nil // an older or locked-down server: the keyed requests decide
	}
	switch got := pub.product(); {
	case got == "" || got == j.kind:
		return nil
	case got == Jellyfin:
		return sourceError("source_is_jellyfin", "this server is a Jellyfin, not an Emby: choose Jellyfin as the source")
	default:
		return sourceError("source_is_emby", "this server is an Emby, not a Jellyfin: choose Emby as the source")
	}
}

type jfUser struct {
	ID     string `json:"Id"`
	Name   string
	Policy struct {
		IsAdministrator    bool
		IsDisabled         bool
		EnableAllFolders   bool
		EnabledFolders     []string
		EnableRemoteAccess bool
	}
}

type jfFolder struct {
	Name           string
	Locations      []string
	CollectionType string
	ItemID         string `json:"ItemId"`
}

type jfUserData struct {
	Played                bool
	PlaybackPositionTicks int64
	PlayCount             int
	IsFavorite            bool
	LastPlayedDate        *time.Time
}

type jfItem struct {
	ID                string `json:"Id"`
	Name              string
	Type              string
	Path              string
	ProductionYear    int
	ProviderIDs       map[string]string `json:"ProviderIds"`
	SeriesID          string            `json:"SeriesId"`
	ParentIndexNumber *int
	IndexNumber       *int
	RunTimeTicks      int64
	UserData          *jfUserData
	// With Fields=Settings,OriginalTitle,Overview,Genres: what the
	// administrator locked. LockData locks the whole item.
	OriginalTitle string
	Overview      string
	Genres        []string
	LockData      bool
	LockedFields  []string
}

type jfPage struct {
	Items            []jfItem
	TotalRecordCount int
}

// ticks are 100 ns: 10 000 per millisecond.
const ticksPerMs = 10_000

const itemTypes = "Movie,Series,Episode"

// Read takes the server, its users and libraries, every film, series and
// episode once, then each user's played, started and favourite items.
func (j *jellyfinReader) Read(ctx context.Context) (Snapshot, error) {
	var snap Snapshot
	if err := j.checkProduct(ctx); err != nil {
		return snap, err
	}
	var info jfInfo
	if err := j.get(ctx, "/System/Info", nil, &info); err != nil {
		return snap, err
	}
	snap.Server = ServerInfo{Kind: j.kind, ID: info.ID, Name: info.ServerName, Version: info.Version}

	var users []jfUser
	if err := j.get(ctx, "/Users", nil, &users); err != nil {
		return snap, err
	}
	for _, u := range users {
		snap.Users = append(snap.Users, User{ID: u.ID, Name: u.Name, Admin: u.Policy.IsAdministrator, Disabled: u.Policy.IsDisabled,
			AllLibraries: u.Policy.EnableAllFolders, Libraries: u.Policy.EnabledFolders, RemoteAccess: u.Policy.EnableRemoteAccess})
	}

	var folders []jfFolder
	if err := j.get(ctx, "/Library/VirtualFolders", nil, &folders); err != nil {
		return snap, err
	}
	for _, f := range folders {
		snap.Libraries = append(snap.Libraries, Library{ID: f.ItemID, Name: f.Name, Kind: libraryKind(f.CollectionType), Paths: f.Locations})
	}

	err := j.items(ctx, "", "", func(it jfItem) {
		if out, ok := toItem(it); ok {
			snap.Items = append(snap.Items, out)
		}
	})
	if err != nil {
		return snap, err
	}

	for _, u := range users {
		seen := map[string]int{}
		for _, filter := range []string{"IsPlayed", "IsResumable", "IsFavorite"} {
			err := j.items(ctx, u.ID, filter, func(it jfItem) {
				if it.UserData == nil {
					return
				}
				st := State{UserID: u.ID, ItemID: it.ID, Played: it.UserData.Played, PositionMs: it.UserData.PlaybackPositionTicks / ticksPerMs,
					PlayCount: it.UserData.PlayCount, Favorite: it.UserData.IsFavorite}
				if it.UserData.LastPlayedDate != nil {
					st.LastPlayed = it.UserData.LastPlayedDate.UTC()
				}
				if i, ok := seen[it.ID]; ok {
					snap.States[i] = st // same item under two filters: one state
					return
				}
				seen[it.ID] = len(snap.States)
				snap.States = append(snap.States, st)
			})
			if err != nil {
				return snap, err
			}
		}
	}
	return snap, nil
}

// items pages through /Items (with a user's data when userID is set).
func (j *jellyfinReader) items(ctx context.Context, userID, filter string, each func(jfItem)) error {
	path := "/Items"
	q := url.Values{}
	q.Set("Recursive", "true")
	q.Set("IncludeItemTypes", itemTypes)
	q.Set("EnableImages", "false")
	q.Set("Limit", strconv.Itoa(pageSize))
	q.Set("SortBy", "SortName")
	if userID == "" {
		q.Set("Fields", "Path,ProviderIds,Settings,OriginalTitle,Overview,Genres")
		q.Set("EnableUserData", "false")
	} else {
		q.Set("Filters", filter)
		q.Set("EnableUserData", "true")
		if j.kind == Emby {
			path = "/Users/" + url.PathEscape(userID) + "/Items"
		} else {
			q.Set("userId", userID)
		}
	}
	for start := 0; ; {
		q.Set("StartIndex", strconv.Itoa(start))
		var page jfPage
		if err := j.get(ctx, path, q, &page); err != nil {
			return err
		}
		for _, it := range page.Items {
			each(it)
		}
		start += len(page.Items)
		if len(page.Items) == 0 || start >= page.TotalRecordCount {
			return nil
		}
	}
}

func toItem(it jfItem) (Item, bool) {
	out := Item{ID: it.ID, Title: it.Name, Year: it.ProductionYear, Path: it.Path, Providers: map[string]string{},
		DurationMs: it.RunTimeTicks / ticksPerMs}
	switch it.Type {
	case "Movie":
		out.Kind = Movie
	case "Series":
		out.Kind = Series
	case "Episode":
		out.Kind = Episode
		out.SeriesID, out.Season, out.Number = it.SeriesID, it.ParentIndexNumber, it.IndexNumber
	default:
		return out, false
	}
	out.Locked = jfLocked(it)
	for k, v := range it.ProviderIDs {
		switch strings.ToLower(k) {
		case "tmdb", "imdb", "tvdb":
			out.Providers[strings.ToLower(k)] = v
		}
	}
	return out, true
}

func libraryKind(collectionType string) string {
	switch strings.ToLower(collectionType) {
	case "movies":
		return "movies"
	case "tvshows":
		return "series"
	case "music":
		return "music"
	}
	return "other"
}

// jfLocked is what an item keeps from Jellyfin's refreshes: everything with
// LockData, else the fields named in LockedFields (MetadataField: Name,
// Overview, Genres, Cast, Studios, Tags, OfficialRating…), of which ProtoFlix
// keeps the title, the synopsis and the genres.
func jfLocked(it jfItem) *Locked {
	var l Locked
	set := false
	if it.LockData {
		l.Title, l.Synopsis, l.Genres = &it.Name, &it.Overview, nonNilStrings(it.Genres)
		if it.OriginalTitle != "" {
			l.OriginalTitle = &it.OriginalTitle
		}
		if it.ProductionYear > 0 {
			l.Year = &it.ProductionYear
		}
		return &l
	}
	for _, f := range it.LockedFields {
		switch f {
		case "Name":
			l.Title, set = &it.Name, true
		case "Overview":
			l.Synopsis, set = &it.Overview, true
		case "Genres":
			l.Genres, set = nonNilStrings(it.Genres), true
		}
	}
	if !set {
		return nil
	}
	return &l
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
