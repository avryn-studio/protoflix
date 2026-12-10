package scanner

import (
	"cmp"
	"slices"
)

// WithinQuota keeps of seen what fits an account's quota, used being what its folder takes on the disk
// (ADR 0018: the disk is the measure). What the space already indexes always stays: a quota never takes
// a file away. Above the quota, the files new to the index are refused, the latest first, until what is
// left fits: files posed by hand in the folder, outside an upload, are refused like an upload too large
// (V2, accounts). A refused file stays on the disk and still counts, so new uploads stay refused too.
func WithinQuota(quota, used int64, known []Known, seen []Seen) (kept, refused []Seen) {
	if used <= quota {
		return seen, nil
	}
	indexed := make(map[string]bool, len(known))
	for _, k := range known {
		indexed[k.RelPath] = true
	}
	var fresh []int
	for i, s := range seen {
		if !indexed[s.RelPath] {
			fresh = append(fresh, i)
		}
	}
	// The latest first; at the same time, by path, for a stable answer.
	slices.SortFunc(fresh, func(a, b int) int {
		if c := seen[b].MTime.Compare(seen[a].MTime); c != 0 {
			return c
		}
		return cmp.Compare(seen[b].RelPath, seen[a].RelPath)
	})
	out := make(map[int]bool)
	for _, i := range fresh {
		if used <= quota {
			break
		}
		out[i] = true
		used -= seen[i].Size
	}
	for i, s := range seen {
		if out[i] {
			refused = append(refused, s)
		} else {
			kept = append(kept, s)
		}
	}
	return kept, refused
}
