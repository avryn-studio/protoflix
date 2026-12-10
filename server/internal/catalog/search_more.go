package catalog

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"protoflix/server/internal/catalog/naming"
)

// GenreRow is one work found by its genres: its kind and all its genres.
type GenreRow struct {
	Kind   Kind
	Genres []string
}

// GenreHit is a genre a search found by name, with how many works of each
// kind the account sees in it (GET /items?genre= lists them).
type GenreHit struct {
	Name   string `json:"name"`
	Movies int    `json:"movies"`
	Series int    `json:"series"`
}

// At most this many sagas and genres on a search's first page.
const (
	searchSagas  = 8
	searchGenres = 6
)

// textWords are the words of a search, folded as naming.Key folds a name.
func textWords(text string) []string { return strings.Fields(naming.Key(text)) }

// holdsFragments: every word is found inside the folded name.
func holdsFragments(name string, words []string) bool {
	key := naming.Key(name)
	for _, w := range words {
		if !strings.Contains(key, w) {
			return false
		}
	}
	return len(words) > 0
}

// holdsPrefixes: every word starts a word of the folded name.
func holdsPrefixes(name string, words []string) bool {
	parts := strings.Fields(naming.Key(name))
	for _, w := range words {
		if !slices.ContainsFunc(parts, func(p string) bool { return strings.HasPrefix(p, w) }) {
			return false
		}
	}
	return len(words) > 0
}

// searchSagas finds the sagas the account sees by a fragment of their name,
// accents ignored: those whose name starts with the text first.
func (s *Service) searchSagas(ctx context.Context, q Query, text string) ([]CollectionView, error) {
	words := textWords(text)
	if len(words) == 0 {
		return nil, nil
	}
	list, err := s.store.Collections(ctx, q)
	if err != nil {
		return nil, err
	}
	first := strings.Join(words, " ")
	var found []Collection
	for _, c := range list {
		if holdsFragments(c.Name, words) {
			found = append(found, c)
		}
	}
	slices.SortStableFunc(found, func(a, b Collection) int {
		ia, ib := strings.HasPrefix(naming.Key(a.Name), first), strings.HasPrefix(naming.Key(b.Name), first)
		switch {
		case ia && !ib:
			return -1
		case ib && !ia:
			return 1
		}
		return 0
	})
	if len(found) > searchSagas {
		found = found[:searchSagas]
	}
	out := make([]CollectionView, 0, len(found))
	for _, c := range found {
		out = append(out, collectionView(c))
	}
	return out, nil
}

// searchGenres finds the genres whose name holds every word of the text,
// the last one as a prefix ("science fi" finds Science-Fiction), counted
// over the films and series the account sees; the largest first.
func (s *Service) searchGenres(ctx context.Context, q Query, text string) ([]GenreHit, error) {
	words := textWords(text)
	if len(words) == 0 {
		return nil, nil
	}
	rows, err := s.store.SearchGenres(ctx, q, text)
	if err != nil {
		return nil, err
	}
	hits := map[string]*GenreHit{} // by the key the list filter compares
	var order []string
	for _, r := range rows {
		if r.Kind != Movie && r.Kind != Series {
			continue
		}
		seen := map[string]bool{}
		for _, g := range r.Genres {
			k := genreKey(g)
			if seen[k] || !holdsPrefixes(g, words) {
				continue
			}
			seen[k] = true
			h, ok := hits[k]
			if !ok {
				h = &GenreHit{Name: g}
				hits[k] = h
				order = append(order, k)
			}
			if r.Kind == Movie {
				h.Movies++
			} else {
				h.Series++
			}
		}
	}
	out := make([]GenreHit, 0, len(order))
	for _, k := range order {
		out = append(out, *hits[k])
	}
	slices.SortStableFunc(out, func(a, b GenreHit) int {
		return cmp.Or(cmp.Compare(b.Movies+b.Series, a.Movies+a.Series), compareFolded(a.Name, b.Name))
	})
	if len(out) > searchGenres {
		out = out[:searchGenres]
	}
	return out, nil
}

func compareFolded(a, b string) int { return strings.Compare(naming.Key(a), naming.Key(b)) }
