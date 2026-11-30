package main

// What YouTube Music says of albums, playlists and searches (WEB_REMIX client).

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Track is one song, with what its tags will say.
type Track struct {
	VideoID  string
	Title    string
	Artist   string
	Album    string
	Number   int
	Duration string
}

// Album is a release: an album, an EP or a single.
type Album struct {
	BrowseID string
	Title    string
	Artist   string
	Kind     string // Album, EP, Single
	Year     string
	Cover    string
	Tracks   []Track
}

// Result is one line of a search.
type Result struct {
	BrowseID, VideoID string
	Columns           []string
}

func (c *Client) music(ep string, body map[string]any) (any, error) {
	raw, err := c.api("music.youtube.com", ep, musicName, musicNumber, musicVersion, webUA, "", body)
	if err != nil {
		return nil, err
	}
	var v any
	return v, json.Unmarshal(raw, &v)
}

// at walks a decoded JSON value: string keys for objects, ints for arrays.
func at(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k < 0 {
				k += len(a)
			}
			if k < 0 || k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

func str(v any, path ...any) string { s, _ := at(v, path...).(string); return s }

// runs joins a text's runs.
func runs(v any) string {
	var b strings.Builder
	a, _ := at(v, "runs").([]any)
	for _, r := range a {
		b.WriteString(str(r, "text"))
	}
	return b.String()
}

// all finds every value under key, depth first.
func all(v any, key string) []any {
	var out []any
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				if k == key {
					out = append(out, x)
				}
				walk(x)
			}
		case []any:
			for _, x := range t {
				walk(x)
			}
		}
	}
	walk(v)
	return out
}

var reYear = regexp.MustCompile(`\b(19|20)\d{2}\b`)

func columns(item any) []string {
	var cols []string
	a, _ := at(item, "flexColumns").([]any)
	for _, c := range a {
		cols = append(cols, runs(at(c, "musicResponsiveListItemFlexColumnRenderer", "text")))
	}
	return cols
}

// AlbumOf reads an album page (MPREb_…).
func (c *Client) AlbumOf(browseID string) (Album, error) {
	v, err := c.music("browse", map[string]any{"browseId": browseID})
	if err != nil {
		return Album{}, err
	}
	hs := all(v, "musicResponsiveHeaderRenderer")
	if len(hs) == 0 {
		return Album{}, errors.New("not an album page")
	}
	h := hs[0]
	a := Album{BrowseID: browseID, Title: runs(at(h, "title")), Artist: runs(at(h, "straplineTextOne"))}
	sub := runs(at(h, "subtitle"))
	a.Kind, _, _ = strings.Cut(sub, " • ")
	a.Year = reYear.FindString(sub)
	if a.Cover = str(at(h, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails", -1), "url"); a.Cover != "" {
		// The picture comes in any size: ask for 1200 px.
		a.Cover = regexp.MustCompile(`=w\d+-h\d+.*$`).ReplaceAllString(a.Cover, "=w1200-h1200-l90-rj")
	}
	for _, it := range all(v, "musicResponsiveListItemRenderer") {
		id := str(it, "playlistItemData", "videoId")
		if id == "" {
			continue // a track not playable here
		}
		cols := columns(it)
		t := Track{VideoID: id, Album: a.Title, Artist: a.Artist}
		if len(cols) > 0 {
			t.Title = cols[0]
		}
		if len(cols) > 1 && cols[1] != "" {
			t.Artist = cols[1] // a guest, on a compilation
		}
		t.Number, _ = strconv.Atoi(runs(at(it, "index")))
		t.Duration = runs(at(it, "fixedColumns", 0, "musicResponsiveListItemFixedColumnRenderer", "text"))
		a.Tracks = append(a.Tracks, t)
	}
	return a, nil
}

// Search lists songs (kind "songs") or albums (kind "albums").
func (c *Client) Search(query, kind string) ([]Result, error) {
	params := map[string]string{
		"songs":  "EgWKAQIIAWoMEA4QChADEAQQCRAF",
		"albums": "EgWKAQIYAWoMEA4QChADEAQQCRAF",
	}[kind]
	v, err := c.music("search", map[string]any{"query": query, "params": params})
	if err != nil {
		return nil, err
	}
	var out []Result
	for _, it := range all(v, "musicResponsiveListItemRenderer") {
		r := Result{
			BrowseID: str(it, "navigationEndpoint", "browseEndpoint", "browseId"),
			VideoID:  str(it, "playlistItemData", "videoId"),
			Columns:  columns(it),
		}
		if r.BrowseID != "" || r.VideoID != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

// PlaylistOf reads a whole playlist (PL…, OLAK5uy_…), page after page, up to max tracks.
func (c *Client) PlaylistOf(id string, max int) (string, []Track, error) {
	v, err := c.music("browse", map[string]any{"browseId": "VL" + id})
	if err != nil {
		return "", nil, err
	}
	title := ""
	if hs := all(v, "musicResponsiveHeaderRenderer"); len(hs) > 0 {
		title = runs(at(hs[0], "title"))
	}
	shelves := all(v, "musicPlaylistShelfRenderer")
	if len(shelves) == 0 {
		return title, nil, errors.New("no track list on the playlist page")
	}
	// Only the playlist's own shelf: the page also suggests other songs.
	items, _ := at(shelves[0], "contents").([]any)
	var tracks []Track
	seen := map[string]bool{}
	for pages := 1; ; pages++ {
		token := ""
		for _, x := range items {
			if t := str(x, "continuationItemRenderer", "continuationEndpoint", "continuationCommand", "token"); t != "" {
				token = t
				continue
			}
			it := at(x, "musicResponsiveListItemRenderer")
			id := str(it, "playlistItemData", "videoId")
			if id == "" || seen[id] {
				continue // not playable here, or twice in the list
			}
			seen[id] = true
			cols := columns(it)
			t := Track{VideoID: id}
			if len(cols) > 0 {
				t.Title = cols[0]
			}
			if len(cols) > 1 {
				t.Artist = cols[1]
			}
			if len(cols) > 2 {
				t.Album = cols[2]
			}
			t.Duration = runs(at(it, "fixedColumns", 0, "musicResponsiveListItemFixedColumnRenderer", "text"))
			tracks = append(tracks, t)
		}
		if token == "" || len(tracks) >= max || pages >= 200 {
			break
		}
		next, err := c.music("browse", map[string]any{"continuation": token})
		if err != nil {
			return title, tracks, err
		}
		items = nil
		for _, a := range all(next, "continuationItems") {
			more, _ := a.([]any)
			items = append(items, more...)
		}
	}
	if len(tracks) > max {
		tracks = tracks[:max]
	}
	return title, tracks, nil
}
