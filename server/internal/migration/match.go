package migration

import (
	"strings"

	"protoflix/server/internal/platform/id"
)

// Root is a ProtoFlix library folder.
type Root struct {
	SourceID id.ID
	Path     string // absolute, as configured
}

// File is a ProtoFlix file and the work (film or episode) it belongs to.
type File struct {
	SourceID id.ID
	RelPath  string
	Size     int64
	Item     id.ID
	Root     id.ID // the film, or the episode's series
}

// ExternalID is a provider ID set on a ProtoFlix work.
type ExternalID struct {
	Provider string // tmdb, imdb, tvdb
	Value    string
	Kind     ItemKind // movie or series
	Item     id.ID
}

// EpisodeKey finds an episode by series, season and number.
type EpisodeKey struct {
	Series  id.ID
	Season  int
	Episode int
}

// Index is the catalogue as the matcher needs it, read once per run.
type Index struct {
	RootList []Root
	Files    []File
	IDs      []ExternalID
	Episodes map[EpisodeKey]id.ID
}

// Roots returns the library folders.
func (x Index) Roots() []Root { return x.RootList }

type matchBy int

const (
	byNone matchBy = iota
	byPath
	byIDs
	byName
)

type result struct {
	by    matchBy
	item  id.ID
	tried string
}

type fileKey struct {
	source id.ID
	rel    string
}

// matcher matches source items with ProtoFlix works, in order of trust:
// the file's path after the path map, then provider IDs, then a file name
// found once in the whole catalogue (with the same size when both know it).
type matcher struct {
	roots   []Root
	paths   []PathMap
	files   map[fileKey]File
	names   map[string][]File
	folders map[fileKey]id.ID // series folder → series
	ids     map[string][]ExternalID
	eps     map[EpisodeKey]id.ID
	seriesM map[string]result // source series ID → its match
}

func newMatcher(x Index, paths []PathMap) *matcher {
	m := &matcher{roots: x.RootList, paths: paths, files: map[fileKey]File{}, names: map[string][]File{},
		folders: map[fileKey]id.ID{}, ids: map[string][]ExternalID{}, eps: x.Episodes, seriesM: map[string]result{}}
	for _, f := range x.Files {
		m.files[fileKey{f.SourceID, f.RelPath}] = f
		n := strings.ToLower(lastElem(f.RelPath))
		m.names[n] = append(m.names[n], f)
		// Every folder above an episode file may be its series folder.
		dir := f.RelPath
		for {
			i := strings.LastIndex(dir, "/")
			if i < 0 {
				break
			}
			dir = dir[:i]
			k := fileKey{f.SourceID, dir}
			if prev, ok := m.folders[k]; ok && prev != f.Root {
				m.folders[k] = id.ID{} // two works: not a series folder
			} else if !ok {
				m.folders[k] = f.Root
			}
		}
	}
	for _, e := range x.IDs {
		k := e.Provider + ":" + strings.ToLower(e.Value)
		m.ids[k] = append(m.ids[k], e)
	}
	return m
}

// rootOf finds the library folder holding p, and p's path inside it.
func rootOf(roots []Root, p string) (Root, string, bool) {
	np := norm(p)
	best, rel, found := Root{}, "", false
	for _, r := range roots {
		rp := strings.TrimSuffix(norm(r.Path), "/")
		if !strings.HasPrefix(np, rp+"/") && np != rp {
			continue
		}
		if found && len(norm(best.Path)) >= len(rp) {
			continue
		}
		best, rel, found = r, strings.TrimPrefix(np[len(rp):], "/"), true
	}
	return best, rel, found
}

// hasRootUnder: a source folder above ProtoFlix library folders (one Jellyfin
// library for what ProtoFlix splits in several) is still covered.
func hasRootUnder(roots []Root, p string) bool {
	np := strings.TrimSuffix(norm(p), "/")
	for _, r := range roots {
		if strings.HasPrefix(norm(r.Path), np+"/") {
			return true
		}
	}
	return false
}

func (m *matcher) match(it Item, items map[string]Item) result {
	if it.Kind == Series {
		if r, ok := m.seriesM[it.ID]; ok {
			return r
		}
		r := m.matchSeries(it)
		m.seriesM[it.ID] = r
		return r
	}
	tried := ""
	if it.Path != "" {
		tried = applyMap(m.paths, it.Path)
		if root, rel, ok := rootOf(m.roots, tried); ok && rel != "" {
			if f, ok := m.files[fileKey{root.SourceID, rel}]; ok {
				return result{by: byPath, item: f.Item, tried: tried}
			}
		}
	}
	switch it.Kind {
	case Movie:
		if w, ok := m.byIDs(it.Providers, Movie); ok {
			return result{by: byIDs, item: w, tried: tried}
		}
	case Episode:
		if s, ok := items[it.SeriesID]; ok && it.Season != nil && it.Number != nil {
			sr := m.match(s, items)
			if sr.by != byNone {
				if ep, ok := m.eps[EpisodeKey{sr.item, *it.Season, *it.Number}]; ok {
					return result{by: byIDs, item: ep, tried: tried}
				}
			}
		}
	}
	if it.Path != "" {
		cands := m.names[strings.ToLower(lastElem(it.Path))]
		if it.Size > 0 {
			var same []File
			for _, f := range cands {
				if f.Size == it.Size {
					same = append(same, f)
				}
			}
			cands = same
		}
		if len(cands) == 1 {
			return result{by: byName, item: cands[0].Item, tried: tried}
		}
	}
	return result{tried: tried}
}

func (m *matcher) matchSeries(it Item) result {
	tried := ""
	if it.Path != "" {
		tried = applyMap(m.paths, it.Path)
		if root, rel, ok := rootOf(m.roots, tried); ok && rel != "" {
			if w, ok := m.folders[fileKey{root.SourceID, rel}]; ok && w != (id.ID{}) {
				return result{by: byPath, item: w, tried: tried}
			}
		}
	}
	if w, ok := m.byIDs(it.Providers, Series); ok {
		return result{by: byIDs, item: w, tried: tried}
	}
	return result{tried: tried}
}

// byIDs finds the one work of this kind carrying any of the provider IDs.
// Two different works answering (the same film in two libraries) is no match.
func (m *matcher) byIDs(providers map[string]string, kind ItemKind) (id.ID, bool) {
	for _, p := range []string{"tmdb", "imdb", "tvdb"} {
		v := strings.TrimSpace(providers[p])
		if v == "" {
			continue
		}
		var found id.ID
		n := 0
		for _, e := range m.ids[p+":"+strings.ToLower(v)] {
			if e.Kind == kind && e.Item != found {
				found = e.Item
				n++
			}
		}
		if n == 1 {
			return found, true
		}
	}
	return id.ID{}, false
}
