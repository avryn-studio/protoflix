package catalog

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// A film this server has and a linked server shares too, or that two linked
// servers share, is shown once (ADR 0050): this server's own first, then the
// copy one may do the most with. A film this server holds in two of its
// libraries is shown once too, by its best picture. The others stay reachable
// from its page ("also").

// Twin is a work with one of its external ids (tmdb:603, imdb:tt0133093).
type Twin struct {
	ItemID, LibraryID id.ID
	Key               string
	// Level: "" for this server's own; else what a link allows: copy, play, view.
	Level string
	// Episodes of a series that can be watched: a series with fewer is not
	// a reason to hide a fuller one.
	Episodes int
	// Picture of this server's own work held twice: its best version's rank
	// (resolution, then HDR), plus one; 0 for nothing to play. It chooses
	// the copy shown.
	Picture int
}

// Also is another place a work is found: its id here, and where it comes from
// (nil: this server's own).
type Also struct {
	ID     string  `json:"id"`
	Origin *Origin `json:"origin"`
	Level  string  `json:"level,omitempty"`
}

// SetTwins says which works are the same, among the given libraries.
func (s *Service) SetTwins(f func(ctx context.Context, libs []id.ID) ([]Twin, error)) { s.twinsOf = f }

type twinSet struct {
	hidden map[id.ID]bool
	others map[id.ID][]Twin
}

type twinCache struct {
	mu sync.Mutex
	m  map[string]*twinEntry // by the set of libraries seen
}

type twinEntry struct {
	at         time.Time
	set        twinSet
	stale      bool
	refreshing bool
}

func twinRank(t Twin) int {
	switch t.Level {
	case "":
		return 0
	case "copy":
		return 1
	case "play":
		return 2
	case "view":
		return 3
	}
	return 4
}

// twins finds the works held twice among libs. A list never waits for it
// but the first time: the set known serves while a newer one is made, once a
// minute, or as soon as a catalogue changed (ForgetTwins).
func (s *Service) twins(ctx context.Context, libs []id.ID) twinSet {
	if s.twinsOf == nil || len(libs) == 0 {
		return twinSet{}
	}
	// A work held twice is in two libraries, this server's or received.
	if len(libs) < 2 {
		return twinSet{}
	}
	keys := make([]string, len(libs))
	for i, l := range libs {
		keys[i] = l.String()
	}
	slices.Sort(keys)
	key := strings.Join(keys, ",")
	c := &s.twinCache
	c.mu.Lock()
	if e := c.m[key]; e != nil {
		if (e.stale || time.Since(e.at) > time.Minute) && !e.refreshing {
			e.refreshing = true
			go s.refreshTwins(key, slices.Clone(libs))
		}
		set := e.set
		c.mu.Unlock()
		return set
	}
	c.mu.Unlock()
	all, err := s.twinsOf(ctx, libs)
	if err != nil {
		return twinSet{}
	}
	set := groupTwins(s.withPicture(ctx, all))
	s.keepTwins(key, set)
	return set
}

func (s *Service) refreshTwins(key string, libs []id.ID) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	all, err := s.twinsOf(ctx, libs)
	if err != nil {
		s.twinCache.mu.Lock()
		if e := s.twinCache.m[key]; e != nil {
			e.refreshing = false
		}
		s.twinCache.mu.Unlock()
		return
	}
	s.keepTwins(key, groupTwins(s.withPicture(ctx, all)))
}

func (s *Service) keepTwins(key string, set twinSet) {
	c := &s.twinCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*twinEntry{}
	}
	if len(c.m) >= 32 { // a few sets of libraries, one per kind of account
		for k := range c.m {
			delete(c.m, k)
			break
		}
	}
	c.m[key] = &twinEntry{at: time.Now(), set: set}
}

// withPicture ranks the picture of this server's own works that share a key
// with another of its own: the few the choice is between.
func (s *Service) withPicture(ctx context.Context, all []Twin) []Twin {
	byKey := map[string]map[id.ID]bool{}
	for _, t := range all {
		if t.Level != "" {
			continue
		}
		k := strings.Replace(t.Key, "idtitle:", "title:", 1)
		if byKey[k] == nil {
			byKey[k] = map[id.ID]bool{}
		}
		byKey[k][t.ItemID] = true
	}
	var roots []id.ID
	seen := map[id.ID]bool{}
	for _, items := range byKey {
		if len(items) < 2 {
			continue
		}
		for it := range items {
			if !seen[it] {
				seen[it] = true
				roots = append(roots, it)
			}
		}
	}
	if len(roots) == 0 || s.store == nil {
		return all
	}
	files, err := s.store.FilesUnder(ctx, roots)
	if err != nil {
		return all
	}
	byRoot := map[id.ID][]FileInfo{}
	for _, f := range files {
		if availability([]FileInfo{f}) == AvailAvailable {
			byRoot[f.RootID] = append(byRoot[f.RootID], f)
		}
	}
	out := slices.Clone(all)
	for i := range out {
		if vs := versions(byRoot[out[i].ItemID]); len(vs) > 0 {
			out[i].Picture = vs[0].rank() + 1
		}
	}
	return out
}

