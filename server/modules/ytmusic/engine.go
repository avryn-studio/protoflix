package main

// The fetches: one link each, fetched one after the other, track after track,
// into ytmusic/<ref>/Artist/Album/NN - Title.opus. A restart loses nothing
// whole: the server asks for the link again, and the tracks already there stay.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/downloads/ytmusicwire"
)

var (
	errBadLink = errors.New("not a YouTube link the module can fetch")
	errUnknown = errors.New("no such fetch")
)

// maxTracks is the most one link brings: a playlist of a thousand songs is
// fetched whole, a larger one is cut.
const maxTracks = 2000

// what a link names.
type link struct {
	videoID, listID, albumID string
}

func parseLink(raw string) (link, error) {
	if !ytmusicwire.IsLink(raw) {
		return link{}, errBadLink
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return link{}, errBadLink
	}
	q := u.Query()
	var l link
	switch {
	case strings.EqualFold(u.Hostname(), "youtu.be"):
		l.videoID = strings.Trim(u.Path, "/")
	case strings.HasPrefix(u.Path, "/shorts/"):
		l.videoID = strings.TrimPrefix(u.Path, "/shorts/")
	case strings.HasPrefix(u.Path, "/browse/MPREb_"):
		l.albumID = strings.TrimPrefix(u.Path, "/browse/")
	case u.Path == "/watch":
		l.videoID = q.Get("v") // a track, even when shared from a list
	case u.Path == "/playlist":
		l.listID = q.Get("list")
	}
	valid := func(s string) bool {
		if s == "" || len(s) > 64 {
			return false
		}
		for _, r := range s {
			if !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
				return false
			}
		}
		return true
	}
	switch {
	case l.videoID != "" && valid(l.videoID), l.listID != "" && valid(l.listID), l.albumID != "" && valid(l.albumID):
		return l, nil
	}
	return link{}, errBadLink
}

// refOf names a fetch: the same link, the same fetch.
func refOf(l link) string {
	h := sha256.Sum256([]byte(l.videoID + "|" + l.listID + "|" + l.albumID))
	return hex.EncodeToString(h[:8])
}

type job struct {
	ref  string
	link link
	who  *tvAccount // whose playlists open (viewers.go); nil: public ones only

	mu       sync.Mutex
	name     string
	hasInfo  bool
	size     int64 // estimate until complete
	done     int64
	rate     int64
	complete bool
	files    []ytmusicwire.File
	err      error // set: the fetch failed, and status says why

	cancel context.CancelFunc
	ended  chan struct{}
}

type engine struct {
	dir string
	c   *Client
	acc *accounts

	mu   sync.Mutex
	jobs map[string]*job
	turn chan struct{} // one fetch at a time
	log  func(level, msg string)

	home homeCache // the music page's suggestions, drawn again behind the one served

	viewers *viewers // the listeners' own accounts (ADR 0059)
}

func newEngine(dir string) *engine {
	c := newClient(dir)
	e := &engine{dir: dir, c: c, acc: &accounts{dir: dir, http: c.http}, jobs: map[string]*job{}, turn: make(chan struct{}, 1),
		log: func(string, string) {}}
	c.me.acc = e.acc // the sign-in is read once the server answers (main.go: it seals it)
	e.viewers = &viewers{dir: filepath.Join(dir, viewersFolder), main: e.acc, http: c.http}
	return e
}

func (e *engine) folder(ref string) string { return filepath.Join(e.dir, ytmusicwire.Folder, ref) }

func (e *engine) add(in ytmusicwire.AddRequest) (ytmusicwire.Status, error) {
	l, err := parseLink(in.Link)
	if err != nil {
		return ytmusicwire.Status{}, err
	}
	ref := refOf(l)
	var who *tvAccount
	if l.listID != "" { // a playlist may be an account's own: whose download it is
		if who = e.whose(in.Viewer, in.Guest, false); who != nil {
			// The same link is another list for another account: a guest
			// never joins the download of an account's own list.
			h := sha256.Sum256([]byte(ref + "|" + who.key))
			ref = hex.EncodeToString(h[:8])
		}
	}
	e.mu.Lock()
	j, ok := e.jobs[ref]
	if !ok {
		ctx, cancel := context.WithCancel(context.Background())
		j = &job{ref: ref, link: l, who: who, cancel: cancel, ended: make(chan struct{})}
		e.jobs[ref] = j
		go e.run(ctx, j)
	}
	e.mu.Unlock()
	return j.status(), nil
}

