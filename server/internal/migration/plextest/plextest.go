// Package plextest is a fake Plex Media Server for tests: the few read-only
// routes a migration uses, answered in JSON the way Plex Media Server 1.4x
// answers them with Accept: application/json (ADR 0031), from data the test
// gives. It fails the test on any request that is not a GET, and refuses a
// request without the token, except /identity, which Plex answers to anyone.
// A friend's token sees the friend's own state. PlexTV starts a fake plex.tv
// that gives the friends' tokens to the owner (the share list).
package plextest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Section is a library section.
type Section struct {
	Key   string
	Type  string // movie, show, artist
	Title string
	Paths []string
}

// Item is a film, a show or an episode, with the owner's state.
type Item struct {
	Section    string
	RatingKey  string
	Type       string // movie, show, episode
	Title      string
	Year       int
	File       string // films and episodes
	Size       int64
	Folder     string // shows: their Location
	DurationMs int64
	// GUIDs are the current agents' (imdb://…, tmdb://…, tvdb://…); LegacyGUID
	// is the item's guid attribute.
	GUIDs      []string
	LegacyGUID string
	Show       string // episodes: the show's rating key
	Season     int
	Episode    int
	// The owner's state.
	ViewCount    int
	ViewOffsetMs int64
	LastViewedAt int64 // seconds
	// Locked field names (title, summary, genre…), and what they hold.
	Locked        []string
	Summary       string
	OriginalTitle string
	Genres        []string
	// Others are friends' states, by account ID.
	Others map[int64]Watch
}

// Watch is one account's state on an item.
type Watch struct {
	ViewCount    int
	ViewOffsetMs int64
	LastViewedAt int64
}

// Account is an account the server knows.
type Account struct {
	ID   int64
	Name string
}

// View is one line of the server's history.
type View struct {
	RatingKey string
	AccountID int64
	ViewedAt  int64 // seconds
}

// Server is the fake's data.
type Server struct {
	Token    string
	Name     string
	Version  string
	Sections []Section
	Items    []Item
	Accounts []Account
	History  []View
	// PageCap, when set, answers fewer items than asked, to make the reader page.
	PageCap int
	// Friends are the tokens plex.tv gives for this server, by account ID.
	Friends map[int64]string

	mu       sync.Mutex
	requests []string
}

