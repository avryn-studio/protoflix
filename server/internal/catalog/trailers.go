package catalog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Sources of a trailer.
const (
	TrailerLocal   = "local"
	TrailerYouTube = "youtube"
)

// Trailer as stored. Internal: it holds the location of a local file.
type Trailer struct {
	ID, ItemID          id.ID
	Kind, Source, Name  string
	Language, YouTube   string
	Official            bool
	Position            int
	FileID              id.ID
	SourceRoot, RelPath string
	Present, Online     bool
	MTime, Size         int64
	Container           string
	Duration            time.Duration
	Streams             []ma.Stream
}

// LocalTrailer is the link of a file to the work it presents.
type LocalTrailer struct {
	FileID, ItemID id.ID
	Kind, Name     string
}

// LocalFile is a file of a library, as linking trailers needs it.
type LocalFile struct {
	FileID, SourceID id.ID
	RootID           id.ID // works only
	RelPath          string
}

// VideoRef is a work to ask the provider about.
type VideoRef struct {
	ItemID     id.ID
	Kind       Kind
	ExternalID string
}

// TrailerStore persists trailers.
type TrailerStore interface {
	// TrailersOf returns the trailers of a work.
	TrailersOf(ctx context.Context, itemID id.ID) ([]Trailer, error)
	// TrailerFiles returns the extras present in a library, and its works' files.
	TrailerFiles(ctx context.Context, libraryID id.ID) (extras, works []LocalFile, err error)
	// ReplaceLocalTrailers makes links the local trailers of the library.
	ReplaceLocalTrailers(ctx context.Context, libraryID id.ID, links []LocalTrailer, now time.Time) error
	// VideosToAsk lists the works never asked or asked before the given time,
	// or matched to something else since.
	VideosToAsk(ctx context.Context, libraryID id.ID, provider string, before time.Time, limit int) ([]VideoRef, error)
	// ReplaceVideos replaces what the provider said about a work.
	ReplaceVideos(ctx context.Context, ref VideoRef, provider string, videos []metadata.Video, now time.Time) error
}

// TrailerView is a trailer as clients see it (Trailer in the contract).
type TrailerView struct {
	ID         string  `json:"id"`
	Source     string  `json:"source"`
	Type       string  `json:"type"`
	Language   *string `json:"language"`
	Name       string  `json:"name"`
	Official   bool    `json:"official"`
	YouTubeKey string  `json:"youtube_key,omitempty"`
	StreamURL  string  `json:"stream_url,omitempty"`
	Container  string  `json:"container,omitempty"`
	VideoCodec string  `json:"video_codec,omitempty"`
	AudioCodec string  `json:"audio_codec,omitempty"`
	DurationMs int64   `json:"duration_ms,omitempty"`
}

// TrailerOptions wires trailers into the catalogue.
type TrailerOptions struct {
	Store TrailerStore
	// Languages lists what p prefers, most wanted first.
	Languages func(ctx context.Context, p identity.Principal) []string
	// ExternalAllowed: a provider is set up and the administrator allows its videos.
	ExternalAllowed func() bool
}

// EnableTrailers makes the trailers of works available.
func (s *Service) EnableTrailers(o TrailerOptions) { s.trailers = o }

func (s *Service) trailersOf(ctx context.Context, p identity.Principal, it Item) ([]TrailerView, error) {
	out := []TrailerView{}
	if s.trailers.Store == nil || (it.Kind != Movie && it.Kind != Series) {
		return out, nil
	}
	list, err := s.trailers.Store.TrailersOf(ctx, it.ID)
	if err != nil {
		return nil, err
	}
	var langs []string
	if s.trailers.Languages != nil && len(list) > 1 {
		for _, l := range s.trailers.Languages(ctx, p) {
			if l = shortLanguage(l); l != "" && !slices.Contains(langs, l) {
				langs = append(langs, l)
			}
		}
	}
	external := s.trailers.ExternalAllowed != nil && s.trailers.ExternalAllowed()
	item := id.Encode(id.Item, it.ID)
	for _, t := range list {
		v := TrailerView{ID: id.Encode(id.Trailer, t.ID), Source: t.Source, Type: t.Kind, Name: t.Name, Official: t.Official}
		switch t.Source {
		case TrailerYouTube:
			if !external {
				continue
			}
			v.YouTubeKey = t.YouTube
			if t.Language != "" {
				l := t.Language
				v.Language = &l
			}
		case TrailerLocal:
			if !t.Present || !t.Online {
				continue
			}
			v.StreamURL = "/api/v1/items/" + item + "/trailers/" + v.ID + "/file"
			v.Container, v.DurationMs = t.Container, t.Duration.Milliseconds()
			for _, st := range t.Streams {
				switch {
				case st.Kind == ma.Video && v.VideoCodec == "":
					v.VideoCodec = st.Codec
				case st.Kind == ma.Audio && v.AudioCodec == "":
					v.AudioCodec = st.Codec
					if l := shortLanguage(st.Language); l != "" {
						v.Language = &l
					}
				}
			}
		}
		out = append(out, v)
	}
	sortTrailers(out, langs)
	return out, nil
}