func (e *engine) status(ref string) (ytmusicwire.Status, error) {
	e.mu.Lock()
	j, ok := e.jobs[ref]
	e.mu.Unlock()
	if !ok {
		return ytmusicwire.Status{}, errUnknown
	}
	st := j.status()
	j.mu.Lock()
	err := j.err
	j.mu.Unlock()
	if err != nil {
		// Said once: the server gives up or comes back with the link.
		e.mu.Lock()
		delete(e.jobs, ref)
		e.mu.Unlock()
		return st, err
	}
	return st, nil
}

func (e *engine) stop(ref string, erase bool) error {
	e.mu.Lock()
	j, ok := e.jobs[ref]
	delete(e.jobs, ref)
	e.mu.Unlock()
	if ok {
		j.cancel()
		<-j.ended
	}
	if erase && len(ref) == 16 && strings.Trim(ref, "0123456789abcdef") == "" {
		return os.RemoveAll(e.folder(ref))
	}
	return nil
}

func (e *engine) close() {
	e.mu.Lock()
	jobs := e.jobs
	e.jobs = map[string]*job{}
	e.mu.Unlock()
	for _, j := range jobs {
		j.cancel()
		<-j.ended
	}
}

func (j *job) status() ytmusicwire.Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	return ytmusicwire.Status{Ref: j.ref, Name: j.name, HasInfo: j.hasInfo, Size: max(j.size, j.done), Done: j.done, Rate: j.rate,
		Complete: j.complete, Files: append([]ytmusicwire.File(nil), j.files...)}
}

func (j *job) fail(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.err = err
}

// run fetches a link's tracks, one after the other.
func (e *engine) run(ctx context.Context, j *job) {
	defer close(j.ended)
	select {
	case e.turn <- struct{}{}:
		defer func() { <-e.turn }()
	case <-ctx.Done():
		return
	}
	name, tracks, albumCover, err := e.resolve(as(ctx, j.who), j.link) // the sound stays the module's own account's
	if err != nil {
		if ctx.Err() == nil {
			j.fail(err)
		}
		return
	}
	j.mu.Lock()
	j.name, j.hasInfo, j.size = name, true, estimate(tracks, e.c.signedIn())
	j.mu.Unlock()
	seen := &albums{byID: map[string]*Album{}, covers: map[string][]byte{}}
	for _, t := range tracks { // an album link: its page is already read
		if t.AlbumID != "" && t.Number > 0 && seen.byID[t.AlbumID] == nil && j.link.albumID == t.AlbumID {
			a := Album{BrowseID: t.AlbumID, Title: t.Album, Artist: t.AlbumArtist, Year: t.Year, Cover: albumCover, Tracks: tracks}
			seen.byID[t.AlbumID] = &a
		}
	}
	var files []ytmusicwire.File
	var refused []string
	var lastErr error
	for i := range tracks {
		t := &tracks[i]
		f, err := e.fetchTrack(ctx, j, t, seen)
		if ctx.Err() != nil {
			return
		}
		var r *errRefused
		switch {
		case err == nil:
			files = append(files, f)
		case errors.As(err, &r):
			refused = append(refused, t.Title+" : "+r.reason)
			e.log("info", fmt.Sprintf("titre %s laissé : %s", t.VideoID, r.reason))
		default:
			lastErr = err
			e.log("warn", fmt.Sprintf("titre %s : %v", t.VideoID, err))
		}
	}
	switch {
	case lastErr != nil:
		// Something passed that may pass later: the server asks again, and
		// what is already here stays.
		j.fail(lastErr)
		return
	case len(files) == 0 && len(refused) > 0:
		j.fail(&errRefused{refused[0]})
		return
	}
	var size int64
	for _, f := range files {
		size += f.Size
	}
	j.mu.Lock()
	j.files, j.size, j.done, j.rate, j.complete = files, size, size, 0, true
	j.mu.Unlock()
}

