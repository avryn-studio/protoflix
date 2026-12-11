package downloads

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Music in a library (ADR 0036, §3 bis): an album goes into "Artist/Album/".
// Its tracks' tags say it first, then the names of their folders; when these
// are not sure, MusicBrainz may confirm a guess. What nothing says for sure is
// asked, as « film or series? » is: a wrong folder is worse than a question.

const (
	variousArtists = "Artistes variés" // the catalogue's artist of a compilation
	unknownArtist  = "Artiste inconnu"
	maxAlbumName   = 200
)

// errNeedsAlbum stops a download until its owner names the album.
var errNeedsAlbum = errors.New("downloads: which album?")

const needsAlbumCode = "needs_album"

const needsAlbumText = "Quel album ? Ni les étiquettes des sons ni leurs noms ne le disent sûrement : indiquez l’artiste et l’album, et le téléchargement reprend."

// arrival is what is known of a file when it reaches a library.
type arrival struct {
	rel   string            // the path it came with (arrivedAs)
	tags  map[string]string // what an audio file says of itself (mediaanalysis names)
	count int               // the download's audio files, to compare with an album's tracks; 0: unknown
	ask   bool              // the download can wait for an answer without losing anything
	// once: a song already in the library is not filed again (YouTube
	// Music, ADR 0051): the download points at the one there.
	once bool
}

// audioCount is the number of audio files among paths.
func audioCount(rels []string) int {
	n := 0
	for _, r := range rels {
		if natureOf(r) == natAudio {
			n++
		}
	}
	return n
}

// The tail a sharing site adds to the names it gives ("Lova-Wawacity.top"),
// or the head ("[www.site.com] Album").
const siteTLD = `top|com|net|org|fr|io|cc|to|ws|tv|me|info|biz|xyz|club|site|online|co|eu|ch|be|re|is|lol|cx|vip|pw|ru|li|nu|sx|am|ag|tf|pm|bz|la|st|su|ninja|zone|live|stream|link|win|fun|pro|world|space|cam|today|one|art|best|icu|click|plus|lat|fit|uno|run|cool|vg|bond|cyou`

// A site's name: in brackets or after "www." it may hold dashes; glued to a
// name by a dash ("Lova-Wawacity.top"), it holds none.
const (
	siteName  = `(?:www\.)?[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.(?:` + siteTLD + `)`
	siteGlued = `(?:www\.)?[a-z0-9]+\.(?:` + siteTLD + `)`
)

var (
	siteTail = regexp.MustCompile(`(?i)(?:\s*[\[({]\s*` + siteName + `\s*[\])}]|(?:^|[ _-]+)` + siteGlued + `)$`)
	siteHead = regexp.MustCompile(`(?i)^\s*(?:[\[({]\s*` + siteName + `\s*[\])}]\s*|` + siteGlued + `(?:[ _]+-[ _]*|[ _]*-[ _]+)|www\.[a-z0-9-]+\.(?:` + siteTLD + `)[ _-]+)`)
	// A bracket that only says how it was ripped: "[MP3 320]", "(FLAC 24bit)", "[2023]".
	ripGroup  = regexp.MustCompile(`(?i)\s*[\[({][^\])}]*\b(?:mp3|flac|aac|ogg|opus|alac|wav|m4a|kbps|kbit|320|256|192|v0|v2|lossless|hi-?res|24[ -]?bits?|16[ -]?bits?|web|webrip|cd|cdrip|vinyl|itunes|deezer|qobuz|spotify|tidal|amazon|(?:19|20)\d{2})\b[^\])}]*[\])}]`)
	sceneYear = regexp.MustCompile(`^(?:19|20)\d{2}$`)
	// A word of a scene name's technical tail: source, language, catalogue number.
	sceneTag   = regexp.MustCompile(`^(?:\(.*\)|[A-Z0-9]{1,8}|WEB|CDS|CDM|CDR|CDEP|VINYL|VLS|FLAC|MP3|STREAM|DIGITAL|Bootleg|Promo|Retail|REMASTERED|DELUXE|READNFO|PROPER)$`)
	discFolder = regexp.MustCompile(`(?i)^(?:cd|dis[ck]|disque|disco|vol(?:ume)?\.?)[ ._-]*\d{1,2}$`)
)

// stripSite takes a sharing site's name off a name: "Lova-Wawacity.top" → "Lova".
func stripSite(name string) string {
	name = strings.TrimSpace(name)
	for range 3 {
		was := name
		name = siteHead.ReplaceAllString(name, "")
		name = siteTail.ReplaceAllString(name, "")
		name = strings.Trim(name, " ._-")
		if name == was {
			break
		}
	}
	return name
}

// cleanSegment is a folder's name without what says nothing of the album.
func cleanSegment(seg string) string {
	seg = stripSite(seg)
	seg = strings.TrimSpace(ripGroup.ReplaceAllString(seg, ""))
	return strings.Trim(seg, " ._-")
}