// groupTwins: works sharing an external id, even through a third one, are
// one group; its best stays in the lists, the others are hidden (betterTwin).
// A series is never hidden by one with fewer episodes.
func groupTwins(all []Twin) twinSet {
	parent := map[id.ID]id.ID{}
	var find func(x id.ID) id.ID
	find = func(x id.ID) id.ID {
		if p, ok := parent[x]; ok && p != x {
			r := find(p)
			parent[x] = r
			return r
		}
		parent[x] = x
		return x
	}
	first := map[string]id.ID{}
	best := map[id.ID]Twin{} // a work's best way: its lowest rank
	var titled []Twin        // the titles of works with external ids ("idtitle:")
	for _, t := range all {
		find(t.ItemID)
		if b, ok := best[t.ItemID]; !ok || twinRank(t) < twinRank(b) {
			best[t.ItemID] = t
		}
		if strings.HasPrefix(t.Key, "idtitle:") {
			titled = append(titled, t)
			continue
		}
		if o, ok := first[t.Key]; ok {
			parent[find(t.ItemID)] = find(o)
		} else {
			first[t.Key] = t.ItemID
		}
	}
	// A work without ids (a server without metadata service) joins the work
	// with ids of its kind, title and year, when only one has them: two works
	// whose ids differ are never made one by their title (2026-11-28, a film
	// copied to a server without TMDB and shared back).
	byTitle := map[string]map[id.ID]bool{}
	for _, t := range titled {
		k := "title:" + strings.TrimPrefix(t.Key, "idtitle:")
		if byTitle[k] == nil {
			byTitle[k] = map[id.ID]bool{}
		}
		byTitle[k][find(t.ItemID)] = true
	}
	for _, t := range all {
		if !strings.HasPrefix(t.Key, "title:") || len(byTitle[t.Key]) != 1 {
			continue
		}
		for r := range byTitle[t.Key] {
			parent[find(t.ItemID)] = find(r)
		}
	}
	groups := map[id.ID][]Twin{}
	for item, t := range best {
		r := find(item)
		groups[r] = append(groups[r], t)
	}
	set := twinSet{hidden: map[id.ID]bool{}, others: map[id.ID][]Twin{}}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		top := g[0]
		for _, t := range g[1:] {
			if betterTwin(t, top) {
				top = t
			}
		}
		for _, t := range g {
			if t.ItemID != top.ItemID && top.Episodes >= t.Episodes {
				set.hidden[t.ItemID] = true
			}
			for _, o := range g {
				if o.ItemID != t.ItemID {
					set.others[t.ItemID] = append(set.others[t.ItemID], o)
				}
			}
		}
	}
	return set
}

// betterTwin says whether a is shown rather than b: this server's own first,
// with the most episodes, then the best picture; a received one, the one that
// allows the most; then the oldest (ids are made in time order).
func betterTwin(a, b Twin) bool {
	if r, br := twinRank(a), twinRank(b); r != br {
		return r < br
	}
	if a.Level == "" {
		if a.Episodes != b.Episodes {
			return a.Episodes > b.Episodes
		}
		if a.Picture != b.Picture {
			return a.Picture > b.Picture
		}
	}
	return a.ItemID.String() < b.ItemID.String()
}

// ForgetTwins: a catalogue changed (a link's shares, a scan); the sets are
// made again, the lists showing the ones known meanwhile.
func (s *Service) ForgetTwins() {
	s.twinCache.mu.Lock()
	for _, e := range s.twinCache.m {
		e.stale = true
	}
	s.twinCache.mu.Unlock()
}

// hiddenTwins lists the works a list leaves out; none when the list is the
// one of a link, which shows all it brings.
func (s *Service) hiddenTwins(ctx context.Context, visible []id.ID, origin string) []id.ID {
	if origin != "" && origin != OriginMine && origin != OriginShared {
		return nil
	}
	set := s.twins(ctx, visible)
	out := make([]id.ID, 0, len(set.hidden))
	for i := range set.hidden {
		out = append(out, i)
	}
	return out
}

// alsoOf lists where else a work is found.
func (s *Service) alsoOf(ctx context.Context, visible []id.ID, itemID id.ID) []Also {
	others := s.twins(ctx, visible).others[itemID]
	if len(others) == 0 {
		return nil
	}
	origins := s.originsOf(ctx)
	out := make([]Also, 0, len(others))
	for _, o := range others {
		a := Also{ID: id.Encode(id.Item, o.ItemID), Level: o.Level}
		if or, ok := origins[o.LibraryID]; ok {
			a.Origin = &or
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b Also) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out
}