// resolve says which tracks a link names, what the fetch is called, and the
// album's cover for an album link.
func (e *engine) resolve(ctx context.Context, l link) (string, []Track, string, error) {
	switch {
	case l.albumID != "":
		a, err := e.c.albumOf(ctx, l.albumID)
		if err != nil {
			return "", nil, "", err
		}
		return a.Title, a.Tracks, a.Cover, nil
	case l.listID != "":
		// The account's own lists (its liked songs, its private playlists)
		// only open to the TV client, and to whose download it is.
		if whoOf(ctx) != nil {
			if title, items, err := e.c.tvList(ctx, "VL"+l.listID, maxTracks); err == nil && len(items) > 0 {
				tracks := make([]Track, len(items))
				for i, it := range items {
					tracks[i] = Track{VideoID: it.ID, Title: it.Title, Artist: it.Artist}
				}
				if title == "" && l.listID == "LM" {
					title = "Titres aimés"
				}
				return title, tracks, "", nil
			}
		}
		title, tracks, err := e.c.playlistOf(ctx, l.listID, maxTracks)
		if err != nil {
			return "", nil, "", err
		}
		if len(tracks) == 0 {
			return "", nil, "", &errRefused{"cette playlist est vide"}
		}
		if title == "" {
			title = tracks[0].Album // an album's own playlist (OLAK5uy_…)
		}
		return title, tracks, "", nil
	default:
		t, err := e.c.trackOf(ctx, l.videoID)
		if err != nil {
			t = Track{VideoID: l.videoID} // the player will tell its title
		}
		return t.Title, []Track{t}, "", nil
	}
}

// estimate is what the tracks may weigh, before their streams are known.
func estimate(tracks []Track, premium bool) int64 {
	rate := int64(17_000) // bytes per second: Opus at 136 kb/s
	if premium {
		rate = 34_000 // at 270 kb/s
	}
	var n int64
	for _, t := range tracks {
		s := int64(t.Seconds)
		if s <= 0 {
			s = 240
		}
		n += s * rate
	}
	return n
}

// signedIn: the module's own account is signed in.
func (c *Client) signedIn() bool { return c.me.signedIn() }

// fetchTrack brings one track into the fetch's folder, tagged. One already
// there, whole, is kept as it is.
func (e *engine) fetchTrack(ctx context.Context, j *job, t *Track, seen *albums) (ytmusicwire.File, error) {
	if t.AlbumID == "" || t.Number == 0 {
		e.complete(ctx, t, seen)
	}
	var a Audio
	var err error
	for try := 0; try < 3; try++ {
		if a, err = e.c.audio(ctx, t.VideoID); err == nil || ctx.Err() != nil {
			break
		}
		var r *errRefused
		if errors.As(err, &r) {
			return ytmusicwire.File{}, err
		}
		select {
		case <-time.After(time.Duration(try+1) * 5 * time.Second):
		case <-ctx.Done():
			return ytmusicwire.File{}, ctx.Err()
		}
	}
	if err != nil {
		return ytmusicwire.File{}, err
	}
	if t.Title == "" {
		t.Title = a.Title
	}
	if t.Artist == "" {
		t.Artist = a.Author
	}
	if t.AlbumID == "" { // a video: its title says more than the song's
		t.Artist = videoArtist(t.Artist)
		t.Title = videoTitle(t.Title, t.Artist)
	}
	if t.Album == "" { // a video: a single of its own
		t.Album = t.Title
	}
	if t.AlbumArtist == "" {
		t.AlbumArtist = t.Artist
	}
	rel := relPath(*t)
	final := filepath.Join(e.folder(j.ref), filepath.FromSlash(rel))
	if st, err := os.Stat(final); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		j.add(st.Size(), 0)
		return ytmusicwire.File{Path: j.ref + "/" + rel, Size: st.Size()}, nil
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return ytmusicwire.File{}, err
	}
	cover := e.cover(ctx, *t, seen)
	tags := map[string]string{"title": t.Title, "artist": t.Artist, "album": t.Album, "albumartist": t.AlbumArtist, "date": t.Year,
		"comment": "YouTube " + t.VideoID,
		// What the server knows a song by, so none comes twice (ADR 0051).
		"youtube": t.VideoID}
	if t.Number > 0 {
		tags["tracknumber"] = strconv.Itoa(t.Number)
	}
	part := final + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return ytmusicwire.File{}, err
	}
	pr, pw := io.Pipe()
	start := time.Now()
	var got atomic.Int64
	read := make(chan struct{})
	go func() {
		defer close(read)
		pw.CloseWithError(e.c.read(ctx, a, pw, func(n int64) {
			sum := got.Add(n)
			j.add(n, sum*int64(time.Second)/max(int64(time.Since(start)), 1))
		}))
	}()
	err = WebmToOgg(pr, out, tags, cover, "image/jpeg")
	pr.CloseWithError(err)
	<-read
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(part)
		j.add(-got.Load(), 0)
		return ytmusicwire.File{}, err
	}
	st, err := os.Stat(part)
	if err != nil {
		return ytmusicwire.File{}, err
	}
	if err := os.Rename(part, final); err != nil {
		return ytmusicwire.File{}, err
	}
	// What was counted is the stream; the file differs by a few headers.
	j.add(st.Size()-got.Load(), 0)
	return ytmusicwire.File{Path: j.ref + "/" + rel, Size: st.Size()}, nil
}

