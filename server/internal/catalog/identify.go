package catalog

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/catalog/nfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// IdentifyStore persists identification.
type IdentifyStore interface {
	// ToIdentify lists pending files; analysedOnly leaves those not yet analysed.
	ToIdentify(ctx context.Context, sourceID id.ID, analysedOnly bool, limit int) ([]FileRef, error)
	MarkFile(ctx context.Context, fileID id.ID, state IdentifyState, now time.Time) error
	// Link finds or creates the chain of items, the edition and the
	// version (an identical file already there makes the file a copy of
	// its version), records the metadata and links the file, in one
	// transaction.
	Link(ctx context.Context, r LinkRequest) error
}

// SourceInfo is what identification needs to know about a source.
type SourceInfo struct {
	ID          id.ID
	LibraryID   id.ID
	LibraryKind string // movies, series, personal, music
	Root        string
}

// Identifier links the pending files of a source to the catalogue.
type Identifier struct {
	analyses bool
	store    IdentifyStore
	log      *slog.Logger
	now      func() time.Time
}

// IdentifierOptions configure an Identifier.
type IdentifierOptions struct {
	// Analyses: files get analysed here. A track is identified by its tags,
	// so it waits for that.
	Analyses bool
	Logger   *slog.Logger
	Now      func() time.Time
}

// NewIdentifier returns an identifier.
func NewIdentifier(store IdentifyStore, o IdentifierOptions) *Identifier {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Identifier{analyses: o.Analyses, store: store, log: o.Logger, now: o.Now}
}

// IdentifyCounters of one run.
type IdentifyCounters struct {
	Linked       int `json:"linked"`
	Extras       int `json:"extras"`
	Unrecognized int `json:"unrecognized"`
	Artwork      int `json:"artwork"` // images of the library's own added, changed or gone
}

const identifyBatch = 200

// IdentifySource identifies every pending file of a source.
func (d *Identifier) IdentifySource(ctx context.Context, src SourceInfo, progress func(done int)) (IdentifyCounters, error) {
	var c IdentifyCounters
	root, err := storage.OpenRoot(src.Root)
	if err != nil {
		return c, fmt.Errorf("catalog: open source: %w", err)
	}
	defer root.Close()
	nfos := map[string]*nfo.Info{} // per run: tvshow.nfo is read once per series
	for {
		files, err := d.store.ToIdentify(ctx, src.ID, d.analyses && (src.LibraryKind == "music" || src.LibraryKind == "private"), identifyBatch)
		if err != nil {
			return c, err
		}
		if len(files) == 0 {
			if src.LibraryKind == "movies" || src.LibraryKind == "series" {
				err = d.linkTrailers(ctx, src.LibraryID)
				if err == nil {
					c.Artwork, err = d.linkLocalArtwork(ctx, src.LibraryID)
				}
			}
			return c, err
		}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return c, err
			}
			req, state := d.plan(root, src, f, nfos)
			now := d.now().UTC().Truncate(time.Millisecond)
			if state == StateLinked {
				req.Now = now
				if err := d.store.Link(ctx, req); err != nil {
					return c, err
				}
				c.Linked++
			} else {
				if err := d.store.MarkFile(ctx, f.ID, state, now); err != nil {
					return c, err
				}
				if state == StateExtra {
					c.Extras++
				} else {
					c.Unrecognized++
				}
			}
			if progress != nil {
				progress(c.Linked + c.Extras + c.Unrecognized)
			}
		}
	}
}

