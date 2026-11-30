package downloads

// Passing songs (ADR 0051): the songs YouTube Music's chaining plays after
// the one the listener chose. The module fetches them as it fetches a
// download, and the server takes the file in with the same checks, but keeps
// it out of every library: in <incoming>/passage/<video id>.opus, read by the
// player from there, erased a month after it was last played. « Add to my
// music » downloads it for good.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

const (
	passageLife    = 30 * 24 * time.Hour
	passageMaxSize = 60 << 20 // one song
	passageMaxAll  = 4 << 30  // the whole folder, oldest out first
	passageWait    = 10 * time.Minute
	// passageJobs bounds the songs fetched at once, for all accounts: one
	// asked past it is answered "coming" and starts at a later ask, when one
	// has ended (audit V1, zone 4).
	passageJobs = 4
)

var rePassage = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

// PassageState is where a passing song stands.
type PassageState struct {
	State    string  `json:"state"` // coming, ready, failed
	Progress float64 `json:"progress"`
	Error    string  `json:"error,omitempty"`
}

type passageJob struct {
	progress float64
	err      string
}

type passageSet struct {
	mu    sync.Mutex
	jobs  map[string]*passageJob
	swept time.Time
	songs map[string]PassageSong // read once from their file
}

// PassageSong is what a passing song's file says of itself.
type PassageSong struct {
	Title, Artist string
	Duration      time.Duration
	Codec         string
	Channels      int
}

var errPassageID = &Error{"ytmusic_bad_request", 400, "not a YouTube video id"}

func (s *Service) passageDir() string { return filepath.Join(s.o.Incoming, "passage") }

// PassageFile is the file of a passing song that is here, marked as played
// now (what keeps it a month more).
func (s *Service) PassageFile(videoID string) (string, bool) {
	if !rePassage.MatchString(videoID) {
		return "", false
	}
	p := filepath.Join(s.passageDir(), videoID+".opus")
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	return p, true
}

// PassageSongOf reads what a passing song that is here says of itself: its
// title and artist, its length. Read once, then kept.
func (s *Service) PassageSongOf(ctx context.Context, videoID string) (PassageSong, bool) {
	s.passages.mu.Lock()
	if song, ok := s.passages.songs[videoID]; ok {
		s.passages.mu.Unlock()
		return song, true
	}
	s.passages.mu.Unlock()
	if !rePassage.MatchString(videoID) || s.o.Probe == nil {
		return PassageSong{}, false
	}
	root, err := storage.OpenRoot(s.passageDir())
	if err != nil {
		return PassageSong{}, false
	}
	defer root.Close()
	a, err := s.o.Probe.Probe(ctx, root, videoID+".opus")
	if err != nil {
		return PassageSong{}, false
	}
	song := PassageSong{Title: a.Tags["title"], Artist: a.Tags["artist"], Duration: a.Duration}
	for _, st := range a.Streams {
		if st.Kind == ma.Audio {
			song.Codec, song.Channels = st.Codec, st.Channels
			break
		}
	}
	s.passages.mu.Lock()
	if s.passages.songs == nil {
		s.passages.songs = map[string]PassageSong{}
	}
	if len(s.passages.songs) > 2000 { // a month of songs; then read again
		clear(s.passages.songs)
	}
	s.passages.songs[videoID] = song
	s.passages.mu.Unlock()
	return song, true
}