func (j *job) add(n, rate int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.done = max(j.done+n, 0)
	j.rate = rate
}

// albums keeps, for one fetch, the album pages read and their covers.
type albums struct {
	byID   map[string]*Album
	covers map[string][]byte
}

func (e *engine) album(ctx context.Context, id string, seen *albums) (*Album, error) {
	if a, ok := seen.byID[id]; ok {
		if a == nil {
			return nil, errors.New("album illisible")
		}
		return a, nil
	}
	a, err := e.c.albumOf(ctx, id)
	if err != nil {
		seen.byID[id] = nil
		return nil, err
	}
	seen.byID[id] = &a
	return &a, nil
}

// complete finds a track's album, its number and year in it, when YouTube
// Music has them: a track named alone, or from a playlist.
func (e *engine) complete(ctx context.Context, t *Track, seen *albums) {
	if t.AlbumID == "" {
		info, err := e.c.trackOf(ctx, t.VideoID)
		if err != nil {
			return
		}
		if t.Title == "" {
			t.Title = info.Title
		}
		if t.Artist == "" {
			t.Artist = info.Artist
		}
		t.AlbumID, t.Year = info.AlbumID, info.Year
		if info.Album != "" {
			t.Album = info.Album
		}
	}
	if t.AlbumID == "" {
		return
	}
	a, err := e.album(ctx, t.AlbumID, seen)
	if err != nil {
		return
	}
	for _, x := range a.Tracks {
		if x.VideoID == t.VideoID {
			t.Number = x.Number
			break
		}
	}
	t.Album, t.AlbumArtist = a.Title, a.Artist
	if a.Year != "" {
		t.Year = a.Year
	}
}

// cover is the album's picture, fetched once per album; a video, which has
// no album, gets its own picture cut square. nil without one.
func (e *engine) cover(ctx context.Context, t Track, seen *albums) []byte {
	if t.AlbumID == "" {
		return e.videoCover(ctx, t.VideoID)
	}
	if b, ok := seen.covers[t.AlbumID]; ok {
		return b
	}
	var b []byte
	if a, err := e.album(ctx, t.AlbumID, seen); err == nil && a.Cover != "" {
		if img, err := e.c.get(ctx, a.Cover, webUA); err == nil && len(img) > 3 && img[0] == 0xFF && img[1] == 0xD8 && len(img) < 8<<20 {
			b = img // JPEG only: that is what the picture block says
		}
	}
	seen.covers[t.AlbumID] = b
	return b
}

// relPath is where a track goes: Artist/Album/NN - Title.opus.
func relPath(t Track) string {
	name := clean(t.Title)
	if t.Number > 0 {
		name = fmt.Sprintf("%02d - %s", t.Number, name)
	}
	return path.Join(clean(t.AlbumArtist), clean(t.Album), name+".opus")
}

// videoArtist is a channel's name as an artist's: without « - Topic » or
// « VEVO » (TeddySwimsVEVO).
func videoArtist(s string) string {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), " - Topic"))
	if t := strings.TrimSuffix(s, "VEVO"); t != s && t != "" {
		s = strings.TrimSpace(t)
	}
	return s
}

