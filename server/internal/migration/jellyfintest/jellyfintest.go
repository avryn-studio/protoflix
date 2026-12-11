// Package jellyfintest is a fake Jellyfin server for tests: the few
// read-only routes a migration uses, answered the way Jellyfin 10.10/10.11
// answers them (ADR 0031), from data the test gives. It fails the test on
// any request that is not a GET, or that lacks the API key. With Emby set it
// answers as an Emby 4.x does, for the few places where the two differ.
package jellyfintest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Item is a film, a series or an episode, in Jellyfin's own field names.
type Item struct {
	ID                string            `json:"Id"`
	Name              string            `json:"Name"`
	Type              string            `json:"Type"` // Movie, Series, Episode
	Path              string            `json:"Path,omitempty"`
	ProductionYear    int               `json:"ProductionYear,omitempty"`
	ProviderIDs       map[string]string `json:"ProviderIds,omitempty"`
	SeriesID          string            `json:"SeriesId,omitempty"`
	ParentIndexNumber *int              `json:"ParentIndexNumber,omitempty"`
	IndexNumber       *int              `json:"IndexNumber,omitempty"`
	RunTimeTicks      int64             `json:"RunTimeTicks,omitempty"`
	// What the administrator locked (with Fields=Settings), and the values.
	Overview     string   `json:"Overview,omitempty"`
	Genres       []string `json:"Genres,omitempty"`
	LockData     bool     `json:"LockData,omitempty"`
	LockedFields []string `json:"LockedFields,omitempty"`
}

// UserData is one user's state on one item.
type UserData struct {
	Played                bool   `json:"Played"`
	PlaybackPositionTicks int64  `json:"PlaybackPositionTicks"`
	PlayCount             int    `json:"PlayCount"`
	IsFavorite            bool   `json:"IsFavorite"`
	LastPlayedDate        string `json:"LastPlayedDate,omitempty"`
}

// User is a Jellyfin user.
type User struct {
	ID    string
	Name  string
	Admin bool
	// Data is keyed by item ID.
	Data map[string]UserData
}

// Folder is a library (a « virtual folder »).
type Folder struct {
	Name           string   `json:"Name"`
	Locations      []string `json:"Locations"`
	CollectionType string   `json:"CollectionType"`
	ItemID         string   `json:"ItemId"`
}

// Server is the fake's data.
type Server struct {
	Key     string
	Name    string
	Version string
	Users   []User
	Folders []Folder
	Items   []Item
	// PageCap, when set, answers fewer items than asked, to make the reader page.
	PageCap int
	// Emby answers as Emby: the key in X-Emby-Token, no ProductName.
	Emby bool

	mu       sync.Mutex
	requests []string
}

// Requests returns the paths asked so far.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// AnswerAs turns a started fake into an Emby or a Jellyfin of that version.
func (s *Server) AnswerAs(emby bool, version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Emby, s.Version = emby, version
}

// Start serves the fake until the test ends.
func (s *Server) Start(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Method+" "+r.URL.Path)
		emby, version := s.Emby, s.Version
		s.mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("jellyfintest: %s %s: a migration must never change its source", r.Method, r.URL.Path)
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/System/Info/Public" {
			// Public on both, no key. Jellyfin 12.2's answer (the Pixel's,
			// 2026-11-29); Emby 4.x has no ProductName (dev.emby.media).
			if emby {
				write(w, map[string]any{"LocalAddress": "http://192.168.1.20:8096", "LocalAddresses": []string{}, "RemoteAddresses": []string{},
					"ServerName": s.Name, "Version": version, "Id": "f0e1d2c3"})
			} else {
				write(w, map[string]any{"LocalAddress": "http://192.168.1.20:8096", "ServerName": s.Name, "Version": version,
					"ProductName": "Jellyfin Server", "OperatingSystem": "", "Id": "f0e1d2c3", "StartupWizardCompleted": true})
			}
			return
		}
		signed := strings.Contains(r.Header.Get("Authorization"), `Token="`+s.Key+`"`)
		if emby {
			signed = r.Header.Get("X-Emby-Token") == s.Key
		}
		if !signed {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/System/Info":
			write(w, map[string]any{"Id": "f0e1d2c3", "ServerName": s.Name, "Version": version, "ProductName": "Jellyfin Server"})
		case "/Users":
			out := []map[string]any{}
			for _, u := range s.Users {
				out = append(out, map[string]any{"Id": u.ID, "Name": u.Name, "HasPassword": true,
					"Policy": map[string]any{"IsAdministrator": u.Admin, "IsDisabled": false, "EnableAllFolders": true,
						"EnabledFolders": []string{}, "EnableRemoteAccess": true}})
			}
			write(w, out)
		case "/Library/VirtualFolders":
			write(w, s.Folders)
		case "/Items":
			s.items(t, w, r, r.URL.Query().Get("userId"))
		default:
			// Emby takes a user's items under the user.
			if uid, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/Users/"), "/Items"); ok && emby && strings.HasPrefix(r.URL.Path, "/Users/") {
				s.items(t, w, r, uid)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func (s *Server) items(t *testing.T, w http.ResponseWriter, r *http.Request, uid string) {
	q := r.URL.Query()
	if q.Get("Recursive") != "true" {
		t.Errorf("jellyfintest: /Items without Recursive=true")
	}
	types := strings.Split(q.Get("IncludeItemTypes"), ",")
	var user *User
	if uid != "" {
		for i := range s.Users {
			if s.Users[i].ID == uid {
				user = &s.Users[i]
			}
		}
		if user == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
	}
	filter := q.Get("Filters")
	fields := q.Get("Fields")
	var all []map[string]any
	for _, it := range s.Items {
		if !slices.Contains(types, it.Type) {
			continue
		}
		b, _ := json.Marshal(it)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if !strings.Contains(fields, "Path") {
			delete(m, "Path") // Jellyfin leaves it out unless asked
		}
		if !strings.Contains(fields, "ProviderIds") {
			delete(m, "ProviderIds")
		}
		if user != nil {
			d := user.Data[it.ID]
			keep := true
			switch filter {
			case "IsPlayed":
				keep = d.Played
			case "IsResumable":
				keep = d.PlaybackPositionTicks > 0 && !d.Played
			case "IsFavorite":
				keep = d.IsFavorite
			case "":
			default:
				t.Errorf("jellyfintest: unexpected filter %q", filter)
			}
			if !keep {
				continue
			}
			m["UserData"] = d
		}
		all = append(all, m)
	}
	start, _ := strconv.Atoi(q.Get("StartIndex"))
	limit, _ := strconv.Atoi(q.Get("Limit"))
	if limit <= 0 {
		limit = len(all)
	}
	if s.PageCap > 0 {
		limit = min(limit, s.PageCap)
	}
	page := []map[string]any{}
	if start < len(all) {
		page = all[start:min(len(all), start+limit)]
	}
	write(w, map[string]any{"Items": page, "TotalRecordCount": len(all), "StartIndex": start})
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

// Int returns a pointer, for season and episode numbers.
func Int(n int) *int { return &n }
