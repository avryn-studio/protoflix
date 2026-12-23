package downloads

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/guard"
	"protoflix/server/internal/platform/id"
)

// What a download is, from its name, before any file is there (V2): the cards
// show a title and a picture from the moment it is added, then the work its
// file became once it is filed (Work). Films and series are searched at TMDB
// as the catalogue searches them; an album in the destination library first,
// then at MusicBrainz. Nothing here decides where a file goes: the import
// still reads the files themselves.

// Guess is what a download's name says it is. Poster and Backdrop are picture
// references (Recognizer.Picture): "tmdb:/x.jpg", "mb:release-group:<mbid>",
// or a path of this server for an album already in a library.
type Guess struct {
	From     string `json:"from"`             // the name it was read from: another name, another guess
	Kind     string `json:"kind,omitempty"`   // movie, series, album; "": nothing found
	Source   string `json:"source,omitempty"` // tmdb, library, musicbrainz
	Title    string `json:"title,omitempty"`
	Year     int    `json:"year,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Poster   string `json:"poster,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	// HintArtist, HintAlbum: what « which album? » proposes, read from the
	// tracks' tags and folders when the question was asked.
	HintArtist string `json:"hint_artist,omitempty"`
	HintAlbum  string `json:"hint_album,omitempty"`
}

// Found is a work a Recognizer found.
type Found struct {
	Title, Artist    string
	Year             int
	Poster, Backdrop string
}

// Recognizer finds works for names; each part may be nil.
type Recognizer struct {
	// Work finds a film or a series by its title (year 0: unknown), when the
	// catalogue's ranking is sure of it.
	Work func(ctx context.Context, kind metadata.Kind, title string, year int) (Found, bool, error)
	// LibraryAlbum finds an album already in a library.
	LibraryAlbum func(ctx context.Context, libraryID id.ID, artist, album string) (Found, bool, error)
	// Picture fetches a picture reference (a provider's), through the
	// server's image cache: the file and its type. kind: poster or backdrop.
	Picture func(ctx context.Context, ref, kind string, width int) (file, contentType string, err error)
}

// GuessView is a download's guess for clients. Image and Backdrop are paths
// of this server.
type GuessView struct {
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	Title    string `json:"title"`
	Year     int    `json:"year,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Image    string `json:"image,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
}

// AlbumHint is what « which album? » proposes.
type AlbumHint struct {
	Artist string `json:"artist"`
	Album  string `json:"album"`
}

// retryGuessAfter: a name the providers could not be asked about is asked
// again after this long.
const retryGuessAfter = 10 * time.Minute

// guesser runs the recognitions, one at a time, in the background.
type guesser struct {
	once    sync.Once
	queue   chan id.ID
	mu      sync.Mutex
	tried   map[string]time.Time // id|name → when it was last asked
	current map[id.ID]Guess      // the latest guess of each download (the job's copies are older)
}

func (s *Service) guessOf(d Download) Guess {
	s.guesses.mu.Lock()
	defer s.guesses.mu.Unlock()
	if g, ok := s.guesses.current[d.ID]; ok {
		return g
	}
	return d.Guess
}

func (s *Service) keepGuess(downloadID id.ID, g Guess) {
	s.guesses.mu.Lock()
	if s.guesses.current == nil {
		s.guesses.current = map[id.ID]Guess{}
	}
	s.guesses.current[downloadID] = g
	s.guesses.mu.Unlock()
}

func (s *Service) forgetGuess(downloadID id.ID) {
	s.guesses.mu.Lock()
	delete(s.guesses.current, downloadID)
	s.guesses.mu.Unlock()
}

// guessable: a name worth asking about, not asked yet (or long ago).
func (s *Service) guessable(d Download) bool {
	if r := s.recognizer(); r.Work == nil && r.LibraryAlbum == nil && s.albumSource() == nil {
		return false
	}
	// A filed download shows its work (Work): its name is not worth asking about.
	if d.Name == "" || fromYTMusic(d) || d.State == Completed {
		return false
	}
	return s.guessOf(d).From != d.Name
}

