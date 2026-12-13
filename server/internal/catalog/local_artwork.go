package catalog

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// LocalArtworkSource prefixes the source of an image found beside the files
// ("local:src_…"). It sorts before "provider:", and an image of the
// library's own wins over the provider's unless an administrator chose one.
const LocalArtworkSource = "local:"

// maxLocalImage bounds an image read from a library.
const maxLocalImage = 16 << 20

var localImageExts = []string{".jpg", ".jpeg", ".png", ".webp"}

// LocalWork is a present file of a work, with what it belongs to.
type LocalWork struct {
	SourceID, ItemID, RootID, ParentID id.ID
	Root                               string // the source's folder
	Kind                               Kind   // of the item the file is
	Index                              int    // episode number
	SeasonIndex                        int
	RelPath                            string
}

// LocalArtwork is an image file beside a work.
type LocalArtwork struct {
	ItemID       id.ID
	Kind, Source string
	Path         string // "<stamp>:<path in the source>": another file, another stamp
}

// LocalArtworkStore keeps the images found in libraries.
type LocalArtworkStore interface {
	LocalArtworkWorks(ctx context.Context, libraryID id.ID) ([]LocalWork, error)
	// unread tells the images whose folder did not answer: they stay as they are.
	ReplaceLocalArtwork(ctx context.Context, libraryID id.ID, art []LocalArtwork, unread func(source, path string) bool, now time.Time) (int, error)
	SourceRoot(ctx context.Context, sourceID id.ID) (string, error)
}

// DirLister lists a folder of a source: lowercase name to the name on disk,
// with its stamp (size and time).
type DirLister func(sourceID id.ID, root, dir string) map[string]localEntry

type localEntry struct {
	name  string
	stamp string
}

// linkLocalArtwork finds the posters, backgrounds, logos and thumbnails
// placed beside the works of a library (Kodi, Jellyfin and Plex names).
// It returns how many images changed.
func (d *Identifier) linkLocalArtwork(ctx context.Context, libraryID id.ID) (int, error) {
	store, ok := d.store.(LocalArtworkStore)
	if !ok {
		return 0, nil
	}
	works, err := store.LocalArtworkWorks(ctx, libraryID)
	if err != nil {
		return 0, err
	}
	roots := map[id.ID]*storage.Root{}
	defer func() {
		for _, r := range roots {
			r.Close()
		}
	}()
	closed := map[string]bool{} // source and folder that did not answer
	list := func(sourceID id.ID, root, dir string) map[string]localEntry {
		r, ok := roots[sourceID]
		if !ok {
			var err error
			if r, err = storage.OpenRoot(root); err != nil {
				r = nil
			}
			roots[sourceID] = r
		}
		var images map[string]localEntry
		if r != nil {
			images = listImages(r.FS(), dir)
		}
		if images == nil {
			closed[LocalArtworkSource+id.Encode(id.Source, sourceID)+"\x00"+dir] = true
		}
		return images
	}
	unread := func(source, p string) bool {
		_, rel, _ := strings.Cut(p, ":")
		dir, _ := path.Split(rel)
		return closed[source+"\x00"+dir]
	}
	return store.ReplaceLocalArtwork(ctx, libraryID, FindLocalArtwork(works, list), unread, d.now().UTC().Truncate(time.Millisecond))
}