// Requests returns the requests so far, as "GET /path".
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Start serves the fake until the test ends.
func (s *Server) Start(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Method+" "+r.URL.Path)
		s.mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("plextest: %s %s: a migration must never change its source", r.Method, r.URL.Path)
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		if !strings.Contains(r.Header.Get("Accept"), "application/json") {
			t.Errorf("plextest: %s without Accept: application/json, Plex would answer XML", r.URL.Path)
		}
		if r.URL.Path == "/identity" {
			write(w, map[string]any{"MediaContainer": map[string]any{"size": 0, "claimed": true,
				"machineIdentifier": "9f8e7d6c5b4a", "version": s.Version}})
			return
		}
		who := int64(1)
		if tok := r.Header.Get("X-Plex-Token"); tok != s.Token || r.URL.Query().Has("X-Plex-Token") {
			who = 0
			for id, ft := range s.Friends {
				if tok == ft && tok != "" {
					who = id
				}
			}
			if who == 0 || (r.URL.Path != "/library/sections" && !strings.HasSuffix(r.URL.Path, "/all")) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		switch path := r.URL.Path; {
		case path == "/":
			write(w, map[string]any{"MediaContainer": map[string]any{"size": 0, "friendlyName": s.Name,
				"machineIdentifier": "9f8e7d6c5b4a", "version": s.Version, "platform": "Linux"}})
		case path == "/library/sections":
			dirs := []map[string]any{}
			for i, sec := range s.Sections {
				locs := []map[string]any{}
				for j, p := range sec.Paths {
					locs = append(locs, map[string]any{"id": i*10 + j, "path": p})
				}
				dirs = append(dirs, map[string]any{"key": sec.Key, "type": sec.Type, "title": sec.Title, "agent": "tv.plex.agents.movie",
					"Location": locs})
			}
			write(w, map[string]any{"MediaContainer": map[string]any{"size": len(dirs), "Directory": dirs}})
		case strings.HasPrefix(path, "/library/sections/") && strings.HasSuffix(path, "/all"):
			s.all(t, w, r, strings.TrimSuffix(strings.TrimPrefix(path, "/library/sections/"), "/all"), who)
		case strings.HasPrefix(path, "/library/metadata/"):
			// Several ratingKeys joined by commas give several items (python-plexapi's fetchItems).
			keys := strings.Split(strings.TrimPrefix(path, "/library/metadata/"), ",")
			out := []any{}
			for _, it := range s.Items {
				if slices.Contains(keys, it.RatingKey) {
					out = append(out, s.item(it, true, true))
				}
			}
			if len(out) == 0 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			write(w, map[string]any{"MediaContainer": map[string]any{"size": len(out), "Metadata": out}})
		case path == "/accounts":
			accs := []map[string]any{{"id": 0, "key": "/accounts/0", "name": ""}}
			for _, a := range s.Accounts {
				accs = append(accs, map[string]any{"id": a.ID, "key": "/accounts/" + strconv.FormatInt(a.ID, 10), "name": a.Name})
			}
			write(w, map[string]any{"MediaContainer": map[string]any{"size": len(accs), "Account": accs}})
		case path == "/status/sessions/history/all":
			rows := []map[string]any{}
			for i, v := range s.History {
				rows = append(rows, map[string]any{"historyKey": "/status/sessions/history/" + strconv.Itoa(i+1),
					"ratingKey": v.RatingKey, "key": "/library/metadata/" + v.RatingKey, "viewedAt": v.ViewedAt, "accountID": v.AccountID, "deviceID": 1})
			}
			s.page(w, r, rows)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

var typeOf = map[string]string{"1": "movie", "2": "show", "4": "episode"}

func (s *Server) all(t *testing.T, w http.ResponseWriter, r *http.Request, section string, who int64) {
	q := r.URL.Query()
	want, ok := typeOf[q.Get("type")]
	if !ok {
		t.Errorf("plextest: /all with type %q", q.Get("type"))
	}
	guids := q.Get("includeGuids") == "1"
	rows := []map[string]any{}
	for _, it := range s.Items {
		if it.Section == section && it.Type == want {
			if who != 1 {
				o := it.Others[who]
				it.ViewCount, it.ViewOffsetMs, it.LastViewedAt = o.ViewCount, o.ViewOffsetMs, o.LastViewedAt
			}
			rows = append(rows, s.item(it, guids, false))
		}
	}
	s.page(w, r, rows)
}

// page answers a slice, as Plex does with X-Plex-Container-Start and -Size.
func (s *Server) page(w http.ResponseWriter, r *http.Request, rows []map[string]any) {
	q := r.URL.Query()
	start, _ := strconv.Atoi(q.Get("X-Plex-Container-Start"))
	size, err := strconv.Atoi(q.Get("X-Plex-Container-Size"))
	if err != nil || size <= 0 {
		size = len(rows)
	}
	if s.PageCap > 0 {
		size = min(size, s.PageCap)
	}
	out := []map[string]any{}
	if start < len(rows) {
		out = rows[start:min(len(rows), start+size)]
	}
	write(w, map[string]any{"MediaContainer": map[string]any{"size": len(out), "totalSize": len(rows), "offset": start, "Metadata": out}})
}

// item renders an item. As Plex 1.43 does (N100, 2026-12-11), a listing has
// one genre only, no Field elements and no show Location: the full record has them.
func (s *Server) item(it Item, guids, full bool) map[string]any {
	m := map[string]any{"ratingKey": it.RatingKey, "key": "/library/metadata/" + it.RatingKey, "type": it.Type, "title": it.Title,
		"summary": it.Summary, "addedAt": 1700000000}
	if it.Year > 0 {
		m["year"] = it.Year
	}
	if it.OriginalTitle != "" {
		m["originalTitle"] = it.OriginalTitle
	}
	if it.LegacyGUID != "" {
		m["guid"] = it.LegacyGUID
	} else {
		m["guid"] = "plex://" + it.Type + "/5d77" + it.RatingKey
	}
	if guids && len(it.GUIDs) > 0 {
		g := []map[string]any{}
		for _, id := range it.GUIDs {
			g = append(g, map[string]any{"id": id})
		}
		m["Guid"] = g
	}
	if it.DurationMs > 0 {
		m["duration"] = it.DurationMs
	}
	if it.ViewCount > 0 {
		m["viewCount"] = it.ViewCount
	}
	if it.ViewOffsetMs > 0 {
		m["viewOffset"] = it.ViewOffsetMs
	}
	if it.LastViewedAt > 0 {
		m["lastViewedAt"] = it.LastViewedAt
	}
	switch it.Type {
	case "episode":
		m["grandparentRatingKey"], m["parentIndex"], m["index"] = it.Show, it.Season, it.Episode
	case "show":
		if it.Folder != "" && full {
			m["Location"] = []map[string]any{{"path": it.Folder}}
		}
	}
	if it.File != "" {
		m["Media"] = []map[string]any{{"id": 1, "duration": it.DurationMs, "Part": []map[string]any{{"id": 1, "file": it.File, "size": it.Size}}}}
	}
	genres := it.Genres
	if !full && len(genres) > 1 {
		genres = genres[:1]
	}
	if len(genres) > 0 {
		g := []map[string]any{}
		for _, x := range genres {
			g = append(g, map[string]any{"tag": x})
		}
		m["Genre"] = g
	}
	if len(it.Locked) > 0 && full {
		f := []map[string]any{}
		for _, name := range it.Locked {
			f = append(f, map[string]any{"locked": true, "name": name})
		}
		m["Field"] = f
	}
	return m
}

// PlexTV starts a fake plex.tv: the share list of this server, in XML as
// plex.tv sends it, to the owner's token only.
func (s *Server) PlexTV(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Method+" plex.tv"+r.URL.Path)
		s.mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("plextest: %s plex.tv%s: a migration must never write to plex.tv", r.Method, r.URL.Path)
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("X-Plex-Token") != s.Token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/servers/9f8e7d6c5b4a/shared_servers" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<MediaContainer friendlyName="myPlex" identifier="com.plexapp.plugins.myplex" machineIdentifier="9f8e7d6c5b4a" size="` + strconv.Itoa(len(s.Friends)) + `">` + "\n")
		for id, tok := range s.Friends {
			name := ""
			for _, a := range s.Accounts {
				if a.ID == id {
					name = a.Name
				}
			}
			fmt.Fprintf(&b, `  <SharedServer id="%d" username="%s" email="%s@example.test" userID="%d" accessToken="%s" name="Salon" acceptedAt="1700000000" invitedAt="1699990000" allowSync="0" allowCameraUpload="0" allowChannels="0" owned="0">`+"\n"+`    <Section id="1" key="1" title="Films" type="movie" shared="1"/>`+"\n"+`  </SharedServer>`+"\n", id, name, name, id, tok)
		}
		b.WriteString(`</MediaContainer>`)
		_, _ = w.Write([]byte(b.String()))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