// recognizeLater asks, in the background, what a download's name is.
func (s *Service) recognizeLater(d Download) {
	if !s.guessable(d) {
		return
	}
	key := d.ID.String() + "|" + d.Name
	now := time.Now()
	s.guesses.mu.Lock()
	if s.guesses.tried == nil {
		s.guesses.tried = map[string]time.Time{}
	}
	if at, ok := s.guesses.tried[key]; ok && now.Sub(at) < retryGuessAfter {
		s.guesses.mu.Unlock()
		return
	}
	s.guesses.tried[key] = now
	if len(s.guesses.tried) > 2000 { // a long-running server: forget the old ones
		for k, at := range s.guesses.tried {
			if now.Sub(at) >= retryGuessAfter {
				delete(s.guesses.tried, k)
			}
		}
	}
	s.guesses.mu.Unlock()
	s.guesses.once.Do(func() {
		s.guesses.queue = make(chan id.ID, 256)
		go s.guessLoop()
	})
	select {
	case s.guesses.queue <- d.ID:
	default: // full: asked again at the next look
		s.guesses.mu.Lock()
		delete(s.guesses.tried, key)
		s.guesses.mu.Unlock()
	}
}

func (s *Service) guessLoop() {
	for did := range s.guesses.queue {
		guard.Do(s.log, "download recognition", func() { s.recognizeNow(did) })
	}
}

// recognizeNow finds and keeps what a download is, then says so to clients.
func (s *Service) recognizeNow(did id.ID) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	d, _, err := s.o.Store.Get(ctx, did)
	if err != nil {
		return // gone since
	}
	prev := s.guessOf(d)
	if prev.From == d.Name {
		return
	}
	g, err := s.recognize(ctx, d)
	if err != nil {
		s.log.InfoContext(ctx, "download not recognised", slog.Any("error", err))
		return
	}
	g.HintArtist, g.HintAlbum = prev.HintArtist, prev.HintAlbum
	if err := s.o.Store.SetGuess(ctx, d.ID, g); err != nil {
		if !errors.Is(err, ErrNotFound) {
			s.log.WarnContext(ctx, "download guess", slog.Any("error", err))
		}
		return
	}
	s.keepGuess(d.ID, g)
	if d, _, err := s.o.Store.Get(ctx, did); err == nil {
		s.publish(d)
	}
}

// Words that say an album rather than a film, when the name has no extension.
var musicWords = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:flac|mp3|alac|aac|ogg|opus|lossless|discography|discographie|album|24 ?bits?|16 ?bits?|320 ?kbps|v0)(?:[^a-z0-9]|$)`)

// videoWords are those of a film or an episode.
var videoWords = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:2160p|1080p|720p|480p|x26[45]|h\.?26[45]|hevc|av1|bluray|blu-ray|web-?dl|webrip|remux|hdr|dvdrip|bdrip)(?:[^a-z0-9]|$)`)

// mediaExt: a name that ends in one is read as is; others get one, so that
// the name parsers do not take a word for an extension ("Bunny.2008").
var mediaExt = regexp.MustCompile(`(?i)\.(?:mkv|mp4|avi|mov|m4v|ts|m2ts|webm|wmv|mpg|mpeg|flac|mp3|m4a|ogg|opus|wav|aac|alac|ape|wv|dsf|dff|tak)$`)