// sortTrailers: the viewer's languages first; at equal language, a file before
// a video, a trailer before a teaser. Otherwise the provider's order stands.
func sortTrailers(out []TrailerView, langs []string) {
	rank := func(v TrailerView) int {
		if v.Language != nil {
			if i := slices.Index(langs, *v.Language); i >= 0 {
				return i
			}
		}
		return len(langs)
	}
	source := func(v TrailerView) int {
		if v.Source == TrailerLocal {
			return 0
		}
		return 1
	}
	kind := func(v TrailerView) int { return slices.Index([]string{"trailer", "teaser", "clip"}, v.Type) }
	slices.SortStableFunc(out, func(a, b TrailerView) int {
		for _, d := range []int{rank(a) - rank(b), source(a) - source(b), kind(a) - kind(b)} {
			if d != 0 {
				return d
			}
		}
		return 0
	})
}

// TrailerFile is a local trailer, ready to serve.
type TrailerFile struct {
	File        *os.File
	ContentType string
	ModTime     time.Time
	ETag        string
}

var trailerTypes = map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mkv": "video/x-matroska",
	".mov": "video/quicktime", ".avi": "video/x-msvideo", ".ts": "video/mp2t", ".m2ts": "video/mp2t"}

// OpenTrailer opens a local trailer of a work p may see.
func (s *Service) OpenTrailer(ctx context.Context, p identity.Principal, itemID, trailerID id.ID) (TrailerFile, error) {
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return TrailerFile{}, err
	}
	if s.trailers.Store == nil {
		return TrailerFile{}, ErrNotFound
	}
	list, err := s.trailers.Store.TrailersOf(ctx, it.ID)
	if err != nil {
		return TrailerFile{}, err
	}
	i := slices.IndexFunc(list, func(t Trailer) bool { return t.ID == trailerID && t.Source == TrailerLocal })
	if i < 0 {
		return TrailerFile{}, ErrNotFound
	}
	t := list[i]
	if !t.Online {
		return TrailerFile{}, ErrStorageOffline
	}
	if !t.Present {
		return TrailerFile{}, ErrMediaUnavailable
	}
	root, err := storage.OpenRoot(t.SourceRoot)
	if err != nil {
		return TrailerFile{}, ErrStorageOffline
	}
	defer root.Close()
	f, err := root.Open(t.RelPath)
	if err != nil {
		return TrailerFile{}, ErrMediaUnavailable
	}
	ct := trailerTypes[strings.ToLower(path.Ext(t.RelPath))]
	if ct == "" {
		ct = "application/octet-stream"
	}
	return TrailerFile{File: f, ContentType: ct, ModTime: time.UnixMilli(t.MTime).UTC(),
		ETag: fmt.Sprintf(`"%x-%x-%x"`, t.FileID.Bytes()[10:], t.Size, t.MTime)}, nil
}

// shortLanguage gives the two letters of a language tag, "" when unknown.
func shortLanguage(tag string) string {
	tag = strings.ToLower(tag)
	if i := strings.IndexAny(tag, "-_"); i > 0 {
		tag = tag[:i]
	}
	long, ok := sidecarLanguages[tag]
	if !ok {
		if len(tag) == 2 && tag[0] >= 'a' && tag[0] <= 'z' && tag[1] >= 'a' && tag[1] <= 'z' {
			return tag
		}
		return ""
	}
	// The first in order, whatever the map's: "fr" before the "vf" of file names.
	short := ""
	for k, v := range sidecarLanguages {
		if v == long && len(k) == 2 && (short == "" || k < short) {
			short = k
		}
	}
	return short
}