// sceneName reads a scene release's name: "Daft_Punk-Discovery-WEB-2001-GRP".
func sceneName(seg string) (artist, album string, ok bool) {
	if strings.ContainsRune(seg, ' ') {
		return "", "", false
	}
	parts := strings.Split(seg, "-")
	n := len(parts)
	if n < 4 || !sceneYear.MatchString(parts[n-2]) || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	words := []string{parts[1]}
	for _, p := range parts[2 : n-2] {
		if sceneTag.MatchString(p) {
			break
		}
		words = append(words, p)
	}
	spaced := strings.NewReplacer("_", " ", ".", " ")
	artist = strings.TrimSpace(spaced.Replace(parts[0]))
	album = strings.TrimSpace(spaced.Replace(strings.Join(words, "-")))
	return artist, album, artist != "" && album != ""
}

// guess is what is read of a track's album; each half is sure or only likely.
type guess struct {
	artist, album         string
	artistSure, albumSure bool
}

func (g guess) sure() bool {
	return g.artist != "" && g.album != "" && g.artistSure && g.albumSure
}

// fromPath reads an album from the folders a track arrived in.
func fromPath(rel string) guess {
	rel = strings.Trim(strings.ReplaceAll(rel, `\`, "/"), "/")
	var dirs []string
	parts := strings.Split(rel, "/")
	for _, p := range parts[:len(parts)-1] {
		if p = cleanSegment(p); p != "" {
			dirs = append(dirs, p)
		}
	}
	if n := len(dirs); n > 0 && discFolder.MatchString(dirs[n-1]) {
		dirs = dirs[:n-1]
	}
	var g guess
	n := len(dirs)
	if n == 0 {
		// A file alone: its own name may say "Artist - Title", never the album.
		g.artist = naming.ParseTrack(parts[len(parts)-1]).Artist
		return g
	}
	last := dirs[n-1]
	if a, b, ok := sceneName(last); ok {
		return guess{artist: a, album: b, artistSure: true, albumSure: true}
	}
	t := naming.ParseTrack(strings.Join(dirs, "/") + "/" + parts[len(parts)-1])
	if a, b, ok := strings.Cut(t.Album, " - "); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(b) != "" {
		// "Artist - Album (Year)": the folder says both.
		return guess{artist: strings.TrimSpace(a), album: strings.TrimSpace(b), artistSure: true, albumSure: true}
	}
	g.album = strings.TrimSpace(t.Album)
	g.artist = strings.TrimSpace(t.Artist)
	if n >= 2 {
		// "Artist/Album/": sure, unless both say the same word (the download's
		// name above the album's own folder, most often).
		g.artistSure = naming.Key(g.artist) != naming.Key(g.album)
		g.albumSure = g.artistSure
	}
	// One folder: the download's own name, most often; only likely.
	return g
}

// albumOf reads a track's album: its tags, else its folders.
func albumOf(tags map[string]string, rel string) guess {
	var g guess
	tag := func(k string) string { return strings.TrimSpace(tags[k]) }
	if g.artist = tag("album_artist"); g.artist == "" && tag("compilation") == "1" {
		g.artist = variousArtists
	}
	if g.artist == "" {
		g.artist = tag("artist")
	}
	g.album = tag("album")
	g.artistSure, g.albumSure = g.artist != "", g.album != ""
	if g.artistSure && g.albumSure {
		return g
	}
	p := fromPath(rel)
	if !g.artistSure {
		g.artist, g.artistSure = p.artist, p.artistSure
	}
	if !g.albumSure {
		// The download's own name is no album's for sure, even beside a tagged
		// artist: it is often the artist's name. MusicBrainz may confirm it.
		g.album, g.albumSure = p.album, p.albumSure
	}
	return g
}

// UseAlbums gives the albums' source (MusicBrainz, or a module in its role)
// that confirms a guessed album; f may return nil while none is on.
func (s *Service) UseAlbums(f func() metadata.MusicSource) {
	s.mu.Lock()
	s.albums = f
	s.mu.Unlock()
}

// confirmAlbum asks the albums' source whether a guess names one album: same
// title, same artist when one is known, the same number of tracks, and no
// other artist with an album of that name.
func (s *Service) confirmAlbum(ctx context.Context, g guess, count int) (guess, bool) {
	s.mu.RLock()
	f := s.albums
	s.mu.RUnlock()
	if f == nil || g.album == "" {
		return g, false
	}
	src := f()
	if src == nil {
		return g, false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	found, err := src.Search(ctx, g.album, g.artist)
	if err != nil {
		s.log.InfoContext(ctx, "album not confirmed", slog.String("source", src.Name()), slog.Any("error", err))
		return g, false
	}
	var pick *metadata.MusicRelease
	for i, r := range found {
		if r.Score < 90 || naming.Key(r.Title) != naming.Key(g.album) || strings.TrimSpace(r.Artist) == "" ||
			(g.artist != "" && naming.Key(r.Artist) != naming.Key(g.artist)) || (count > 0 && r.Tracks != count) {
			continue
		}
		if pick != nil && naming.Key(pick.Artist) != naming.Key(r.Artist) {
			return g, false // two artists have an album of that name
		}
		if pick == nil {
			pick = &found[i]
		}
	}
	if pick == nil {
		return g, false
	}
	return guess{artist: strings.TrimSpace(pick.Artist), album: strings.TrimSpace(pick.Title), artistSure: true, albumSure: true}, true
}

// musicFolder says where a track goes in a music library: "Artist/Album".
// The first track's album is kept on the download, so that the tracks that
// say nothing follow it, and one question is enough.
func (s *Service) musicFolder(ctx context.Context, d *Download, root string, a arrival) (string, error) {
	g := albumOf(a.tags, a.rel)
	switch {
	case g.sure() && d.MusicAlbum != "" && naming.Key(g.album) == naming.Key(d.MusicAlbum):
		g.artist = d.MusicArtist // one album, whatever each track's guest says
	case g.sure():
	case d.MusicAlbum != "":
		g = guess{artist: d.MusicArtist, album: d.MusicAlbum, artistSure: true, albumSure: true}
	default:
		if c, ok := s.confirmAlbum(ctx, g, a.count); ok {
			g = c
		} else if a.ask {
			s.proposeAlbum(ctx, *d, g)
			return "", errNeedsAlbum
		} else if g.album == "" {
			return "", nil // nothing to go on, and no one to ask: at the root, as before
		}
	}
	if g.artist == "" {
		g.artist = unknownArtist
	}
	if d.MusicAlbum == "" {
		d.MusicArtist, d.MusicAlbum = g.artist, g.album
	}
	artist := existingDir(root, "", g.artist)
	if artist == "" {
		if artist = storage.SafeName(g.artist); artist == "" {
			return "", nil
		}
	}
	album := existingDir(root, artist, g.album)
	if album == "" {
		if album = storage.SafeName(g.album); album == "" {
			return artist, nil
		}
	}
	return artist + "/" + album, nil
}

var yearTail = regexp.MustCompile(`\s*[\[(](?:19|20)\d{2}[\])]$`)

// existingDir finds a folder of dir (relative to root) with the same name, as
// the catalogue compares names (case, accents, punctuation; a year aside).
func existingDir(root, dir, name string) string {
	key := naming.Key(name)
	if key == "" {
		return ""
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return ""
	}
	defer r.Close()
	if dir == "" {
		dir = "."
	}
	f, err := r.Open(dir)
	if err != nil {
		return ""
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") &&
			(naming.Key(e.Name()) == key || naming.Key(yearTail.ReplaceAllString(e.Name(), "")) == key) {
			return e.Name()
		}
	}
	return ""
}

// albumHint is what the question proposes: the download's name, cleaned.
func albumHint(d Download) (artist, album string) {
	name := mediaExt.ReplaceAllString(containerName(d.Name), "")
	if a, b, ok := sceneName(name); ok {
		return a, b
	}
	if !strings.ContainsRune(name, ' ') {
		name = strings.ReplaceAll(name, "_", " ")
	}
	if a, b, ok := strings.Cut(name, " - "); ok {
		return strings.TrimSpace(a), cleanAlbum(b)
	}
	return "", cleanAlbum(name)
}

// ClassifyAlbum answers the question of a download that waits for it: the
// artist and the album its music goes under. The download resumes.
func (s *Service) ClassifyAlbum(ctx context.Context, p identity.Principal, downloadID id.ID, artist, album string) (Download, error) {
	d, err := s.mine(ctx, p, downloadID)
	if err != nil {
		return Download{}, err
	}
	artist, album = strings.TrimSpace(artist), strings.TrimSpace(album)
	if album == "" {
		return Download{}, invalid("album: le nom de l’album est attendu")
	}
	if len([]rune(artist)) > maxAlbumName || len([]rune(album)) > maxAlbumName {
		return Download{}, invalid("artist, album: 200 caractères au plus")
	}
	if storage.SafeName(album) == "" {
		return Download{}, invalid("album: ce nom ne peut pas être celui d’un dossier")
	}
	if d.State != Paused || d.ErrCode != needsAlbumCode {
		return d, nil
	}
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return Download{}, errForbidden
	}
	if artist == "" {
		artist = unknownArtist
	}
	d.MusicArtist, d.MusicAlbum, d.UpdatedAt = artist, album, s.now()
	if err := s.o.Store.Update(ctx, d); err != nil {
		return Download{}, err
	}
	return s.Resume(ctx, p, downloadID)
}