// plan decides what a file is, reading NFO files next to it.
func (d *Identifier) plan(root *storage.Root, src SourceInfo, f FileRef, nfos map[string]*nfo.Info) (LinkRequest, IdentifyState) {
	req := LinkRequest{FileID: f.ID, LibraryID: src.LibraryID, Size: f.Size, Fingerprint: f.Fingerprint}
	rel := f.RelPath
	if f.Name != "" {
		// Still downloading: its own name says what it is, and nothing lies
		// beside it in .protoflix.
		rel, root = path.Base(strings.ReplaceAll(f.Name, "\\", "/")), nil
	}
	dir, file := path.Split(rel)
	base := strings.TrimSuffix(file, path.Ext(file))
	if src.LibraryKind == "music" || (src.LibraryKind == "private" && audioExt[strings.ToLower(path.Ext(rel))]) {
		return planMusic(req, f)
	}
	if src.LibraryKind != "personal" && src.LibraryKind != "private" && naming.IsExtra(rel) {
		return req, StateExtra
	}
	switch src.LibraryKind {
	case "movies":
		m := naming.ParseMovie(rel)
		m.Title = naming.Shown(m.Title)
		info := d.readNFO(root, nfos, dir+base+".nfo", nfo.Movie)
		if info == nil {
			info = d.readNFO(root, nfos, dir+"movie.nfo", nfo.Movie)
		}
		lvl := Level{Kind: Movie, Title: m.Title}
		lvl.Values = values(SourceFilename, m.Title, m.Year)
		year := m.Year
		if info != nil {
			lvl.Values = append(lvl.Values, nfoValues(info)...)
			lvl.IDs = info.IDs
			if info.Year > 0 {
				year = info.Year
			}
			if info.Title != "" && m.Title == "" {
				lvl.Title = info.Title
			}
		}
		if f.TMDB > 0 && lvl.IDs == nil {
			lvl.IDs = map[string]string{"tmdb": strconv.FormatInt(f.TMDB, 10)}
		}
		lvl.Key = topKey(lvl.Title, year)
		req.Chain, req.Edition = []Level{lvl}, m.Edition
		return req, StateLinked

	case "series":
		e, ok := naming.ParseEpisode(rel)
		if !ok {
			return req, StateUnrecognized
		}
		e.Series = naming.Shown(e.Series)
		show := Level{Kind: Series, Title: e.Series, Values: values(SourceFilename, e.Series, e.SeriesYear)}
		year := e.SeriesYear
		if e.SeriesDir != "" {
			if info := d.readNFO(root, nfos, e.SeriesDir+"/tvshow.nfo", nfo.TVShow); info != nil {
				show.Values = append(show.Values, nfoValues(info)...)
				show.IDs = info.IDs
				if info.Year > 0 && year == 0 {
					year = info.Year
				}
			}
		}
		if f.TMDB > 0 && show.IDs == nil {
			show.IDs = map[string]string{"tmdb": strconv.FormatInt(f.TMDB, 10)}
		}
		show.Key = topKey(show.Title, year)
		season := Level{Kind: Season, Index: e.Season, Title: seasonTitle(e.Season)}
		ep := Level{Kind: Episode, Index: e.Episode, Title: episodeTitle(e.Episode)}
		ep.Values = values(SourceFilename, e.Title, 0)
		if info := d.readNFO(root, nil, dir+base+".nfo", nfo.Episode); info != nil {
			ep.Values = append(ep.Values, nfoValues(info)...)
			ep.IDs = info.IDs
		}
		req.Chain = []Level{show, season, ep}
		return req, StateLinked

	case "personal", "private":
		p := naming.ParsePersonal(rel)
		lvl := Level{Kind: PersonalVideo, Title: p.Title, Key: "file:" + strings.ToLower(rel),
			Values: values(SourceFilename, p.Title, 0)}
		if src.LibraryKind == "private" {
			// Its owner's own: an age limit does not hide it from them.
			if v := V(FieldAgeMin, SourceFilename, 0); v != nil {
				lvl.Values = append(lvl.Values, *v)
			}
		}
		req.Chain = []Level{lvl}
		return req, StateLinked
	}
	return req, StateUnrecognized
}

func values(source, title string, year int) []Value {
	var out []Value
	for _, v := range []*Value{V(FieldTitle, source, title), V(FieldYear, source, year)} {
		if v != nil {
			out = append(out, *v)
		}
	}
	return out
}

func nfoValues(in *nfo.Info) []Value {
	var out []Value
	for _, v := range []*Value{
		V(FieldTitle, SourceNFO, in.Title), V(FieldOriginalTitle, SourceNFO, in.OriginalTitle),
		V(FieldSortTitle, SourceNFO, in.SortTitle), V(FieldYear, SourceNFO, in.Year),
		V(FieldSynopsis, SourceNFO, in.Plot), V(FieldAgeMin, SourceNFO, NormalizeRating(in.Rating)),
		V(FieldGenres, SourceNFO, in.Genres),
	} {
		if v != nil {
			out = append(out, *v)
		}
	}
	return out
}

func topKey(title string, year int) string {
	k := naming.Key(title) + "|"
	if year > 0 {
		k += strconv.Itoa(year)
	}
	return k
}

func seasonTitle(n int) string {
	if n == 0 {
		return "Épisodes spéciaux"
	}
	return "Saison " + strconv.Itoa(n)
}

func episodeTitle(n int) string { return "Épisode " + strconv.Itoa(n) }

// readNFO reads an NFO of the expected kind (or a bare link), caching
// per path when cache is set. Problems are logged, never fatal.
func (d *Identifier) readNFO(root *storage.Root, cache map[string]*nfo.Info, rel string, want nfo.Kind) *nfo.Info {
	if root == nil {
		return nil // a file still downloading has none
	}
	rel = strings.TrimPrefix(rel, "/")
	if cache != nil {
		if in, ok := cache[rel]; ok {
			return in
		}
	}
	var out *nfo.Info
	f, err := root.Open(rel)
	if err == nil {
		in, perr := nfo.Parse(f)
		f.Close()
		switch {
		case perr == nil && (in.Kind == want || in.Kind == nfo.Link):
			out = &in
		case perr != nil && !errors.Is(perr, nfo.ErrNotNFO):
			d.log.Info("nfo unreadable", slog.String("error", perr.Error()))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		d.log.Debug("nfo not opened", slog.String("error", err.Error()))
	}
	if cache != nil {
		cache[rel] = out
	}
	return out
}