// linkTrailers finds the work each trailer file of a library presents.
func (d *Identifier) linkTrailers(ctx context.Context, libraryID id.ID) error {
	store, ok := d.store.(TrailerStore)
	if !ok {
		return nil
	}
	extras, works, err := store.TrailerFiles(ctx, libraryID)
	if err != nil {
		return err
	}
	return store.ReplaceLocalTrailers(ctx, libraryID, TrailerLinks(extras, works), d.now().UTC().Truncate(time.Millisecond))
}

// TrailerLinks places trailer files. "Dune-trailer.mp4" goes with the
// "Dune.mkv" beside it. Failing that, a file in a work's own folder goes with
// that work. A folder of several works says nothing, so nothing is guessed.
func TrailerLinks(extras, works []LocalFile) []LocalTrailer {
	out := []LocalTrailer{}
	for _, x := range extras {
		kind := naming.TrailerKind(x.RelPath)
		if kind == "" {
			continue
		}
		root, ok := trailerWork(x, works)
		if !ok {
			continue
		}
		out = append(out, LocalTrailer{FileID: x.FileID, ItemID: root, Kind: kind, Name: naming.TrailerName(x.RelPath)})
	}
	return out
}

func trailerWork(x LocalFile, works []LocalFile) (id.ID, bool) {
	dir := naming.TrailerFolder(x.RelPath)
	stem := strings.ToLower(naming.TrailerStem(x.RelPath))
	var inside []id.ID
	for _, w := range works {
		if w.SourceID != x.SourceID {
			continue
		}
		wdir, file := path.Split(w.RelPath)
		base := strings.ToLower(strings.TrimSuffix(file, path.Ext(file)))
		if stem != "" && strings.TrimSuffix(wdir, "/") == dir && (base == stem || strings.HasPrefix(base, stem+" - ")) {
			return w.RootID, true
		}
		if dir != "" && strings.HasPrefix(w.RelPath, dir+"/") && !slices.Contains(inside, w.RootID) {
			inside = append(inside, w.RootID)
		}
	}
	if len(inside) == 1 {
		return inside[0], true
	}
	return id.Nil, false
}

// Provider videos.
const (
	videosAgain = 30 * 24 * time.Hour
	videosBatch = 200
	maxVideos   = 8
)

var youtubeKey = regexp.MustCompile(`^[A-Za-z0-9_-]{6,32}$`)

// SyncVideos asks the provider about the works of a library not asked
// recently. It stops at the provider's first failure: what is done stays done.
func (m *Matcher) SyncVideos(ctx context.Context, p metadata.VideoProvider, store TrailerStore, libraryID id.ID) (int, error) {
	n := 0
	for {
		now := m.now().UTC().Truncate(time.Millisecond)
		refs, err := store.VideosToAsk(ctx, libraryID, p.Name(), now.Add(-videosAgain), videosBatch)
		if err != nil || len(refs) == 0 {
			return n, err
		}
		for _, ref := range refs {
			videos, err := p.Videos(ctx, mkind(ref.Kind), ref.ExternalID)
			if err != nil && !errors.Is(err, metadata.ErrNotFound) {
				return n, err
			}
			if err := store.ReplaceVideos(ctx, ref, p.Name(), cleanVideos(videos), now); err != nil {
				return n, err
			}
			n++
		}
	}
}

// cleanVideos keeps what can safely go into the player's address, and a few.
func cleanVideos(in []metadata.Video) []metadata.Video {
	out := []metadata.Video{}
	for _, v := range in {
		if !youtubeKey.MatchString(v.Key) || (v.Kind != "trailer" && v.Kind != "teaser") {
			continue
		}
		if slices.ContainsFunc(out, func(o metadata.Video) bool { return o.Key == v.Key }) {
			continue
		}
		v.Language = shortLanguage(v.Language)
		if v.Name = strings.TrimSpace(v.Name); v.Name == "" {
			v.Name = "Bande-annonce"
		}
		if utf8.RuneCountInString(v.Name) > 200 {
			v.Name = string([]rune(v.Name)[:200])
		}
		if out = append(out, v); len(out) == maxVideos {
			break
		}
	}
	return out
}