// recognize finds what a name is: nothing found is a guess too (Kind "").
func (s *Service) recognize(ctx context.Context, d Download) (Guess, error) {
	g := Guess{From: d.Name}
	name := containerName(d.Name)
	if name == "" {
		return g, nil
	}
	// Someone's own space is never matched outside (the catalogue does not
	// either): its names stay on the server.
	if private, err := s.isPrivate(ctx, d.Library); err != nil || private {
		return g, err
	}
	var libKind library.Kind
	if all, err := s.o.Libraries.All(ctx); err == nil {
		for _, l := range all {
			if l.ID == d.Library {
				libKind = l.Kind
			}
		}
	}
	file := name
	if !mediaExt.MatchString(file) {
		file += ".mkv"
	}
	nat := natureOf(file)
	if !mediaExt.MatchString(name) && !videoWords.MatchString(name) {
		// A folder's name: words of music, or a scene album's shape ("Artist-Album-WEB-2001-GRP").
		if _, _, scene := sceneName(name); scene || musicWords.MatchString(name) {
			nat = natAudio
		}
	}
	if nat == natAudio || (libKind == library.Music && nat != natEpisode) {
		return s.recognizeAlbum(ctx, d, g)
	}
	rec := s.recognizer().Work
	if rec == nil {
		return g, errNoSource
	}
	type ask struct {
		kind  metadata.Kind
		title string
		year  int
	}
	var asks []ask
	if e, ok := naming.ParseEpisode(file); ok && e.Series != "" {
		asks = append(asks, ask{metadata.Series, e.Series, e.SeriesYear})
	} else {
		m := naming.ParseMovie(file)
		if m.Title == "" {
			return g, nil
		}
		switch {
		case libKind == library.Series:
			asks = append(asks, ask{metadata.Series, m.Title, m.Year}, ask{metadata.Movie, m.Title, m.Year})
		default:
			asks = append(asks, ask{metadata.Movie, m.Title, m.Year}, ask{metadata.Series, m.Title, m.Year})
		}
	}
	for _, a := range asks {
		f, ok, err := rec(ctx, a.kind, a.title, a.year)
		if err != nil {
			return g, err
		}
		if ok {
			g.Kind, g.Source, g.Title, g.Year, g.Poster, g.Backdrop = string(a.kind), "tmdb", f.Title, f.Year, f.Poster, f.Backdrop
			return g, nil
		}
	}
	return g, nil
}

// recognizeAlbum finds an album: in the destination library, else at the
// albums' source (MusicBrainz), when it names one album for sure.
func (s *Service) recognizeAlbum(ctx context.Context, d Download, g Guess) (Guess, error) {
	artist, album := albumHint(d)
	if album == "" {
		return g, nil
	}
	if f := s.recognizer().LibraryAlbum; f != nil {
		found, ok, err := f(ctx, d.Library, artist, album)
		if err != nil {
			return g, err
		}
		if ok {
			g.Kind, g.Source, g.Title, g.Artist, g.Year, g.Poster = "album", "library", found.Title, found.Artist, found.Year, found.Poster
			return g, nil
		}
	}
	src := s.albumSource()
	if src == nil {
		return g, errNoSource // turned on later, perhaps: asked again then
	}
	found, err := src.Search(ctx, album, artist)
	if err != nil {
		return g, err
	}
	var pick *metadata.MusicRelease
	for i, r := range found {
		if r.Score < 90 || naming.Key(r.Title) != naming.Key(album) || strings.TrimSpace(r.Artist) == "" ||
			(artist != "" && naming.Key(r.Artist) != naming.Key(artist)) {
			continue
		}
		if pick != nil && naming.Key(pick.Artist) != naming.Key(r.Artist) {
			return g, nil // two artists have an album of that name
		}
		if pick == nil {
			pick = &found[i]
		}
	}
	if pick == nil {
		return g, nil
	}
	g.Kind, g.Source, g.Title, g.Artist = "album", "musicbrainz", strings.TrimSpace(pick.Title), strings.TrimSpace(pick.Artist)
	if len(pick.Date) >= 4 {
		g.Year = atoiYear(pick.Date[:4])
	}
	switch {
	case pick.GroupID != "":
		g.Poster = "mb:release-group:" + pick.GroupID
	case pick.ID != "":
		g.Poster = "mb:release:" + pick.ID
	}
	return g, nil
}

func atoiYear(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// SetRecognizer gives the providers that recognise names (set at start, once
// the metadata modules are there).
func (s *Service) SetRecognizer(r Recognizer) {
	s.mu.Lock()
	s.o.Recognize = r
	s.mu.Unlock()
}

func (s *Service) recognizer() Recognizer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.o.Recognize
}

