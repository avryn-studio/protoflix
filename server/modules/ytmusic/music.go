package main

// What YouTube Music says of albums, playlists and tracks (WEB_REMIX client),
// read without an account.

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Track is one song, with what its tags will say.
type Track struct {
	VideoID     string
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	AlbumID     string // MPREb_…, when YouTube Music knows the track's album
	Number      int
	Year        string
	Seconds     int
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

func (c *Client) music(ctx context.Context, ep string, body map[string]any) (any, error) {
	raw, err := c.api(ctx, "music.youtube.com", ep, musicName, musicNumber, musicVersion, webUA, "", body)
	if err != nil {
		return nil, err
	}
	var v any
	return v, json.Unmarshal(raw, &v)
}

// at walks a decoded JSON value: string keys for objects, ints for arrays
// (negative from the end).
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

// all finds every value under key, depth first. Objects are walked in no set
// order: use it only where one kind of value is looked for.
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

var (
	reYear  = regexp.MustCompile(`\b(1[89]|20)\d{2}\b`)
	reSize  = regexp.MustCompile(`=w\d+-h\d+.*$`)
	reClock = regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{2})$`)
)

func columns(item any) []string {
	var cols []string
	a, _ := at(item, "flexColumns").([]any)
	for _, c := range a {
		cols = append(cols, runs(at(c, "musicResponsiveListItemFlexColumnRenderer", "text")))
	}
	return cols
}

// seconds reads "4:28" or "1:02:03".
func seconds(clock string) int {
	m := reClock.FindStringSubmatch(strings.TrimSpace(clock))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mn, _ := strconv.Atoi(m[2])
	s, _ := strconv.Atoi(m[3])
	return h*3600 + mn*60 + s
}

func duration(item any) int {
	return seconds(runs(at(item, "fixedColumns", 0, "musicResponsiveListItemFixedColumnRenderer", "text")))
}

// shelf is the list of a page's own tracks: the page also suggests others.
func shelf(v any, kind string) []any {
	s := all(v, kind)
	if len(s) == 0 {
		return nil
	}
	items, _ := at(s[0], "contents").([]any)
	return items
}

// albumOf reads an album page (MPREb_…).
func (c *Client) albumOf(ctx context.Context, browseID string) (Album, error) {
	v, err := c.music(ctx, "browse", map[string]any{"browseId": browseID})
	if err != nil {
		return Album{}, err
	}
	hs := all(v, "musicResponsiveHeaderRenderer")
	if len(hs) == 0 {
		return Album{}, &errRefused{"cette page YouTube Music n'est pas un album"}
	}
	h := hs[0]
	a := Album{BrowseID: browseID, Title: runs(at(h, "title")), Artist: runs(at(h, "straplineTextOne"))}
	sub := runs(at(h, "subtitle"))
	a.Kind, _, _ = strings.Cut(sub, " • ")
	a.Year = reYear.FindString(sub)
	if a.Cover = str(at(h, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails", -1), "url"); a.Cover != "" {
		a.Cover = reSize.ReplaceAllString(a.Cover, "=w1200-h1200-l90-rj") // any size is served
	}
	for _, x := range shelf(v, "musicShelfRenderer") {
		it := at(x, "musicResponsiveListItemRenderer")
		id := str(it, "playlistItemData", "videoId")
		if id == "" {
			continue // not playable here
		}
		cols := columns(it)
		t := Track{VideoID: id, Album: a.Title, AlbumArtist: a.Artist, Artist: a.Artist, AlbumID: browseID, Year: a.Year, Seconds: duration(it)}
		if len(cols) > 0 {
			t.Title = cols[0]
		}
		if len(cols) > 1 && cols[1] != "" {
			t.Artist = cols[1] // a guest, on a compilation
		}
		t.Number, _ = strconv.Atoi(runs(at(it, "index")))
		a.Tracks = append(a.Tracks, t)
	}
	return a, nil
}

// playlistOf reads a playlist (PL…, OLAK5uy_…, RD…), page after page, up to max tracks.
func (c *Client) playlistOf(ctx context.Context, id string, max int) (string, []Track, error) {
	v, err := c.music(ctx, "browse", map[string]any{"browseId": "VL" + id})
	if err != nil {
		return "", nil, err
	}
	title := ""
	if hs := all(v, "musicResponsiveHeaderRenderer"); len(hs) > 0 {
		title = runs(at(hs[0], "title"))
	}
	items := shelf(v, "musicPlaylistShelfRenderer")
	if items == nil {
		return "", nil, &errRefused{"playlist introuvable, ou privée"}
	}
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
			t := Track{VideoID: id, Seconds: duration(it)}
			if len(cols) > 0 {
				t.Title = cols[0]
			}
			if len(cols) > 1 {
				t.Artist = cols[1]
			}
			if len(cols) > 2 {
				t.Album = cols[2]
			}
			tracks = append(tracks, t)
		}
		if token == "" || len(tracks) >= max || pages >= 200 {
			break
		}
		next, err := c.music(ctx, "browse", map[string]any{"continuation": token})
		if err != nil {
			return title, tracks, err
		}
		items = nil
		for _, a := range all(next, "continuationItems") {
			more, _ := a.([]any)
			items = append(items, more...)
		}
	}
	return title, tracks[:min(len(tracks), max)], nil
}

// trackOf says what YouTube Music knows of one track: its artist, and its
// album when it is a song of one. A video has its channel for artist.
func (c *Client) trackOf(ctx context.Context, videoID string) (Track, error) {
	v, err := c.music(ctx, "next", map[string]any{"videoId": videoID, "isAudioOnly": true})
	if err != nil {
		return Track{}, err
	}
	for _, p := range all(v, "playlistPanelVideoRenderer") {
		if str(p, "videoId") != videoID {
			continue
		}
		t := Track{VideoID: videoID, Title: runs(at(p, "title")), Seconds: seconds(runs(at(p, "lengthText")))}
		parts, _ := at(p, "longBylineText", "runs").([]any)
		for _, r := range parts {
			text := str(r, "text")
			page := str(r, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType")
			switch {
			case page == "MUSIC_PAGE_TYPE_ALBUM":
				t.Album, t.AlbumID = text, str(r, "navigationEndpoint", "browseEndpoint", "browseId")
			case (page == "MUSIC_PAGE_TYPE_ARTIST" || page == "MUSIC_PAGE_TYPE_USER_CHANNEL") && t.Artist == "":
				t.Artist = text
			case reYear.MatchString(text) && len(strings.TrimSpace(text)) == 4:
				t.Year = strings.TrimSpace(text)
			}
		}
		return t, nil
	}
	return Track{}, errors.New("YouTube Music ne dit rien de ce titre")
}
