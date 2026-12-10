package main

// The catalogue the music page shows (ADR 0051): a search, the page of an
// album, an artist or a playlist, and suggestions drawn from what the account
// listens to. YouTube Music's own pages give the search, the albums, the
// artists and their neighbours, without an account; the account's history,
// liked songs and playlists come through the TV client, the only one its
// sign-in opens.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"protoflix/server/internal/downloads/ytmusicwire"
)

type (
	Item  = ytmusicwire.Item
	Shelf = ytmusicwire.Shelf
)

// tvBrowseVersion: the TV client's pages answer the signed-in account only
// from version 7; the player still wants tvVersion.
const tvBrowseVersion = "7.20260707.10.00"

// Search filters, as YouTube Music's own chips send them.
var searchFilters = []struct{ id, title, params string }{
	{"songs", "Titres", "EgWKAQIIAWoSEAUQCRADEAQQChAOEBAQFRAR"},
	{"albums", "Albums", "EgWKAQIYAWoSEAUQCRADEAQQChAOEBAQFRAR"},
	{"artists", "Artistes", "EgWKAQIgAWoSEAUQCRADEAQQChAOEBAQFRAR"},
	{"playlists", "Playlists", "EgeKAQQoAEABahIQBRAJEAMQBBAKEA4QEBAVEBE%3D"},
}

var reID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

/* ---------- Reading YouTube Music's lists ---------- */

func thumb(v any) string {
	th, _ := v.([]any)
	if len(th) == 0 {
		return ""
	}
	return bigger(str(th[len(th)-1], "url"))
}

// bigger asks Google's image hosts for a size fit for a card.
func bigger(u string) string {
	if strings.HasPrefix(u, "//") { // YouTube's pages name some pictures without their scheme
		u = "https:" + u
	}
	if strings.Contains(u, "googleusercontent.com/") || strings.Contains(u, "ggpht.com/") {
		if i := strings.LastIndex(u, "="); i > 0 && reSize.MatchString(u[i:]) {
			return u[:i] + "=w544-h544-l90-rj"
		}
	}
	return u
}

func trackLink(id string) string { return "https://music.youtube.com/watch?v=" + id }
func albumLink(id string) string { return "https://music.youtube.com/browse/" + id }
func listLink(id string) string {
	return "https://music.youtube.com/playlist?list=" + strings.TrimPrefix(id, "VL")
}

// french says YouTube's counts in French: the module asks in English, to
// read its pages the same way everywhere.
var french = strings.NewReplacer(" monthly audience", " auditeurs par mois", " subscribers", " abonnés", " views", " vues", " plays", " écoutes",
	"Auto playlist", "Playlist automatique", " songs", " titres", " tracks", " titres")