// albumSource is the albums' source, nil while none is on.
func (s *Service) albumSource() metadata.MusicSource {
	s.mu.RLock()
	f := s.albums
	s.mu.RUnlock()
	if f == nil {
		return nil
	}
	return f()
}

// proposeAlbum keeps what « which album? » will propose: the tracks' tags
// and folders, the download's name for what they leave out.
func (s *Service) proposeAlbum(ctx context.Context, d Download, g guess) {
	nameArtist, nameAlbum := albumHint(d)
	artist, album := g.artist, g.album
	if artist == "" {
		artist = nameArtist
	}
	if album == "" {
		album = nameAlbum
	}
	cur := s.guessOf(d)
	if cur.HintArtist == artist && cur.HintAlbum == album {
		return
	}
	cur.HintArtist, cur.HintAlbum = artist, album
	if err := s.o.Store.SetGuess(ctx, d.ID, cur); err != nil {
		s.log.WarnContext(ctx, "album proposal", slog.Any("error", err))
		return
	}
	s.keepGuess(d.ID, cur)
}

// albumProposal is what « which album? » proposes for d: the tags' and
// folders' reading when the question was asked, else the album found from the
// name, else the name itself.
func (s *Service) albumProposal(d Download) AlbumHint {
	g := s.guessOf(d)
	switch {
	case g.HintAlbum != "":
		return AlbumHint{Artist: g.HintArtist, Album: g.HintAlbum}
	case g.Kind == "album" && g.Title != "":
		return AlbumHint{Artist: g.Artist, Album: g.Title}
	}
	artist, album := albumHint(d)
	return AlbumHint{Artist: artist, Album: album}
}

// guessView is d's guess for clients, nil when nothing was found.
func guessView(d Download, g Guess) *GuessView {
	if g.Kind == "" || g.Title == "" || g.From != d.Name {
		return nil
	}
	v := &GuessView{Kind: g.Kind, Source: g.Source, Title: g.Title, Year: g.Year, Artist: g.Artist}
	base := "/api/v1/downloads/" + id.Encode(id.Download, d.ID) + "/image"
	switch {
	case strings.HasPrefix(g.Poster, "/"):
		v.Image = g.Poster
	case g.Poster != "":
		v.Image = base
	}
	if g.Backdrop != "" {
		v.Backdrop = base + "?kind=backdrop"
	}
	return v
}

// Picture is the picture of what a download was taken for (GuessView.Image):
// a file of the server's image cache, and its type.
func (s *Service) Picture(ctx context.Context, p identity.Principal, downloadID id.ID, kind string, width int) (string, string, error) {
	d, err := s.mine(ctx, p, downloadID)
	if err != nil {
		return "", "", err
	}
	g := s.guessOf(d)
	ref := g.Poster
	if kind == "backdrop" {
		ref = g.Backdrop
	} else {
		kind = "poster"
	}
	picture := s.recognizer().Picture
	if ref == "" || strings.HasPrefix(ref, "/") || g.From != d.Name || picture == nil {
		return "", "", errNoPicture
	}
	file, ct, err := picture(ctx, ref, kind, width)
	if errors.Is(err, metadata.ErrNotFound) {
		return "", "", errNoPicture
	}
	return file, ct, err
}

var errNoPicture = &Error{"not_found", 404, "no picture for this download"}

// errNoSource: the provider to ask is not on (yet). Nothing is kept: the name
// is asked about again after retryGuessAfter, once it may be.
var errNoSource = fmt.Errorf("%w: no source to recognise names", metadata.ErrUnavailable)

// albumTail: what a download's name adds after an album's own ("(2001)", "[FLAC]").
var albumTail = regexp.MustCompile(`\s*[\[(](?:19|20)\d{2}[\])]\s*$`)

// cleanAlbum is an album's name without its year and rip notes.
func cleanAlbum(s string) string {
	s = strings.TrimSpace(ripGroup.ReplaceAllString(s, ""))
	s = strings.TrimSpace(albumTail.ReplaceAllString(s, ""))
	return strings.Trim(s, " ._-")
}
