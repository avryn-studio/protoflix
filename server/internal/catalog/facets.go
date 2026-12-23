package catalog

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"protoflix/server/internal/identity"
)

// Values of the quality filter, on any live file of a work: a film also held in
// 4K is found under 4K, whichever version its badges describe.
const (
	Quality2160p = "2160p"
	QualityHDR   = "hdr"
)

// FacetRow is what one visible work adds to the choices of a list.
type FacetRow struct {
	Year     *int
	Genres   []string
	UHD, HDR bool
}

// FacetCount is one choice of a filter and the works it would show.
type FacetCount[T comparable] struct {
	Value T   `json:"value"`
	Count int `json:"count"`
}

// Facets are the choices left in a list. Each filter counts under the others
// but not under itself, so picking a genre still shows the other genres.
type Facets struct {
	Total     int                  `json:"total"`
	Genres    []FacetCount[string] `json:"genres"`
	Years     []FacetCount[int]    `json:"years"`
	Qualities []FacetCount[string] `json:"qualities"`
}

// Facets returns the choices of a list within p's rights.
func (s *Service) Facets(ctx context.Context, p identity.Principal, q Query) (Facets, error) {
	out := Facets{Genres: []FacetCount[string]{}, Years: []FacetCount[int]{}, Qualities: []FacetCount[string]{}}
	q, err := s.scoped(ctx, p, q)
	if err != nil || len(q.Libraries) == 0 {
		return out, err
	}
	key := totalKey(q)
	kept, gen, ok := s.facets.get(key)
	if ok && key != "" {
		return kept, nil
	}
	rows, err := s.store.FacetRows(ctx, q)
	if err != nil {
		return out, err
	}
	genres := map[string]*FacetCount[string]{} // by the key the filter compares
	years := map[int]int{}
	uhd, hdr := 0, 0
	for _, r := range rows {
		inGenre, inYear, inQuality := q.matchesGenre(r), q.matchesYear(r), q.matchesQuality(r)
		if inGenre && inYear && inQuality {
			out.Total++
		}
		if inYear && inQuality {
			seen := make([]string, 0, len(r.Genres))
			for _, g := range r.Genres {
				k := genreKey(g)
				if slices.Contains(seen, k) {
					continue
				}
				seen = append(seen, k)
				if c, ok := genres[k]; ok {
					c.Count++
				} else {
					genres[k] = &FacetCount[string]{Value: g, Count: 1}
				}
			}
		}
		if inGenre && inQuality && r.Year != nil {
			years[*r.Year]++
		}
		if inGenre && inYear {
			if r.UHD {
				uhd++
			}
			if r.HDR {
				hdr++
			}
		}
	}
	for _, c := range genres {
		out.Genres = append(out.Genres, *c)
	}
	slices.SortFunc(out.Genres, func(a, b FacetCount[string]) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(genreKey(a.Value), genreKey(b.Value)))
	})
	for y, n := range years {
		out.Years = append(out.Years, FacetCount[int]{Value: y, Count: n})
	}
	slices.SortFunc(out.Years, func(a, b FacetCount[int]) int { return cmp.Compare(b.Value, a.Value) })
	if uhd > 0 {
		out.Qualities = append(out.Qualities, FacetCount[string]{Value: Quality2160p, Count: uhd})
	}
	if hdr > 0 {
		out.Qualities = append(out.Qualities, FacetCount[string]{Value: QualityHDR, Count: hdr})
	}
	if key != "" {
		s.facets.put(key, out, gen)
	}
	return out, nil
}

func (q Query) matchesGenre(r FacetRow) bool {
	if q.Genre == "" {
		return true
	}
	want := genreKey(q.Genre)
	return slices.ContainsFunc(r.Genres, func(g string) bool { return genreKey(g) == want })
}

func (q Query) matchesYear(r FacetRow) bool {
	if q.YearMin == 0 && q.YearMax == 0 {
		return true
	}
	return r.Year != nil && (q.YearMin == 0 || *r.Year >= q.YearMin) && (q.YearMax == 0 || *r.Year <= q.YearMax)
}

func (q Query) matchesQuality(r FacetRow) bool {
	switch q.Quality {
	case Quality2160p:
		return r.UHD
	case QualityHDR:
		return r.HDR
	}
	return true
}

// genreKey compares genres as the list query does: SQLite's lower() only knows
// ASCII, so a choice offered here always finds its works there.
func genreKey(g string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, g)
}
