package main

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
)

// The radio of a song (ADR 0057): what YouTube Music plays after it, music
// only, for the server's music queue when a list runs out.

const radioMax = 50 // a page of YouTube's radio

var reVideo = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// reMix: a Mix id, without VL.
var reMix = regexp.MustCompile(`^RD[A-Za-z0-9_-]{2,80}$`)

// radioOf answers ytmusic.radio. A refusal or a search that finds nothing
// gives an empty radio: the server falls back on its library.
func (c *Client) radioOf(ctx context.Context, in ytmusicwire.RadioRequest) (ytmusicwire.Radio, error) {
	video := in.Video
	if video != "" && !reVideo.MatchString(video) {
		return ytmusicwire.Radio{}, errBadLink
	}
	if len(in.Artist) > 200 || len(in.Title) > 200 || in.Seconds < 0 {
		return ytmusicwire.Radio{}, errBadLink
	}
	if video == "" {
		if video = c.findSong(ctx, in.Artist, in.Title, in.Seconds); video == "" {
			return ytmusicwire.Radio{Items: []Item{}}, nil
		}
	}
	var items []Item
	var err error
	if in.Mix != "" {
		if !reMix.MatchString(in.Mix) || !ytmusicwire.IsMix(in.Mix) || video == "" {
			return ytmusicwire.Radio{}, errBadLink
		}
		items, err = c.mixAfter(ctx, in.Mix, video)
	} else {
		items, err = c.radio(ctx, video) // without video itself
	}
	if err != nil {
		return ytmusicwire.Radio{Video: video, Items: []Item{}}, nil
	}
	items = c.onlyMusic(ctx, items)
	for i := range items {
		if items[i].Album == "" { // a video: its song's name
			items[i].Title = videoTitle(items[i].Title, videoArtist(items[i].Artist))
		}
	}
	if len(items) > radioMax {
		items = items[:radioMax]
	}
	if items == nil {
		items = []Item{}
	}
	return ytmusicwire.Radio{Video: video, Items: items}, nil
}

// findSong looks a song up on YouTube Music by artist and title: the first
// song whose artist and name match (case, accents and what is in brackets
// aside), within 5 s of length when it is known. "" without one.
func (c *Client) findSong(ctx context.Context, artist, title string, secs int) string {
	if strings.TrimSpace(artist) == "" || strings.TrimSpace(title) == "" {
		return ""
	}
	v, err := c.music(ctx, "search", map[string]any{"query": artist + " " + title, "params": songsFilter()})
	if err != nil {
		return ""
	}
	wantArtist, wantTitle := fold(artist), fold(brackets.ReplaceAllString(title, ""))
	for _, s := range all(v, "musicShelfRenderer") {
		items, _ := at(s, "contents").([]any)
		for _, x := range items {
			it, ok := listItem(at(x, "musicResponsiveListItemRenderer"))
			if !ok || it.Kind != ytmusicwire.KindTrack || !reVideo.MatchString(it.ID) {
				continue
			}
			if fold(brackets.ReplaceAllString(it.Title, "")) != wantTitle || !sameArtist(it.Artist, wantArtist) {
				continue
			}
			if secs > 0 && it.Seconds > 0 && abs(it.Seconds-secs) > 5 {
				continue
			}
			return it.ID
		}
		break
	}
	return ""
}

var reArtists = regexp.MustCompile(`(?i)\s*(?:,|&| et | and | x | feat\.? | ft\.? )\s*`)

// sameArtist: the artist line names the one wanted, alone or among others
// (« Georgio & BEN plg »).
func sameArtist(line, want string) bool {
	if want == "" {
		return false
	}
	if fold(line) == want {
		return true
	}
	for _, part := range reArtists.Split(line, -1) {
		if fold(part) == want {
			return true
		}
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// songsFilter is the search's "songs" filter.
func songsFilter() string {
	for _, f := range searchFilters {
		if f.id == "songs" {
			return f.params
		}
	}
	return searchFilters[0].params
}

/* ---------- Playlists the account made ---------- */

// A playlist the account made shows its views on its tile (« Playlist •
// 121 vues • 26 titres »); one it saved from someone shows its author there
// instead. The liked songs (VLLM) are the account's too.
var reOwnTile = regexp.MustCompile(`(?i)^playlist\s*•\s*[\d\s.,]+\s*(k|m|md|mio)?\s*(vues?|views?)\b`)

// owned remembers, for a while, which playlists each account made: by the
// key of the account the calls are made as (whoOf).
var owned = struct {
	sync.Mutex
	of map[string]*ownedLists
}{}

type ownedLists struct {
	at     time.Time
	ids    map[string]bool
	titles map[string]string // every playlist of the account's list, by id
}

// ownedList tells whether the account made playlist id (never without one:
// the caller asks only when ctx's calls are made as an account). In doubt,
// false: the playlist is then followed by the radio, which costs little.
// title is the playlist's name as the account's list gives it: its own
// page on the TV client does not always say it. "" when unknown.
func (c *Client) ownedList(ctx context.Context, id string) (mine bool, title string) {
	t := whoOf(ctx)
	if t == nil {
		return false, ""
	}
	owned.Lock()
	o := owned.of[t.key]
	fresh := o != nil && time.Since(o.at) < 10*time.Minute
	owned.Unlock()
	if !fresh {
		if _, lists, err := c.tvList(ctx, "FEmusic_liked_playlists", 100); err == nil {
			ids, titles := map[string]bool{}, map[string]string{}
			for _, l := range lists {
				if l.Kind != ytmusicwire.KindPlaylist {
					continue
				}
				titles[l.ID] = l.Title
				if l.ID == "VLLM" || reOwnTile.MatchString(l.Subtitle) {
					ids[l.ID] = true
				}
			}
			owned.Lock()
			if owned.of == nil {
				owned.of = map[string]*ownedLists{}
			}
			o = &ownedLists{at: time.Now(), ids: ids, titles: titles}
			owned.of[t.key] = o
			owned.Unlock()
		}
	}
	if o == nil {
		return id == "VLLM", ""
	}
	return id == "VLLM" || o.ids[id], o.titles[id]
}