// listImages lists the images of a folder; nil when it does not answer.
func listImages(fsys fs.FS, dir string) map[string]localEntry {
	if dir == "" {
		dir = "."
	}
	entries, err := fs.ReadDir(fsys, strings.TrimSuffix(dir, "/"))
	if err != nil {
		return nil
	}
	out := map[string]localEntry{}
	for _, e := range entries {
		if e.IsDir() || !isLocalImage(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.Size() == 0 || info.Size() > maxLocalImage {
			continue
		}
		out[strings.ToLower(e.Name())] = localEntry{name: e.Name(),
			stamp: strconv.FormatInt(info.ModTime().Unix(), 36) + "." + strconv.FormatInt(info.Size(), 36)}
	}
	return out
}

func isLocalImage(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	for _, e := range localImageExts {
		if ext == e {
			return true
		}
	}
	return false
}

// FindLocalArtwork places the image files of the folders of works. A name
// tied to a file ("Dune-poster.jpg") always counts; a folder name
// ("poster.jpg") counts only in a folder of a single work.
func FindLocalArtwork(works []LocalWork, list DirLister) []LocalArtwork {
	type key struct {
		item id.ID
		kind string
	}
	got := map[key]LocalArtwork{}
	var order []key
	listed := map[string]map[string]localEntry{}
	ls := func(w LocalWork, dir string) map[string]localEntry {
		k := w.SourceID.String() + "\x00" + dir
		if m, ok := listed[k]; ok {
			return m
		}
		m := list(w.SourceID, w.Root, dir)
		listed[k] = m
		return m
	}
	// put keeps the first image found for an item and a kind.
	put := func(w LocalWork, item id.ID, kind, dir string, names ...string) {
		k := key{item, kind}
		if _, ok := got[k]; ok {
			return
		}
		files := ls(w, dir)
		for _, n := range names {
			for _, ext := range localImageExts {
				e, ok := files[strings.ToLower(n+ext)]
				if !ok {
					continue
				}
				p := e.stamp + ":" + dir + e.name
				if len(p) > 200 {
					continue
				}
				got[k] = LocalArtwork{ItemID: item, Kind: kind, Source: LocalArtworkSource + id.Encode(id.Source, w.SourceID), Path: p}
				order = append(order, k)
				return
			}
		}
	}
	// Works per folder: a folder name belongs to a folder of one work.
	worksIn := map[string]map[id.ID]bool{}
	for _, w := range works {
		dir, _ := path.Split(w.RelPath)
		k := w.SourceID.String() + "\x00" + dir
		if worksIn[k] == nil {
			worksIn[k] = map[id.ID]bool{}
		}
		worksIn[k][w.RootID] = true
	}
	alone := func(w LocalWork, dir string) bool { return len(worksIn[w.SourceID.String()+"\x00"+dir]) == 1 }

	for _, w := range works {
		dir, file := path.Split(w.RelPath)
		base := strings.TrimSuffix(file, path.Ext(file))
		switch w.Kind {
		case Movie:
			put(w, w.ItemID, "poster", dir, base+"-poster", base)
			put(w, w.ItemID, "backdrop", dir, base+"-fanart", base+"-backdrop", base+"-background")
			put(w, w.ItemID, "logo", dir, base+"-clearlogo", base+"-logo")
			if alone(w, dir) {
				put(w, w.ItemID, "poster", dir, "poster", "folder", "cover", "movie")
				put(w, w.ItemID, "backdrop", dir, "fanart", "backdrop", "background", "art")
				put(w, w.ItemID, "logo", dir, "clearlogo", "logo")
			}
		case Episode:
			put(w, w.ItemID, "still", dir, base+"-thumb", base)
			e, ok := naming.ParseEpisode(w.RelPath)
			if !ok || e.SeriesDir == "" {
				continue
			}
			show := e.SeriesDir + "/"
			put(w, w.RootID, "poster", show, "poster", "folder", "cover", "show")
			put(w, w.RootID, "backdrop", show, "fanart", "backdrop", "background", "art")
			put(w, w.RootID, "logo", show, "clearlogo", "logo")
			if w.ParentID != (id.ID{}) {
				season := fmt.Sprintf("season%02d", w.SeasonIndex)
				if w.SeasonIndex == 0 {
					season = "season-specials"
				}
				put(w, w.ParentID, "poster", show, season+"-poster", season)
				if dir != show {
					put(w, w.ParentID, "poster", dir, "poster", "folder", "cover")
				}
			}
		}
	}
	out := make([]LocalArtwork, 0, len(order))
	for _, k := range order {
		out = append(out, got[k])
	}
	return out
}

// shownArtwork keeps, per kind, the library's own image over the provider's,
// unless an administrator chose the provider's.
func shownArtwork(art []ArtworkRef) []ArtworkRef {
	local, locked := map[string]bool{}, map[string]bool{}
	for _, a := range art {
		if strings.HasPrefix(a.Source, LocalArtworkSource) {
			local[a.Kind] = true
		} else if a.Locked {
			locked[a.Kind] = true
		}
	}
	if len(local) == 0 {
		return art
	}
	out := make([]ArtworkRef, 0, len(art))
	for _, a := range art {
		isLocal := strings.HasPrefix(a.Source, LocalArtworkSource)
		if (isLocal && locked[a.Kind]) || (!isLocal && local[a.Kind] && !locked[a.Kind]) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// localArtwork copies an image of a library into the cache once, and serves
// it as it is: whatever width was asked, a file of one's own is shown whole.
func (s *Service) localArtwork(ctx context.Context, cache *ArtworkCache, a ArtworkRef) (Image, error) {
	base := filepath.Join(cache.Dir, hex.EncodeToString(a.ID.Bytes())+"-local")
	if img, ok := cachedImage(base); ok {
		return img, nil
	}
	store, ok := s.store.(LocalArtworkStore)
	if !ok {
		return Image{}, ErrNotFound
	}
	srcID, err := id.Decode(id.Source, strings.TrimPrefix(a.Source, LocalArtworkSource))
	if err != nil {
		return Image{}, ErrNotFound
	}
	_, rel, ok := strings.Cut(a.Path, ":")
	if !ok {
		return Image{}, ErrNotFound
	}
	root, err := store.SourceRoot(ctx, srcID)
	if err != nil {
		return Image{}, err
	}
	r, err := storage.OpenRoot(root)
	if err != nil {
		return Image{}, ErrNotFound
	}
	defer r.Close()
	f, err := r.Open(path.Clean(rel))
	if err != nil {
		return Image{}, ErrNotFound
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLocalImage+1))
	f.Close()
	if err != nil || len(data) == 0 || len(data) > maxLocalImage {
		return Image{}, ErrNotFound
	}
	ct := http.DetectContentType(data)
	if _, ok := artworkExt[ct]; !ok {
		return Image{}, ErrNotFound
	}
	return cache.put(data, ct, base)
}