// splitDots reads "Album • Nekfeu • 2016".
func splitDots(s string) []string {
	var out []string
	for _, p := range strings.Split(s, "•") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func pageType(v any) string {
	return str(v, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType")
}

// listItem reads a row of a list (search results, an artist's top songs).
func listItem(x any) (Item, bool) {
	cols := columns(x)
	if len(cols) == 0 {
		return Item{}, false
	}
	img := thumb(at(x, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails"))
	if vid := str(x, "playlistItemData", "videoId"); vid != "" {
		it := Item{Kind: ytmusicwire.KindTrack, ID: vid, Title: cols[0], Image: img, Link: trackLink(vid), Seconds: duration(x)}
		var rest []string
		for _, c := range cols[1:] {
			rest = append(rest, splitDots(c)...)
		}
		// "Song • Nekfeu • Feu • 3:31", or "Nekfeu • Feu • 3:31", or "Nekfeu" "Feu".
		for len(rest) > 0 && (rest[0] == "Song" || rest[0] == "Video") {
			rest = rest[1:]
		}
		for _, r := range rest {
			switch {
			case seconds(r) > 0:
				if it.Seconds == 0 {
					it.Seconds = seconds(r)
				}
			case strings.HasSuffix(r, "plays") || strings.HasSuffix(r, "views"):
			case it.Artist == "":
				it.Artist = r
			case it.Album == "":
				it.Album = r
			}
		}
		it.Subtitle = it.Artist
		return it, true
	}
	id := str(x, "navigationEndpoint", "browseEndpoint", "browseId")
	if id == "" {
		return Item{}, false
	}
	parts := []string{}
	if len(cols) > 1 {
		parts = splitDots(cols[1])
	}
	switch pt := pageType(x); {
	case pt == "MUSIC_PAGE_TYPE_ARTIST" || pt == "MUSIC_PAGE_TYPE_USER_CHANNEL":
		sub := ""
		if len(parts) > 1 {
			sub = parts[1]
		}
		return Item{Kind: ytmusicwire.KindArtist, ID: id, Title: cols[0], Subtitle: french.Replace(sub), Image: img}, true
	case pt == "MUSIC_PAGE_TYPE_ALBUM":
		it := Item{Kind: ytmusicwire.KindAlbum, ID: id, Title: cols[0], Image: img, Link: albumLink(id)}
		albumParts(&it, parts)
		return it, true
	case pt == "MUSIC_PAGE_TYPE_PLAYLIST":
		it := Item{Kind: ytmusicwire.KindPlaylist, ID: id, Title: cols[0], Image: img, Link: listLink(id)}
		if len(parts) > 0 {
			it.Subtitle = french.Replace(strings.Join(parts, " · "))
		}
		return it, true
	}
	return Item{}, false
}

// albumParts reads "Album • Nekfeu • 2016", "Single • 2026", "2023".
func albumParts(it *Item, parts []string) {
	var kind string
	for _, p := range parts {
		switch {
		case p == "Album" || p == "Single" || p == "EP":
			kind = p
		case reYear.MatchString(p) && len(p) == 4:
			it.Year = p
		case it.Artist == "":
			it.Artist = p
		}
	}
	if kind != "" {
		it.Release = strings.ToLower(kind)
	}
	var sub []string
	if kind != "" && kind != "Album" {
		sub = append(sub, kind)
	}
	if it.Artist != "" {
		sub = append(sub, it.Artist)
	}
	if it.Year != "" {
		sub = append(sub, it.Year)
	}
	it.Subtitle = strings.Join(sub, " · ")
}

// cardItem reads a card of a carousel (an artist's albums, similar artists).
func cardItem(x any) (Item, bool) {
	title := runs(at(x, "title"))
	img := thumb(at(x, "thumbnailRenderer", "musicThumbnailRenderer", "thumbnail", "thumbnails"))
	parts := splitDots(runs(at(x, "subtitle")))
	if vid := str(x, "navigationEndpoint", "watchEndpoint", "videoId"); vid != "" {
		it := Item{Kind: ytmusicwire.KindTrack, ID: vid, Title: title, Image: img, Link: trackLink(vid)}
		if len(parts) > 0 {
			it.Artist, it.Subtitle = parts[0], parts[0]
		}
		return it, true
	}
	if mix := str(x, "navigationEndpoint", "watchPlaylistEndpoint", "playlistId"); ytmusicwire.IsMix(mix) && title != "" {
		it := Item{Kind: ytmusicwire.KindPlaylist, ID: "VL" + mix, Title: title, Image: img, Link: listLink(mix)}
		if len(parts) > 0 {
			it.Subtitle = parts[len(parts)-1]
		}
		return it, true // a Mix: no page, the player lists it
	}
	id := str(x, "navigationEndpoint", "browseEndpoint", "browseId")
	if id == "" || title == "" {
		return Item{}, false
	}
	switch pt := pageType(x); {
	case pt == "MUSIC_PAGE_TYPE_ARTIST" || pt == "MUSIC_PAGE_TYPE_USER_CHANNEL":
		return Item{Kind: ytmusicwire.KindArtist, ID: id, Title: title, Image: img}, true
	case pt == "MUSIC_PAGE_TYPE_ALBUM":
		it := Item{Kind: ytmusicwire.KindAlbum, ID: id, Title: title, Image: img, Link: albumLink(id)}
		albumParts(&it, parts)
		return it, true
	case pt == "MUSIC_PAGE_TYPE_PLAYLIST":
		it := Item{Kind: ytmusicwire.KindPlaylist, ID: id, Title: title, Image: img, Link: listLink(id)}
		if len(parts) > 1 {
			it.Subtitle = parts[1]
		}
		return it, true
	}
	return Item{}, false
}

// carousels are a page's rows by title: an artist's "Albums", "Fans might also like".
func carousels(v any) []Shelf {
	var out []Shelf
	for _, s := range all(v, "musicCarouselShelfRenderer") {
		title := runs(at(s, "header", "musicCarouselShelfBasicHeaderRenderer", "title"))
		items, _ := at(s, "contents").([]any)
		sh := Shelf{ID: title, Title: title}
		for _, it := range items {
			if x := at(it, "musicTwoRowItemRenderer"); x != nil {
				if i, ok := cardItem(x); ok {
					sh.Items = append(sh.Items, i)
				}
			} else if x := at(it, "musicResponsiveListItemRenderer"); x != nil {
				if i, ok := listItem(x); ok {
					sh.Items = append(sh.Items, i)
				}
			}
		}
		if len(sh.Items) > 0 {
			out = append(out, sh)
		}
	}
	return out
}

/* ---------- Search and pages ---------- */

func (c *Client) search(ctx context.Context, q string) ([]Shelf, error) {
	q = strings.TrimSpace(q)
	if q == "" || len(q) > 200 {
		return nil, errors.New("recherche vide ou trop longue")
	}
	out := make([]Shelf, len(searchFilters))
	errs := make([]error, len(searchFilters))
	var wg sync.WaitGroup
	for i, f := range searchFilters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := c.music(ctx, "search", map[string]any{"query": q, "params": f.params})
			if err != nil {
				errs[i] = err
				return
			}
			sh := Shelf{ID: f.id, Title: f.title}
			for _, s := range all(v, "musicShelfRenderer") {
				items, _ := at(s, "contents").([]any)
				for _, it := range items {
					if i, ok := listItem(at(it, "musicResponsiveListItemRenderer")); ok {
						sh.Items = append(sh.Items, i)
					}
				}
				break
			}
			out[i] = sh
		}()
	}
	wg.Wait()
	var shelves []Shelf
	for i, s := range out {
		if errs[i] == nil && len(s.Items) > 0 {
			shelves = append(shelves, s)
		}
	}
	if len(shelves) == 0 && errs[0] != nil {
		return nil, errs[0]
	}
	return shelves, nil
}

// page is an album, an artist or a playlist. ctx's calls are made as the
// account whose playlists open (as), if any.
func (c *Client) page(ctx context.Context, id string) (ytmusicwire.Page, error) {
	if !reID.MatchString(id) {
		return ytmusicwire.Page{}, errBadLink
	}
	switch {
	case strings.HasPrefix(id, "MPREb_"):
		a, err := c.albumOf(ctx, id)
		if err != nil {
			return ytmusicwire.Page{}, err
		}
		p := ytmusicwire.Page{Item: Item{Kind: ytmusicwire.KindAlbum, ID: id, Title: a.Title, Artist: a.Artist, Year: a.Year, Image: a.Cover, Link: albumLink(id)}}
		albumParts(&p.Item, []string{a.Kind, a.Year})
		if p.Artist == "" {
			p.Artist = a.Artist
		}
		p.Subtitle = strings.Trim(strings.Join([]string{a.Artist, p.Subtitle}, " · "), " ·")
		for _, t := range a.Tracks {
			p.Tracks = append(p.Tracks, Item{Kind: ytmusicwire.KindTrack, ID: t.VideoID, Title: t.Title, Artist: t.Artist, Album: a.Title,
				Seconds: t.Seconds, Image: a.Cover, Link: trackLink(t.VideoID), Subtitle: t.Artist})
		}
		return p, nil
	case strings.HasPrefix(id, "UC"):
		return c.artist(ctx, id)
	case strings.HasPrefix(id, "VL") && ytmusicwire.IsMix(id):
		return c.mixPage(ctx, id)
	case strings.HasPrefix(id, "VL"):
		return c.playlist(ctx, id)
	}
	return ytmusicwire.Page{}, errBadLink
}

func (c *Client) artist(ctx context.Context, id string) (ytmusicwire.Page, error) {
	v, err := c.music(ctx, "browse", map[string]any{"browseId": id})
	if err != nil {
		return ytmusicwire.Page{}, err
	}
	hdr := at(v, "header", "musicImmersiveHeaderRenderer")
	if hdr == nil {
		hdr = at(v, "header", "musicVisualHeaderRenderer")
	}
	p := ytmusicwire.Page{Item: Item{Kind: ytmusicwire.KindArtist, ID: id, Title: runs(at(hdr, "title")),
		Image: thumb(at(hdr, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails"))}}
	p.Subtitle = french.Replace(runs(at(hdr, "monthlyListenerCount")))
	// Top songs, a list rather than a carousel.
	for _, s := range all(v, "musicShelfRenderer") {
		items, _ := at(s, "contents").([]any)
		for _, it := range items {
			if i, ok := listItem(at(it, "musicResponsiveListItemRenderer")); ok && i.Kind == ytmusicwire.KindTrack {
				if i.Artist == "" {
					i.Artist, i.Subtitle = p.Title, p.Title
				}
				p.Tracks = append(p.Tracks, i)
			}
		}
		break
	}
	for _, s := range carousels(v) {
		switch s.Title {
		case "Albums":
			s.ID, s.Title = "albums", "Albums"
		case "Singles & EPs", "Singles":
			s.ID, s.Title = "singles", "Singles et EP"
		case "Fans might also like":
			s.ID, s.Title = "similar", "Les fans aiment aussi"
		case "Featured on":
			s.ID, s.Title = "featured", "Présent dans"
		case "Playlists by " + p.Title:
			s.ID, s.Title = "playlists", "Ses playlists"
		default:
			continue // videos and live performances: not music to keep
		}
		for i := range s.Items {
			if s.Items[i].Kind == ytmusicwire.KindAlbum && s.Items[i].Artist == "" {
				s.Items[i].Artist = p.Title
				s.Items[i].Subtitle = strings.Trim(p.Title+" · "+s.Items[i].Subtitle, " ·")
			}
		}
		p.Shelves = append(p.Shelves, s)
	}
	if p.Title == "" {
		return p, &errRefused{"cet artiste n'existe pas sur YouTube Music"}
	}
	return p, nil
}

// playlist: the account's through the TV client (its own, its liked songs),
// the others through YouTube Music. Without an account (whoOf), only public ones.
func (c *Client) playlist(ctx context.Context, id string) (ytmusicwire.Page, error) {
	p := ytmusicwire.Page{Item: Item{Kind: ytmusicwire.KindPlaylist, ID: id, Link: listLink(id)}}
	if whoOf(ctx) != nil {
		mine, listed := c.ownedList(ctx, id)
		p.Owned = mine // plays alone, without the radio after it (ADR 0057)
		if title, items, err := c.tvList(ctx, id, 500); err == nil && len(items) > 0 {
			if title == "" {
				title = listed
			}
			items = c.onlyMusic(ctx, items) // the account's lists may hold any video
			p.Title, p.Tracks = title, items
			if id == "VLLM" {
				p.Title = "Titres aimés"
			}
			if len(items) > 0 {
				p.Image = items[0].Image
			}
			return p, nil
		}
	}
	title, tracks, err := c.playlistOf(ctx, strings.TrimPrefix(id, "VL"), maxTracks)
	if err != nil {
		return p, err
	}
	p.Title = title
	for _, t := range tracks {
		p.Tracks = append(p.Tracks, Item{Kind: ytmusicwire.KindTrack, ID: t.VideoID, Title: t.Title, Artist: t.Artist, Subtitle: t.Artist,
			Album: t.Album, Seconds: t.Seconds, Link: trackLink(t.VideoID), Image: "https://i.ytimg.com/vi/" + t.VideoID + "/hqdefault.jpg"})
	}
	if len(p.Tracks) > 0 {
		p.Image = p.Tracks[0].Image
	}
	return p, nil
}

/* ---------- The account, through the TV client ---------- */

func (c *Client) tvBrowse(ctx context.Context, body map[string]any) (any, error) {
	raw, err := c.api(ctx, "www.youtube.com", "browse", tvName, tvNumber, tvBrowseVersion, tvUA, "", body)
	if err != nil {
		return nil, err
	}
	var v any
	return v, json.Unmarshal(raw, &v)
}

func tvText(v any) string {
	if s := str(v, "simpleText"); s != "" {
		return s
	}
	return runs(v)
}

// tvTile reads a tile: a video (a track) or a playlist.
func tvTile(tile any) (Item, bool) {
	md := at(tile, "metadata", "tileMetadataRenderer")
	title := tvText(at(md, "title"))
	var lines []string
	ls, _ := at(md, "lines").([]any)
	for _, l := range ls {
		its, _ := at(l, "lineRenderer", "items").([]any)
		for _, it := range its {
			if s := strings.TrimSpace(tvText(at(it, "lineItemRenderer", "text"))); s != "" && s != "•" {
				lines = append(lines, s)
			}
		}
	}
	img := thumb(at(tile, "header", "tileHeaderRenderer", "thumbnail", "thumbnails"))
	if vid := str(tile, "onSelectCommand", "watchEndpoint", "videoId"); vid != "" && title != "" {
		it := Item{Kind: ytmusicwire.KindTrack, ID: vid, Title: title, Image: img, Link: trackLink(vid)}
		if len(lines) > 0 {
			it.Artist, it.Subtitle = lines[0], lines[0]
			// A video's name says more than its song's: « The Big Push -
			// Wade in the water (Official Video) » is « Wade in the water ».
			it.Title = videoTitle(title, videoArtist(lines[0]))
		}
		if len(lines) > 1 && strings.HasPrefix(lines[1], "Song") {
			it.Album = "" // a song of YouTube Music, not a video
		}
		return it, true
	}
	if mix := str(tile, "onSelectCommand", "watchPlaylistEndpoint", "playlistId"); ytmusicwire.IsMix(mix) && title != "" {
		it := Item{Kind: ytmusicwire.KindPlaylist, ID: "VL" + mix, Title: title, Image: img, Link: listLink(mix)}
		if len(lines) > 0 {
			it.Subtitle = french.Replace(lines[len(lines)-1])
		}
		return it, true
	}
	if id := str(tile, "onSelectCommand", "browseEndpoint", "browseId"); strings.HasPrefix(id, "VL") && title != "" {
		it := Item{Kind: ytmusicwire.KindPlaylist, ID: id, Title: title, Image: img, Link: listLink(id)}
		if id == "VLLM" {
			it.Title = "Titres aimés"
		}
		if len(lines) > 0 {
			it.Subtitle = french.Replace(lines[len(lines)-1])
		}
		return it, true
	}
	return Item{}, false
}

func continuation(v any) string {
	for _, k := range []string{"nextContinuationData", "continuationCommand"} {
		for _, x := range all(v, k) {
			if t := str(x, "continuation"); t != "" {
				return t
			}
			if t := str(x, "token"); t != "" {
				return t
			}
		}
	}
	return ""
}

// tvList reads one of the account's pages (VLLM, FEhistory, a playlist), up
// to max items, following its continuations.
func (c *Client) tvList(ctx context.Context, browseID string, max int) (string, []Item, error) {
	v, err := c.tvBrowse(ctx, map[string]any{"browseId": browseID})
	if err != nil {
		return "", nil, err
	}
	title := tvText(at(all(v, "overlayPanelHeaderRenderer"), 0, "title"))
	var out []Item
	seen := map[string]bool{}
	for page := 0; page < 40 && len(out) < max; page++ {
		for _, tile := range all(v, "tileRenderer") {
			if it, ok := tvTile(tile); ok && !seen[it.ID] {
				seen[it.ID] = true
				out = append(out, it)
			}
		}
		next := continuation(v)
		if next == "" {
			break
		}
		if v, err = c.tvBrowse(ctx, map[string]any{"continuation": next}); err != nil {
			break
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return title, out, nil
}

/* ---------- Suggestions ---------- */

var unaccent = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "å", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ñ", "n", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ÿ", "y", "ý", "y")

// fold compares names: no case, no accents, no punctuation.
func fold(s string) string {
	var b strings.Builder
	for _, r := range unaccent.Replace(strings.ToLower(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// findArtist finds an artist of YouTube Music by name: the first result,
// when its name is the one asked. A channel that is no artist finds nothing.
func (c *Client) findArtist(ctx context.Context, name string) (Item, bool) {
	v, err := c.music(ctx, "search", map[string]any{"query": name, "params": searchFilters[2].params})
	if err != nil {
		return Item{}, false
	}
	for _, s := range all(v, "musicShelfRenderer") {
		items, _ := at(s, "contents").([]any)
		for i, it := range items {
			if i > 2 {
				break
			}
			if a, ok := listItem(at(it, "musicResponsiveListItemRenderer")); ok && a.Kind == ytmusicwire.KindArtist && fold(a.Title) == fold(name) {
				return a, true
			}
		}
		break
	}
	return Item{}, false
}

// radio is YouTube Music's radio of a track: what plays after it.
func (c *Client) radio(ctx context.Context, videoID string) ([]Item, error) {
	v, err := c.music(ctx, "next", map[string]any{"videoId": videoID, "playlistId": "RDAMVM" + videoID, "isAudioOnly": true})
	if err != nil {
		return nil, err
	}
	return panelItems(v, videoID), nil
}

// mixAfter is what a Mix plays after videoID: YouTube answers the Mix's
// window around that song; only what comes after it is kept, so that the Mix
// goes on in its own order.
func (c *Client) mixAfter(ctx context.Context, mix, videoID string) ([]Item, error) {
	v, err := c.music(ctx, "next", map[string]any{"videoId": videoID, "playlistId": mix, "isAudioOnly": true})
	if err != nil {
		return nil, err
	}
	all := panelItems(v, "")
	for i, it := range all {
		if it.ID == videoID {
			return all[i+1:], nil
		}
	}
	return panelItems(v, videoID), nil
}

// mixPage opens a Mix as a playlist page: its first window of songs. A Mix
// has no page to browse; the player's panel lists it.
func (c *Client) mixPage(ctx context.Context, id string) (ytmusicwire.Page, error) {
	mix := strings.TrimPrefix(id, "VL")
	body := map[string]any{"playlistId": mix, "isAudioOnly": true}
	if v := strings.TrimPrefix(mix, "RDAMVM"); v != mix && reVideo.MatchString(v) {
		body["videoId"] = v
	}
	v, err := c.music(ctx, "next", body)
	if err != nil {
		return ytmusicwire.Page{}, err
	}
	p := ytmusicwire.Page{Item: Item{Kind: ytmusicwire.KindPlaylist, ID: id, Link: listLink(id)}}
	if ps := all(v, "playlistPanelRenderer"); len(ps) > 0 {
		if p.Title = str(ps[0], "title"); p.Title == "" {
			p.Title = runs(at(ps[0], "title"))
		}
	}
	p.Tracks = c.onlyMusic(ctx, panelItems(v, ""))
	if len(p.Tracks) == 0 {
		return p, &errRefused{"Mix introuvable"}
	}
	if p.Title == "" { // YouTube names a Mix after its first song
		p.Title = "Mix : " + p.Tracks[0].Title
	}
	p.Image = p.Tracks[0].Image
	return p, nil
}

// panelItems reads the songs of a player's panel, without skip.
func panelItems(v any, skip string) []Item {
	var out []Item
	seen := map[string]bool{}
	for _, x := range all(v, "playlistPanelVideoRenderer") {
		vid := str(x, "videoId")
		if vid == "" || vid == skip || seen[vid] {
			continue
		}
		seen[vid] = true
		it := Item{Kind: ytmusicwire.KindTrack, ID: vid, Title: runs(at(x, "title")), Link: trackLink(vid),
			Image: thumb(at(x, "thumbnail", "thumbnails")), Seconds: seconds(runs(at(x, "lengthText")))}
		if by := splitDots(runs(at(x, "longBylineText"))); len(by) > 0 {
			it.Artist, it.Subtitle = by[0], by[0]
			if len(by) > 1 && !strings.HasSuffix(by[1], "views") {
				it.Album = by[1]
			}
		}
		out = append(out, it)
	}
	return out
}

type seed struct {
	name   string
	score  float64
	tracks []string // the account's tracks by this artist, most played first
}

// homeCache keeps the last home drawn for each account of the server, since
// each is drawn from what that account plays here, and from the YouTube
// account only for its administrators: drawing one costs some twenty calls
// to YouTube, over ten seconds on a small server. A home is served at once,
// even old; a new one is drawn behind it when it is older than homeLife, or
// when the artists played here are others (ADR 0051).
type homeCache struct {
	mu      sync.Mutex
	entries map[string]*homeEntry
}

type homeEntry struct {
	at      time.Time
	artists string // the artists it was drawn from, sorted
	value   ytmusicwire.Home
	drawing bool
}

const (
	homeLife = 30 * time.Minute
	// homeSettle: a home drawn this recently is not drawn again for other
	// artists: a few songs played here change little.
	homeSettle = 5 * time.Minute
	// homeDraw bounds a drawing done behind a home already served.
	homeDraw = 2 * time.Minute
	// homeKept bounds the homes kept: the oldest goes first.
	homeKept = 64
	// homeSeed is the YouTube account's own home, drawn when the module
	// starts, from nothing played here: an administrator's first visit is
	// served it while theirs is drawn. It holds nothing of any account here.
	homeSeed = "seed"
)

// homeKey is whose home it is: the kind of visitor, and the account, opaque.
// A server before 1.0.8 of the module names no account: the home is then
// told apart by what it is drawn from, so that nothing passes from one
// account to another.
func homeKey(in ytmusicwire.HomeRequest, kind string) string {
	who := in.Viewer
	if who == "" {
		h := sha256.New()
		for _, a := range in.Artists {
			h.Write([]byte(a + "\x00"))
		}
		h.Write([]byte{1})
		for _, v := range in.Have {
			h.Write([]byte(v + "\x00"))
		}
		who = "drawn-" + hex.EncodeToString(h.Sum(nil)[:12])
	}
	return kind + "\x00" + who
}

// home answers ytmusic.home for the account t (engine.whose; nil: none):
// from the cache when it can, drawn when it must (none yet, or asked fresh).
func (c *Client) home(ctx context.Context, in ytmusicwire.HomeRequest, cache *homeCache, t *tvAccount) (ytmusicwire.Home, error) {
	signed := t != nil // nobody else sees anything of an account
	kind := "anonymous"
	switch {
	case t != nil && t.listener:
		kind = "own" // the listener's own account (ADR 0059)
	case signed:
		kind = "account"
	case in.Guest:
		kind = "guest"
	}
	key := homeKey(in, kind)
	sorted := append([]string(nil), in.Artists...)
	sort.Strings(sorted)
	artists := strings.Join(sorted, "\x00")

	cache.mu.Lock()
	if cache.entries == nil {
		cache.entries = map[string]*homeEntry{}
	}
	e := cache.entries[key]
	if e == nil && kind == "account" && !in.Fresh {
		if seed := cache.entries[homeSeed]; seed != nil && !seed.at.IsZero() {
			// The account's own home while this administrator's is drawn.
			e = &homeEntry{at: seed.at, artists: "\x00seed", value: seed.value}
			cache.keep(key, e)
		}
	}
	if e != nil && !e.at.IsZero() && !in.Fresh { // drawn already (not still being drawn ahead)
		age := time.Since(e.at)
		if !e.drawing && (age > homeLife || e.artists == "\x00seed" || (e.artists != artists && age > homeSettle)) {
			e.drawing = true
			go c.redraw(in, key, t, artists, cache)
		}
		h := e.value
		cache.mu.Unlock()
		return h, nil
	}
	cache.mu.Unlock()

	h, err := c.drawHome(as(ctx, t), in, signed)
	if err != nil {
		return h, err
	}
	cache.mu.Lock()
	cache.keep(key, &homeEntry{at: time.Now(), artists: artists, value: h})
	cache.mu.Unlock()
	return h, nil
}

// keep stores a home, the oldest going past homeKept. Called locked.
func (cache *homeCache) keep(key string, e *homeEntry) {
	if _, ok := cache.entries[key]; !ok && len(cache.entries) >= homeKept {
		oldest := ""
		for k, o := range cache.entries {
			if k != homeSeed && !o.drawing && (oldest == "" || o.at.Before(cache.entries[oldest].at)) {
				oldest = k
			}
		}
		delete(cache.entries, oldest)
	}
	cache.entries[key] = e
}

// redraw draws a home behind the one served, and keeps it.
func (c *Client) redraw(in ytmusicwire.HomeRequest, key string, t *tvAccount, artists string, cache *homeCache) {
	ctx, cancel := context.WithTimeout(as(context.Background(), t), homeDraw)
	defer cancel()
	in.Fresh = true
	h, err := c.drawHome(ctx, in, t != nil)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if err != nil {
		if e := cache.entries[key]; e != nil {
			e.drawing = false // tried again at the next visit
		}
		return
	}
	cache.keep(key, &homeEntry{at: time.Now(), artists: artists, value: h})
}

// warm draws the YouTube account's own home when the module starts (the
// seed): an administrator's first visit then finds one. The artists played
// here come with the visit.
func (c *Client) warm(cache *homeCache) {
	if !c.signedIn() {
		return
	}
	cache.mu.Lock()
	if cache.entries == nil {
		cache.entries = map[string]*homeEntry{}
	}
	if cache.entries[homeSeed] != nil {
		cache.mu.Unlock()
		return
	}
	cache.entries[homeSeed] = &homeEntry{drawing: true}
	cache.mu.Unlock()
	ctx, cancel := context.WithTimeout(as(context.Background(), c.me), homeDraw)
	defer cancel()
	h, err := c.drawHome(ctx, ytmusicwire.HomeRequest{}, true)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if err != nil {
		delete(cache.entries, homeSeed)
		return
	}
	cache.entries[homeSeed] = &homeEntry{at: time.Now(), value: h}
}

// drawHome draws the music page's YouTube part. What the account listens to
// weighs most (its history, then its liked songs), with the artists played
// on this server. ctx's calls are made as the account (as), when signed.
func (c *Client) drawHome(ctx context.Context, in ytmusicwire.HomeRequest, signed bool) (ytmusicwire.Home, error) {
	home := ytmusicwire.Home{Account: signed}
	var history, liked, lists []Item
	if signed {
		var wg sync.WaitGroup
		wg.Add(3)
		// YouTube's history and likes hold every video, not only music.
		go func() {
			defer wg.Done()
			_, history, _ = c.tvList(ctx, "FEhistory", 120)
			history = c.onlyMusic(ctx, history)
		}()
		go func() { defer wg.Done(); _, liked, _ = c.tvList(ctx, "VLLM", 100); liked = c.onlyMusic(ctx, liked) }()
		go func() {
			defer wg.Done()
			_, ls, _ := c.tvList(ctx, "FEmusic_liked_playlists", 60)
			for _, l := range ls {
				if l.Kind == ytmusicwire.KindPlaylist {
					lists = append(lists, l)
				}
			}
		}()
		wg.Wait()
	}

	// The artists, weighed: a play in the history 3, a play here 3 (the first
	// most), a liked song 1.
	seeds := map[string]*seed{}
	add := func(name string, w float64, track string) {
		k := fold(name)
		if k == "" {
			return
		}
		s := seeds[k]
		if s == nil {
			s = &seed{name: name}
			seeds[k] = s
		}
		s.score += w
		if track != "" && len(s.tracks) < 4 && !contains(s.tracks, track) {
			s.tracks = append(s.tracks, track)
		}
	}
	for i, h := range history {
		add(h.Artist, 3-float64(i)/float64(len(history)+1), h.ID) // the latest weigh a little more
	}
	for i, a := range in.Artists {
		add(a, 3*(1-float64(i)/float64(len(in.Artists)+1)), "")
	}
	for _, l := range liked {
		add(l.Artist, 1, l.ID)
	}
	ranked := make([]*seed, 0, len(seeds))
	for _, s := range seeds {
		ranked = append(ranked, s)
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })

	// The first artists that YouTube Music knows: a history holds channels
	// that are not music.
	type found struct {
		seed   *seed
		artist Item
		page   ytmusicwire.Page
	}
	var artists []found
	sem := make(chan struct{}, 4)
	var amu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < len(ranked) && i < 10; i++ {
		s := ranked[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			a, ok := c.findArtist(ctx, s.name)
			if !ok {
				return
			}
			p, err := c.artist(ctx, a.ID)
			if err != nil {
				return
			}
			amu.Lock()
			artists = append(artists, found{s, a, p})
			amu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(artists, func(i, j int) bool { return artists[i].seed.score > artists[j].seed.score })
	if len(artists) > 6 {
		artists = artists[:6]
	}
	known := map[string]bool{} // the account's own artists
	for _, a := range artists {
		known[fold(a.artist.Title)] = true
	}
	mine := map[string]bool{} // tracks the account already has
	for _, h := range history {
		mine[h.ID] = true
	}
	for _, l := range liked {
		mine[l.ID] = true
	}

	// What is already the user's: their YouTube history and likes, and the
	// songs of the server's library. Suggestions are for something else.
	for _, v := range in.Have {
		mine[v] = true
	}
	// One page shows a song once: a song already in a row above is left out
	// of the next (by its video, and by its artist and name: a single and its
	// album's track are one song).
	shown := map[string]bool{}
	seen := func(it Item) bool { return shown[it.ID] || shown[songKey(it)] }
	show := func(it Item) {
		shown[it.ID] = true
		shown[songKey(it)] = true
	}
	// Each drawing differs a little: other seeds, other favourites.
	rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0x9e3779b97f4a7c15))

	// For you: radios from the account's favourite artists (up to six, a
	// song of theirs picked at random each time), interleaved. Neither the
	// account's songs nor the library's; one song per favourite artist, two
	// per other artist:
	// what one does not know yet.
	var radios [][]Item
	var rmu sync.Mutex
	for i := 0; i < len(artists) && i < 6; i++ {
		tracks := artists[i].seed.tracks
		if len(tracks) == 0 {
			for j := 0; j < len(artists[i].page.Tracks) && j < 5; j++ {
				tracks = append(tracks, artists[i].page.Tracks[j].ID)
			}
		}
		if len(tracks) == 0 {
			continue
		}
		from := tracks[rng.IntN(len(tracks))]
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := c.radio(ctx, from)
			if err == nil && len(r) > 0 { // radio() leaves its own song out
				rmu.Lock()
				radios = append(radios, r)
				rmu.Unlock()
			}
		}()
	}
	wg.Wait()
	rng.Shuffle(len(radios), func(i, j int) { radios[i], radios[j] = radios[j], radios[i] })
	forYou := Shelf{ID: "for-you", Title: "Pour vous"}
	per := map[string]int{}
	for round := 0; len(forYou.Items) < 30 && round < 50; round++ {
		for _, r := range radios {
			if round >= len(r) || len(forYou.Items) >= 30 {
				continue
			}
			it := r[round]
			a := fold(it.Artist)
			limit := 2
			if known[a] {
				limit = 1
			}
			if mine[it.ID] || seen(it) || per[a] >= limit {
				continue
			}
			per[a]++
			show(it)
			forYou.Items = append(forYou.Items, it)
		}
	}
	if len(artists) > 0 {
		var names []string
		for i := 0; i < len(artists) && i < 3; i++ {
			names = append(names, artists[i].artist.Title)
		}
		forYou.Why = "D'après ce que vous écoutez : " + strings.Join(names, ", ")
	}
	if len(forYou.Items) > 0 {
		home.Shelves = append(home.Shelves, forYou)
	}

	// Recently listened to on YouTube: to keep what is played there.
	if len(history) > 0 {
		recent := Shelf{ID: "history", Title: "Écoutés récemment sur YouTube"}
		for _, h := range history {
			if known[fold(h.Artist)] && !seen(h) && len(recent.Items) < 24 {
				show(h)
				recent.Items = append(recent.Items, h)
			}
		}
		if len(recent.Items) > 0 {
			home.Shelves = append(home.Shelves, recent)
		}
	}

	// New releases of the account's artists: this year and the last, the
	// newest first, those not on the page yet.
	year := time.Now().Year()
	fresh := Shelf{ID: "new", Title: "Nouveautés de vos artistes"}
	for _, a := range artists {
		for _, s := range a.page.Shelves {
			if s.ID != "albums" && s.ID != "singles" {
				continue
			}
			for _, it := range s.Items {
				if y := atoi(it.Year); y >= year-1 {
					if it.Artist == "" {
						it.Artist = a.artist.Title
					}
					if !seen(it) {
						fresh.Items = append(fresh.Items, it)
					}
				}
			}
		}
	}
	sort.SliceStable(fresh.Items, func(i, j int) bool { return fresh.Items[i].Year > fresh.Items[j].Year })
	fresh.Items = takeTurns(fresh.Items, func(it Item) string { return fold(it.Artist) }, 24)
	for _, it := range fresh.Items {
		show(it)
	}
	if len(fresh.Items) > 0 {
		home.Shelves = append(home.Shelves, fresh)
	}

	// Artists to discover: the neighbours of the account's artists, the more
	// of them name one the better, without its own.
	type cand struct {
		it    Item
		votes int
		from  []string
	}
	cands := map[string]*cand{}
	var order []string
	for _, a := range artists {
		for _, s := range a.page.Shelves {
			if s.ID != "similar" {
				continue
			}
			for _, it := range s.Items {
				k := fold(it.Title)
				if known[k] {
					continue
				}
				if cands[k] == nil {
					cands[k] = &cand{it: it}
					order = append(order, k)
				}
				cands[k].votes++
				if len(cands[k].from) < 2 {
					cands[k].from = append(cands[k].from, a.artist.Title)
				}
			}
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return cands[order[i]].votes > cands[order[j]].votes })
	discover := Shelf{ID: "discover", Title: "Artistes à découvrir"}
	var near []Item
	for _, k := range order {
		c := cands[k]
		c.it.Subtitle = "Proche de " + strings.Join(c.from, " et ")
		c.it.Artist = c.from[0] // whose neighbour it is, to take turns
		near = append(near, c.it)
	}
	// Named by several first, then each artist's neighbours in turn.
	var many, one []Item
	for _, it := range near {
		if cands[fold(it.Title)].votes > 1 {
			many = append(many, it)
		} else {
			one = append(one, it)
		}
	}
	discover.Items = append(many, takeTurns(one, func(it Item) string { return fold(it.Artist) }, 18)...)
	if len(discover.Items) > 18 {
		discover.Items = discover.Items[:18]
	}
	for i := range discover.Items {
		discover.Items[i].Artist = ""
	}
	if len(discover.Items) > 0 {
		home.Shelves = append(home.Shelves, discover)
	}

	// Two favourite artists, drawn among the first six (the first more
	// often): "Because you listen to …", their top songs not shown above.
	picked := map[int]bool{}
	for tries := 0; len(picked) < 2 && tries < 20 && len(artists) > 0; tries++ {
		n := min(len(artists), 6)
		i := min(rng.IntN(n), rng.IntN(n)) // leans to the first
		if picked[i] {
			continue
		}
		picked[i] = true
		a := artists[i]
		var top []Item
		for _, it := range a.page.Tracks {
			if !seen(it) {
				top = append(top, it)
			}
		}
		if len(top) < 3 {
			continue
		}
		for _, it := range top {
			show(it)
		}
		home.Shelves = append(home.Shelves, Shelf{ID: "artist-" + a.artist.ID, Title: "Le meilleur de " + a.artist.Title,
			Why: "Parce que vous écoutez " + a.artist.Title, Items: top})
	}

	if lists = c.musicLists(ctx, lists); len(lists) > 0 {
		home.Shelves = append(home.Shelves, Shelf{ID: "playlists", Title: "Vos playlists YouTube", Items: lists})
	}
	if len(liked) > 0 {
		var items []Item
		for _, it := range liked {
			if !seen(it) && len(items) < 24 {
				items = append(items, it)
			}
		}
		if len(items) > 0 {
			home.Shelves = append(home.Shelves, Shelf{ID: "liked", Title: "Vos titres aimés", Items: items})
		}
	}

	// Nothing to go on: what is new on YouTube Music.
	if len(home.Shelves) == 0 {
		if v, err := c.music(ctx, "browse", map[string]any{"browseId": "FEmusic_new_releases"}); err == nil {
			for _, s := range carousels(v) {
				if s.Title == "Albums & singles" {
					home.Shelves = append(home.Shelves, Shelf{ID: "new-releases", Title: "Nouveautés sur YouTube Music", Items: s.Items})
				}
			}
		} else {
			return home, err
		}
	}

	return home, nil
}

// songKey names a song whatever its video: its artist and its name, without
// what is in brackets ((feat. …), [Clip officiel]).
func songKey(it Item) string {
	return "song|" + fold(it.Artist) + "|" + fold(brackets.ReplaceAllString(it.Title, ""))
}

// musicLists keeps the account's playlists that hold music: a playlist of
// game videos has nothing to do on a music page. One that cannot be read is
// kept.
func (c *Client) musicLists(ctx context.Context, lists []Item) []Item {
	keep := make([]bool, len(lists))
	var wg sync.WaitGroup
	for i, l := range lists {
		if l.ID == "VLLM" {
			keep[i] = true
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, items, err := c.tvList(ctx, l.ID, 6)
			if err != nil || len(items) == 0 {
				keep[i] = true
				return
			}
			keep[i] = len(c.onlyMusic(ctx, items)) > 0
		}()
	}
	wg.Wait()
	var out []Item
	for i, l := range lists {
		if keep[i] {
			out = append(out, l)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// takeTurns interleaves items by group (each artist in turn, in the order
// they first come), up to max: no row is one artist's alone.
func takeTurns(items []Item, group func(Item) string, max int) []Item {
	var keys []string
	by := map[string][]Item{}
	for _, it := range items {
		k := group(it)
		if _, ok := by[k]; !ok {
			keys = append(keys, k)
		}
		by[k] = append(by[k], it)
	}
	var out []Item
	for round := 0; len(out) < max; round++ {
		took := false
		for _, k := range keys {
			if round < len(by[k]) && len(out) < max {
				out = append(out, by[k][round])
				took = true
			}
		}
		if !took {
			break
		}
	}
	return out
}
