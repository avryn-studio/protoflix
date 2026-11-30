package guardian

import (
	"sort"

	"protoflix/server/internal/platform/id"
)

// LossFile is a present file, with what the catalogue says of it.
type LossFile struct {
	FileID    id.ID
	SourceID  id.ID
	Size      int64
	VersionID *id.ID
	Digest    []byte // reference sum, when read
	// Item is the work the version belongs to: a film, an episode, a
	// personal video. Root is its top item (the series of an episode).
	ItemID    *id.ID
	RootID    *id.ID
	RootTitle string
	RootKind  string
	RootYear  *int
}

// LossSummary is what a disk's death would cost (ADR 0032 §7).
type LossSummary struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
	// Works (films, episodes, personal videos) with files on the disk:
	// lost with it, losing a version but keeping another, or kept whole
	// by a copy elsewhere (or a redundant volume).
	Lost      int `json:"lost"`
	Weakened  int `json:"weakened"`
	Protected int `json:"protected"`
	// Files outside the catalogue (extras, unrecognised, music) that have
	// no copy elsewhere.
	OtherFiles int   `json:"other_files"`
	OtherBytes int64 `json:"other_bytes"`
	LostBytes  int64 `json:"lost_bytes"`
}

// LossWork is a top-level work hit by a disk's death.
type LossWork struct {
	ItemID string `json:"item_id"`
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Year   *int   `json:"year,omitempty"`
	// Lost and Weakened count its films or episodes; Total those on the disk.
	Lost     int   `json:"lost"`
	Weakened int   `json:"weakened"`
	Total    int   `json:"on_disk"`
	Bytes    int64 `json:"bytes"`
}

// LossDetail is the full list for one disk.
type LossDetail struct {
	LossSummary
	LostWorks     []LossWork `json:"lost_works"`
	WeakenedWorks []LossWork `json:"weakened_works"`
}

// computeLoss works out, for each disk, what its death would cost.
func computeLoss(files []LossFile, links []SourceLink) map[id.ID]*LossDetail {
	// The disks each source depends on, and how.
	type dep struct {
		disk      id.ID
		redundant bool
	}
	bySource := map[id.ID][]dep{}
	for _, l := range links {
		bySource[l.SourceID] = append(bySource[l.SourceID], dep{l.DiskID, l.Redundant})
	}
	// Copies: files of one version, or with one sum, form a group.
	parent := make([]int, len(files))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	union := func(a, b int) { parent[find(a)] = find(b) }
	byVersion, byDigest := map[id.ID]int{}, map[string]int{}
	for i, f := range files {
		if f.VersionID != nil {
			if j, ok := byVersion[*f.VersionID]; ok {
				union(i, j)
			} else {
				byVersion[*f.VersionID] = i
			}
		}
		if len(f.Digest) > 0 {
			if j, ok := byDigest[string(f.Digest)]; ok {
				union(i, j)
			} else {
				byDigest[string(f.Digest)] = i
			}
		}
	}
	// at reports whether file i dies with disk d; on reports it lives there.
	at := func(i int, d id.ID) (dies, on bool) {
		for _, x := range bySource[files[i].SourceID] {
			if x.disk == d {
				return !x.redundant, true
			}
		}
		return false, false
	}
	members := map[int][]int{}
	for i := range files {
		members[find(i)] = append(members[find(i)], i)
	}
	// The groups of each work.
	groupsOf := map[id.ID][]int{}
	for i, f := range files {
		if f.ItemID == nil {
			continue
		}
		g := find(i)
		gs := groupsOf[*f.ItemID]
		if len(gs) == 0 || !containsInt(gs, g) {
			groupsOf[*f.ItemID] = append(gs, g)
		}
	}
	disks := map[id.ID]bool{}
	for _, l := range links {
		disks[l.DiskID] = true
	}
	out := map[id.ID]*LossDetail{}
	for d := range disks {
		r := &LossDetail{LostWorks: []LossWork{}, WeakenedWorks: []LossWork{}}
		lostGroup := map[int]bool{}
		groupLost := func(g int) bool {
			if v, ok := lostGroup[g]; ok {
				return v
			}
			lost := true
			for _, m := range members[g] {
				if dies, _ := at(m, d); !dies {
					lost = false
					break
				}
			}
			lostGroup[g] = lost
			return lost
		}
		works := map[id.ID]bool{}
		roots := map[id.ID]*LossWork{}
		for i, f := range files {
			dies, on := at(i, d)
			if !on {
				continue
			}
			r.Files++
			r.Bytes += f.Size
			if dies && groupLost(find(i)) {
				r.LostBytes += f.Size
			}
			if f.ItemID == nil {
				if dies && groupLost(find(i)) {
					r.OtherFiles++
					r.OtherBytes += f.Size
				}
				continue
			}
			w := roots[rootKey(f)]
			if w == nil {
				w = &LossWork{ItemID: id.Encode(id.Item, rootKey(f)), Title: f.RootTitle, Kind: f.RootKind, Year: f.RootYear}
				roots[rootKey(f)] = w
			}
			w.Bytes += f.Size
			if works[*f.ItemID] {
				continue
			}
			works[*f.ItemID] = true
			w.Total++
			lost, kept := 0, 0
			for _, g := range groupsOf[*f.ItemID] {
				if groupLost(g) {
					lost++
				} else {
					kept++
				}
			}
			switch {
			case kept == 0:
				r.Lost++
				w.Lost++
			case lost > 0:
				r.Weakened++
				w.Weakened++
			default:
				r.Protected++
			}
		}
		for _, w := range roots {
			switch {
			case w.Lost > 0:
				r.LostWorks = append(r.LostWorks, *w)
			case w.Weakened > 0:
				r.WeakenedWorks = append(r.WeakenedWorks, *w)
			}
		}
		byTitle := func(l []LossWork) {
			sort.Slice(l, func(a, b int) bool {
				if l[a].Title != l[b].Title {
					return l[a].Title < l[b].Title
				}
				return l[a].ItemID < l[b].ItemID
			})
		}
		byTitle(r.LostWorks)
		byTitle(r.WeakenedWorks)
		out[d] = r
	}
	return out
}

func rootKey(f LossFile) id.ID {
	if f.RootID != nil {
		return *f.RootID
	}
	return *f.ItemID
}

func containsInt(l []int, v int) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
