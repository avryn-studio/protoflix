// Package ytmusicwire holds the words the server and the YouTube Music module
// exchange. They are the BitTorrent module's (torrentwire), with a link in place
// of a magnet: the server takes in what either fetched the same way, as files
// it does not trust. Both sides import it: it must stay light.
package ytmusicwire

import (
	"net/url"
	"strings"
	"time"

	"protoflix/server/internal/downloads/torrentwire"
)

// ModuleID of the YouTube Music module.
const ModuleID = "downloads.ytmusic"

// The calls the module answers.
const (
	MethodAdd    = "ytmusic.add"
	MethodStatus = "ytmusic.status"
	MethodStop   = "ytmusic.stop"

	// The catalogue the music page shows (ADR 0051): suggestions drawn from
	// what the account listens to, a search, and the page of an album, an
	// artist or a playlist.
	MethodHome   = "ytmusic.home"
	MethodSearch = "ytmusic.search"
	MethodPage   = "ytmusic.page"

	// MethodRadio: YouTube Music's radio of a song, what plays after it
	// (ADR 0057). A module that does not know it has no radio to give.
	MethodRadio = "ytmusic.radio"

	// MethodLink: a listener links their own YouTube account, for their
	// suggestions only, sees it, or unlinks it (ADR 0059). A module that
	// does not know it has none to link.
	MethodLink = "ytmusic.link"

	// MethodLyrics: the words YouTube Music shows for a song (module
	// 1.0.11). Refused (CodeRefused) when it has none.
	MethodLyrics = "ytmusic.lyrics"
)

// LyricsRequest names a song of YouTube.
type LyricsRequest struct {
	Video string `json:"video"`
}

// Lyrics are a song's words as YouTube Music shows them: plain lines, a blank
// one between verses, and who provides them (« LyricFind »).
type Lyrics struct {
	Lines  []string `json:"lines"`
	Source string   `json:"source,omitempty"`
}

// LinkRequest's actions.
const (
	LinkStatus = "status"
	LinkStart  = "start"  // a code to type on google.com/device
	LinkCancel = "cancel" // the code asked, and any account linked, dropped
	LinkUnlink = "unlink"
)

// LinkRequest acts on Viewer's own account.
type LinkRequest struct {
	Viewer string `json:"viewer"`
	Action string `json:"action"`
}

// LinkState: whether an account is linked, and the code to type while a
// link is under way, until Until. Error: why the last one failed.
type LinkState struct {
	Linked bool       `json:"linked"`
	Asking bool       `json:"asking,omitempty"` // a code is being asked of Google
	Code   string     `json:"code,omitempty"`
	URL    string     `json:"url,omitempty"`
	Until  *time.Time `json:"until,omitempty"`
	Error  string     `json:"error,omitempty"`
}

// Refusals, as protocol error codes.
const (
	CodeBadLink = "ytmusic_bad_link"
	CodeUnknown = "ytmusic_unknown"
	// CodeRefused: YouTube refuses this music (removed, private, not in this
	// country). Retrying changes nothing.
	CodeRefused = "ytmusic_refused"
)

// Folder is where the module keeps what it fetches, inside its data folder.
const Folder = "ytmusic"

// AddRequest starts fetching a link, or finds it if it is already under way.
// What was fetched before a restart is kept.
type AddRequest struct {
	Link string `json:"link"`
	// Viewer and Guest are whose download it is (HomeRequest): a playlist
	// of an account opens only to its own (ADR 0059).
	Viewer string `json:"viewer,omitempty"`
	Guest  bool   `json:"guest,omitempty"`
}

// RefRequest, File and Status are BitTorrent's: Size is an estimate until
// Complete, when Files give each file's real size.
type (
	RefRequest = torrentwire.RefRequest
	File       = torrentwire.File
	Status     = torrentwire.Status
)

// IsLink says whether the module fetches a link: any of YouTube Music, and on
// YouTube a video (watch?v=, youtu.be/, shorts/) or a playlist (playlist?list=),
// some music being only there. Only the sound of a video is kept.
func IsLink(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "music.youtube.com":
		return true
	case "www.youtube.com", "youtube.com", "m.youtube.com":
		return (u.Path == "/watch" && u.Query().Get("v") != "") ||
			(u.Path == "/playlist" && u.Query().Get("list") != "") ||
			(strings.HasPrefix(u.Path, "/shorts/") && len(u.Path) > len("/shorts/"))
	case "youtu.be":
		return len(u.Path) > 1
	}
	return false
}

// Kinds of Item.
const (
	KindTrack    = "track"
	KindAlbum    = "album"
	KindArtist   = "artist"
	KindPlaylist = "playlist"
)