// What a video adds to a song's name: « (Official Video) », « [Lyrics] »,
// « | Clip officiel ». A live, a remix, a cover or a version stays.
var (
	videoWords = regexp.MustCompile(`(?i)\b(official|officiel(le)?|video|vid[ée]o|clip|lyrics?|paroles|audio|visuali[sz]er|hd|hq|4k|mv)\b`)
	keptWords  = regexp.MustCompile(`(?i)\b(live|remix|mix|cover|version|acoustic|acoustique|edit|feat|ft|with|avec|session|unplugged|demo|reprise)\b`)
	brackets   = regexp.MustCompile(`\s*[(\[]([^()\[\]]*)[)\]]`)
	guestsSep  = regexp.MustCompile(`(?i)^\s*(?:x|&|,|feat\.?|ft\.?|with|avec|et)\s+`)
)

// videoTitle is the song's name in a video's title: what a video adds left
// out, and « Artist - » before it, its guests kept as « (feat. …) ».
// « Ren X Chinchilla - Chalk Outlines (Official Lyrics Video) » by Ren is
// « Chalk Outlines (feat. Chinchilla) ».
func videoTitle(title, artist string) string {
	s := brackets.ReplaceAllStringFunc(title, func(m string) string {
		in := brackets.FindStringSubmatch(m)[1]
		if videoWords.MatchString(in) && !keptWords.MatchString(in) {
			return ""
		}
		return m
	})
	if i := strings.LastIndex(s, " | "); i > 0 && videoWords.MatchString(s[i:]) && !keptWords.MatchString(s[i:]) {
		s = s[:i]
	}
	guests := ""
	if before, after, ok := strings.Cut(s, " - "); ok && artist != "" && strings.TrimSpace(after) != "" {
		b, a := strings.TrimSpace(before), strings.ToLower(artist)
		if strings.EqualFold(b, artist) {
			s = after
		} else if strings.HasPrefix(strings.ToLower(b), a) {
			if g := guestsSep.ReplaceAllString(b[len(artist):], ""); g != b[len(artist):] && strings.TrimSpace(g) != "" {
				s, guests = after, strings.TrimSpace(g)
			}
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	if guests != "" && !strings.Contains(strings.ToLower(s), "feat") {
		s += " (feat. " + guests + ")"
	}
	if s == "" {
		return strings.TrimSpace(title)
	}
	return s
}

// clean makes a name a file can have, on any system the library may sit on.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 || r == 0x7f {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(strings.TrimSpace(s), ".")
	for len(s) > 150 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	if s == "" {
		return "_"
	}
	return s
}

// videoCover is a video's picture, the middle of it cut square, as the cover
// of the single it becomes: the large one when YouTube has it, else the
// small one, whose black bands are left out.
func (e *engine) videoCover(ctx context.Context, videoID string) []byte {
	for _, size := range []string{"maxresdefault", "hqdefault"} {
		raw, err := e.c.get(ctx, "https://i.ytimg.com/vi/"+videoID+"/"+size+".jpg", webUA)
		if err != nil || len(raw) > 8<<20 {
			continue
		}
		if b := squareJPEG(raw, size == "hqdefault"); b != nil {
			return b
		}
	}
	return nil
}

// squareJPEG cuts the middle square of a JPEG. banded: a 4:3 picture holding
// a 16:9 one between black bands, which are cut off first.
func squareJPEG(raw []byte, banded bool) []byte {
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	r := img.Bounds()
	if banded {
		inner := r.Dx() * 9 / 16
		if pad := (r.Dy() - inner) / 2; pad > 0 {
			r = image.Rect(r.Min.X, r.Min.Y+pad, r.Max.X, r.Max.Y-pad)
		}
	}
	side := min(r.Dx(), r.Dy())
	if side < 90 {
		return nil
	}
	x, y := r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2
	sq := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(sq, sq.Bounds(), img, image.Pt(x, y), draw.Src)
	var out bytes.Buffer
	if jpeg.Encode(&out, sq, &jpeg.Options{Quality: 90}) != nil {
		return nil
	}
	return out.Bytes()
}