// Passage brings a passing song here, or says how far it is.
func (s *Service) Passage(videoID string) (PassageState, error) {
	if !rePassage.MatchString(videoID) {
		return PassageState{}, errPassageID
	}
	m := s.ytmusicProgram()
	if m == nil {
		return PassageState{}, errYTMusic
	}
	s.sweepPassages()
	if _, ok := s.PassageFile(videoID); ok {
		return PassageState{State: "ready", Progress: 1}, nil
	}
	ps := &s.passages
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.jobs == nil {
		ps.jobs = map[string]*passageJob{}
	}
	if j := ps.jobs[videoID]; j != nil {
		if j.err != "" {
			delete(ps.jobs, videoID) // said once; asked again, tried again
			return PassageState{State: "failed", Error: j.err}, nil
		}
		return PassageState{State: "coming", Progress: j.progress}, nil
	}
	running := 0
	for _, o := range ps.jobs {
		if o.err == "" {
			running++
		}
	}
	if running >= passageJobs {
		return PassageState{State: "coming"}, nil
	}
	j := &passageJob{}
	ps.jobs[videoID] = j
	go s.fetchPassage(m, videoID, j)
	return PassageState{State: "coming"}, nil
}

func (s *Service) fetchPassage(m *YTMusicModule, videoID string, j *passageJob) {
	ctx, cancel := context.WithTimeout(context.Background(), passageWait)
	defer cancel()
	err := s.takePassage(ctx, m, videoID, j)
	ps := &s.passages
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if err != nil {
		s.log.Warn("ytmusic: passing song", "video", videoID, "error", err)
		j.err = err.Error()
		var je *jobs.JobError
		if errors.As(err, &je) {
			j.err = je.Message
		}
		return
	}
	delete(ps.jobs, videoID)
}