// Item is a track, an album, an artist or a playlist of YouTube Music, as the
// music page draws it. Link is what a download takes (none for an artist).
type Item struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Album    string `json:"album,omitempty"`
	Year     string `json:"year,omitempty"`
	// Release: what an album is, album, single or ep, when YouTube Music says it.
	Release string `json:"release,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	Image   string `json:"image,omitempty"`
	Link    string `json:"link,omitempty"`
}

// Shelf is a row of the music page. Why says what it was drawn from
// ("Parce que vous écoutez Nekfeu").
type Shelf struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Why   string `json:"why,omitempty"`
	Items []Item `json:"items"`
}

// HomeRequest: the artists this server's listeners play most, most first, to
// mix with what the YouTube account listens to.
type HomeRequest struct {
	Artists []string `json:"artists,omitempty"`
	Fresh   bool     `json:"fresh,omitempty"` // drawn again, not from the cache
	// Have: the videos of the songs already in the server's library, which
	// suggestions leave out.
	Have []string `json:"have,omitempty"`
	// Guest: for an account of the server that is not the module's owner:
	// nothing of the YouTube account (its history, liked songs, playlists).
	Guest bool `json:"guest,omitempty"`
	// Viewer names the server's account the home is for, by this module's
	// pseudonym of it (ADR 0030): the module keeps one home per account,
	// drawn from that account's own YouTube account when it linked one
	// (ADR 0059), else from what it plays here. The module's own account
	// serves only the administrator it belongs to.
	Viewer string `json:"viewer,omitempty"`
}

// Home is the music page's YouTube part.
type Home struct {
	Account bool    `json:"account"`
	Shelves []Shelf `json:"shelves"`
}

// SearchRequest searches YouTube Music.
type SearchRequest struct {
	Query string `json:"query"`
}

// PageRequest asks for an album (MPREb_…), an artist (UC…) or a playlist (VL…).
type PageRequest struct {
	ID string `json:"id"`
	// Guest: the YouTube account's own playlists stay closed (HomeRequest).
	Guest bool `json:"guest,omitempty"`
	// Viewer: whose account's playlists open (HomeRequest).
	Viewer string `json:"viewer,omitempty"`
}

// Page is an album, an artist or a playlist: its tracks, and for an artist
// its rows (releases, similar artists).
type Page struct {
	Item
	Tracks  []Item  `json:"tracks,omitempty"`
	Shelves []Shelf `json:"shelves,omitempty"`
	// Owned: a playlist the YouTube account made itself (never for a
	// guest). It plays alone, without the radio after it (ADR 0057).
	Owned bool `json:"owned,omitempty"`
}

// RadioRequest asks for the radio of a song: by its video when known, else by
// artist and title (and length, in seconds), which the module looks up first:
// the same artist and title within 5 s of length, as for duplicates.
type RadioRequest struct {
	Video   string `json:"video,omitempty"`
	Artist  string `json:"artist,omitempty"`
	Title   string `json:"title,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	// Guest: without the YouTube account (HomeRequest).
	Guest bool `json:"guest,omitempty"`
	// Mix: a Mix of YouTube Music (RD…, without VL) to go on with after
	// Video, in its own order, instead of the track's radio (module 1.0.11).
	Mix string `json:"mix,omitempty"`
}

// IsMix tells a Mix of YouTube Music, as a page id (VLRD…) or bare (RD…): an
// endless list drawn for the listener. The editorial RDCLAK lists are plain
// playlists.
func IsMix(id string) bool {
	id = strings.TrimPrefix(id, "VL")
	return strings.HasPrefix(id, "RD") && !strings.HasPrefix(id, "RDCLAK")
}

// Radio is what plays after Video (the one asked, or the one found), in
// YouTube's order, music only, without Video itself. Empty when nothing is
// found or YouTube refuses.
type Radio struct {
	Video string `json:"video"`
	Items []Item `json:"items"`
}

// imageHosts serve YouTube's pictures: covers, thumbnails, artists.
var imageHosts = []string{"ytimg.com", "ggpht.com", "googleusercontent.com"}

// safeImage says whether a picture the module names may reach the clients:
// https, from YouTube's picture servers. Anything else would make browsers
// call a host the module chose.
func safeImage(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, d := range imageHosts {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// Clean drops a picture or a link the module gave that is not YouTube's, over
// https: the server does not pass on what it cannot vouch for (audit V1, zone 4).
func (it *Item) Clean() {
	if it.Image != "" && !safeImage(it.Image) {
		it.Image = ""
	}
	if it.Link != "" && (!strings.HasPrefix(it.Link, "https://") || !IsLink(it.Link)) {
		it.Link = ""
	}
}

// CleanItems cleans each item (Item.Clean).
func CleanItems(items []Item) {
	for i := range items {
		items[i].Clean()
	}
}

// CleanShelves cleans each shelf's items.
func CleanShelves(shelves []Shelf) {
	for i := range shelves {
		CleanItems(shelves[i].Items)
	}
}

// Clean cleans the page, its tracks and its rows.
func (p *Page) Clean() {
	p.Item.Clean()
	CleanItems(p.Tracks)
	CleanShelves(p.Shelves)
}