func (s *Service) takePassage(ctx context.Context, m *YTMusicModule, videoID string, j *passageJob) error {
	link := "https://music.youtube.com/watch?v=" + videoID
	var st ytmusicwire.Status
	if err := m.Call(ctx, ytmusicwire.MethodAdd, ytmusicwire.AddRequest{Link: link}, &st); err != nil {
		return ytmusicWire.err(err)
	}
	// The module's own copy goes, whatever happens: the server keeps its own.
	defer func() {
		_ = m.Call(context.WithoutCancel(ctx), ytmusicwire.MethodStop, ytmusicwire.RefRequest{Ref: st.Ref, Delete: true}, nil)
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for !st.Complete {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if err := m.Call(ctx, ytmusicwire.MethodStatus, ytmusicwire.RefRequest{Ref: st.Ref}, &st); err != nil {
			return ytmusicWire.err(err)
		}
		if st.Size > 0 {
			s.passages.mu.Lock()
			j.progress = min(0.99, float64(st.Done)/float64(st.Size))
			s.passages.mu.Unlock()
		}
	}
	if len(st.Files) == 0 {
		return &Error{"ytmusic_refused", 404, "YouTube gave no song for this link"}
	}
	f := st.Files[0]
	if f.Size <= 0 || f.Size > passageMaxSize {
		return &Error{"ytmusic_refused", 404, "not one song"}
	}
	// The same checks as a download's: in the module's folder, a plain file
	// of the announced size, named once.
	tmp, err := s.claim(filepath.Join(m.DataDir(), ytmusicwire.Folder), f, id.New(), 0)
	if err != nil {
		return err
	}
	if _, err := s.checkMedia(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.MkdirAll(s.passageDir(), 0o750); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, filepath.Join(s.passageDir(), videoID+".opus"))
}

// sweepPassages erases songs not played for a month, and the oldest past
// the folder's size, at most once an hour.
func (s *Service) sweepPassages() {
	ps := &s.passages
	ps.mu.Lock()
	if time.Since(ps.swept) < time.Hour {
		ps.mu.Unlock()
		return
	}
	ps.swept = time.Now()
	ps.mu.Unlock()
	entries, err := os.ReadDir(s.passageDir())
	if err != nil {
		return
	}
	type file struct {
		path string
		at   time.Time
		size int64
	}
	var files []file
	var all int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || e.Name() == playsFile {
			continue // the listens' counts stay
		}
		p := filepath.Join(s.passageDir(), e.Name())
		if time.Since(info.ModTime()) > passageLife {
			_ = os.Remove(p)
			continue
		}
		files = append(files, file{p, info.ModTime(), info.Size()})
		all += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, f := range files {
		if all <= passageMaxAll {
			break
		}
		if err := os.Remove(f.path); err == nil || errors.Is(err, fs.ErrNotExist) {
			all -= f.size
		}
	}
}

// sameLength: how far two lengths of one song may be. A single and its
// album's track differ by a second or two; a live or a long version by more.
const sameLength = 5 * time.Second

// sameSong finds a song already in the library: the same YouTube video
// (its "youtube" tag), the same artist's song of the same title and length
// (a single and the album it is on, not a live of it), or a file at the very
// path it would take. file is the song just fetched.
func (s *Service) sameSong(ctx context.Context, lib id.ID, src *library.Source, folder, name, file string, tags map[string]string) (string, *library.Source, bool) {
	if s.o.FileWithTags != nil {
		type ask struct {
			want   map[string]string
			length bool // the same only at the same length
		}
		var asks []ask
		if v := tags["youtube"]; v != "" {
			asks = append(asks, ask{want: map[string]string{"youtube": v}})
		}
		if title := tags["title"]; title != "" {
			for _, artist := range []string{tags["artist"], tags["album_artist"]} {
				if artist != "" {
					asks = append(asks, ask{want: map[string]string{"title": title, "artist": artist}, length: true})
				}
			}
		}
		mine := time.Duration(-1) // read when first needed; 0: unknown
		for _, a := range asks {
			var near int64
			if a.length {
				if mine < 0 {
					mine = s.lengthOf(ctx, file)
				}
				near = mine.Milliseconds()
			}
			sid, rel, ms, ok, err := s.o.FileWithTags(ctx, lib, a.want, near)
			if err != nil {
				s.log.WarnContext(ctx, "download: song already there?", "error", err)
				break
			}
			if !ok {
				continue
			}
			if a.length && mine > 0 && ms > 0 && (mine-time.Duration(ms)*time.Millisecond).Abs() > sameLength {
				continue // another version of it
			}
			if where := s.sourceOf(ctx, lib, sid); where != nil {
				return rel, where, true
			}
		}
	}
	var segs []string
	for _, seg := range strings.Split(folder, "/") {
		if seg = storage.SafeName(seg); seg != "" {
			segs = append(segs, seg)
		}
	}
	rel := strings.Join(append(segs, storage.SafeName(name)), "/")
	if st, err := os.Lstat(filepath.Join(src.Root, filepath.FromSlash(rel))); err == nil && st.Mode().IsRegular() {
		return rel, src, true
	}
	return "", nil, false
}

// lengthOf is how long a fetched song plays, 0 when it cannot be told.
func (s *Service) lengthOf(ctx context.Context, file string) time.Duration {
	if s.o.Probe == nil || file == "" {
		return 0
	}
	root, err := storage.OpenRoot(filepath.Dir(file))
	if err != nil {
		return 0
	}
	defer root.Close()
	a, err := s.o.Probe.Probe(ctx, root, filepath.Base(file))
	if err != nil {
		return 0
	}
	return a.Duration
}

func (s *Service) sourceOf(ctx context.Context, lib, sourceID id.ID) *library.Source {
	all, err := s.o.Libraries.All(ctx)
	if err != nil {
		return nil
	}
	for _, l := range all {
		if l.ID != lib {
			continue
		}
		for i := range l.Sources {
			if l.Sources[i].ID == sourceID && l.Sources[i].State == storage.Online {
				return &l.Sources[i]
			}
		}
	}
	return nil
}

// PassageStatus says whether a passing song is here, or failed to come,
// without starting it nor forgetting the failure (the music queue, ADR 0057).
func (s *Service) PassageStatus(videoID string) (ready, failed bool) {
	if _, ok := s.PassageFile(videoID); ok {
		return true, false
	}
	ps := &s.passages
	ps.mu.Lock()
	defer ps.mu.Unlock()
	j := ps.jobs[videoID]
	return false, j != nil && j.err != ""
}
