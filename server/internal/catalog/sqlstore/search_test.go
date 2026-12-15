package sqlstore_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

func (e *env) search(p identity.Principal, q string) []string {
	e.t.Helper()
	page, err := e.svc.Search(e.ctx, p, q, "", 0)
	if err != nil {
		e.t.Fatalf("search %q: %v", q, err)
	}
	return titles(page.Items)
}

func TestSearch(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Amélie (2001).mkv", "a")
	e.write("Films", "Dune (2021).mkv", "d")
	e.write("Films", "Dune Part Two (2024).mkv", "d2")
	e.write("Films", "Le Fabuleux Destin/x.mkv", "f")
	e.write("Films", "Le Fabuleux Destin/x.nfo", `<movie><title>Le Fabuleux Destin d'Amélie Poulain</title><originaltitle>Amelie</originaltitle><genre>Comédie</genre><mpaa>U</mpaa></movie>`)
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e")
	e.sync("Films")
	e.sync("Séries")

	for q, want := range map[string][]string{
		"amelie":    {"Amélie", "Le Fabuleux Destin d'Amélie Poulain"}, // accents ignored; title before original title
		"AMÉLIE":    {"Amélie", "Le Fabuleux Destin d'Amélie Poulain"},
		"dun":       {"Dune", "Dune Part Two"},               // prefix
		"du":        {"Dune", "Dune Part Two"},               // two letters: words only, no fragment search
		"dune two":  {"Dune Part Two"},                       // every word
		"xpans":     {"The Expanse"},                         // fragment (trigrams)
		"comedie":   {"Le Fabuleux Destin d'Amélie Poulain"}, // genre
		`dune*" OR`: nil,                                     // quotes and operators are plain text: "or" is required, absent
		`"dune`:     {"Dune", "Dune Part Two"},
		"zzz":       nil,
	} {
		if got := e.search(e.admin, q); !slices.Equal(got, want) {
			t.Errorf("search %q = %v, want %v", q, got, want)
		}
	}
	// Rights in the query: a child account limited to 10 sees only the
	// film rated U.
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age10}}
	if got := e.search(kid, "amelie"); !slices.Equal(got, []string{"Le Fabuleux Destin d'Amélie Poulain"}) {
		t.Errorf("kid search = %v", got)
	}
	if _, err := e.svc.Search(e.ctx, e.admin, "  ", "", 0); err == nil {
		t.Error("empty query accepted")
	}
}

func TestSearchPagination(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 7; i++ {
		e.write("Films", fmt.Sprintf("Alien %d (20%02d).mkv", i, i+10), fmt.Sprint(i))
	}
	e.sync("Films")
	var all []string
	cursor := ""
	for {
		page, err := e.svc.Search(e.ctx, e.admin, "alien", cursor, 3)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, titles(page.Items)...)
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if len(all) != 7 {
		t.Fatalf("pages = %v", all)
	}
	if _, err := e.svc.Search(e.ctx, e.admin, "alien", "garbage", 3); !errors.Is(err, catalog.ErrBadQuery) {
		t.Fatalf("bad cursor: %v", err)
	}
}

func TestManualCorrections(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Lmaneur (2002).mkv", "x") // a bad file name
	e.sync("Films")
	it := e.list(e.admin, catalog.Query{})[0]
	itemID := decode(t, id.Item, it.ID)
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }

	d, err := e.svc.Correct(e.ctx, e.admin, itemID, catalog.Correction{"title": raw(`"L'Homme du train"`), "year": raw(`2002`),
		"age_rating": raw(`"12"`), "genres": raw(`["Drame","Policier"]`)})
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "L'Homme du train" || *d.AgeRating != "12" || !slices.Equal(d.Genres, []string{"Drame", "Policier"}) {
		t.Fatalf("corrected: %+v", d)
	}
	// The correction is searchable and survives a provider match.
	if got := e.search(e.admin, "homme train"); !slices.Equal(got, []string{"L'Homme du train"}) {
		t.Fatalf("search after correction: %v", got)
	}
	f := &fakeTMDB{calls: map[string]int{}}
	m := catalog.NewMatcher(e.store, nil)
	if _, err := m.Apply(e.ctx, f, itemID, catalog.Movie, "438631"); err != nil { // the provider says "Dune"
		t.Fatal(err)
	}
	d, _ = e.svc.Get(e.ctx, e.admin, itemID)
	if d.Title != "L'Homme du train" || d.Synopsis != "Paul Atreides…" {
		t.Fatalf("manual title overwritten, or provider synopsis missing: %+v", d)
	}
	// Clearing gives the field back to the other sources.
	d, err = e.svc.Correct(e.ctx, e.admin, itemID, catalog.Correction{"title": raw(`null`)})
	if err != nil || d.Title != "Dune" {
		t.Fatalf("cleared: %+v, %v", d, err)
	}
	// Only admins, only known fields, valid values.
	adult := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone}}
	if _, err := e.svc.Correct(e.ctx, adult, itemID, catalog.Correction{"title": raw(`"x"`)}); err == nil {
		t.Error("adult corrected an item")
	}
	for _, bad := range []catalog.Correction{{"title": raw(`""`)}, {"year": raw(`1700`)}, {"age_rating": raw(`"13"`)}, {"path": raw(`"/etc"`)}} {
		if _, err := e.svc.Correct(e.ctx, e.admin, itemID, bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// The text filter of GET /items: the same matching as the search, within the
// list's other filters, sort, pages, count and choices.
func TestListText(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021).mkv", "d")
	e.write("Films", "Dune Part Two (2024).mkv", "d2")
	e.write("Films", "Heat (1995).mkv", "h")
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e")
	e.sync("Films")
	e.sync("Séries")
	ids := e.byTitle()
	e.setGenres(ids["Heat"], "Policier")

	list := func(q catalog.Query) ([]string, int, catalog.Facets) {
		t.Helper()
		q.Sort = catalog.SortTitle
		page, err := e.svc.List(e.ctx, e.admin, q)
		if err != nil {
			t.Fatalf("list %+v: %v", q, err)
		}
		f, err := e.svc.Facets(e.ctx, e.admin, q)
		if err != nil {
			t.Fatal(err)
		}
		return titles(page.Items), *page.Total, f
	}
	for text, want := range map[string][]string{
		"dun":      {"Dune", "Dune Part Two"},
		" DUNE  ":  {"Dune", "Dune Part Two"},
		"dune two": {"Dune Part Two"},
		"xpans":    {"The Expanse"}, // fragment
		"policier": {"Heat"},        // genre
		"!!":       nil,             // nothing searchable: nothing, not everything
		"zzz":      nil,
	} {
		got, total, f := list(catalog.Query{Text: text})
		if !slices.Equal(got, want) || total != len(want) || f.Total != len(want) {
			t.Errorf("q %q = %v (total %d, facets %d), want %v", text, got, total, f.Total, want)
		}
	}
	// With the other filters: kind and year.
	if got, _, _ := list(catalog.Query{Text: "dune", YearMin: 2022}); !slices.Equal(got, []string{"Dune Part Two"}) {
		t.Errorf("dune from 2022 = %v", got)
	}
	if got, _, _ := list(catalog.Query{Text: "xpans", Kind: catalog.Movie}); got != nil {
		t.Errorf("xpans among films = %v", got)
	}
	// Pages carry the text on.
	page, err := e.svc.List(e.ctx, e.admin, catalog.Query{Text: "dune", Sort: catalog.SortTitle, Limit: 1})
	if err != nil || page.NextCursor == nil {
		t.Fatalf("first page: %v", err)
	}
	next, err := e.svc.List(e.ctx, e.admin, catalog.Query{Text: "dune", Sort: catalog.SortTitle, Limit: 1, Cursor: *page.NextCursor})
	if err != nil || !slices.Equal(titles(next.Items), []string{"Dune Part Two"}) || next.NextCursor != nil {
		t.Errorf("second page = %v, %v", titles(next.Items), err)
	}
	// Rights still apply: a child limited to 10 sees no unrated film.
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age10}}
	if page, err := e.svc.List(e.ctx, kid, catalog.Query{Text: "dune"}); err != nil || len(page.Items) != 0 {
		t.Errorf("kid = %v, %v", titles(page.Items), err)
	}
	long := strings.Repeat("a", 201)
	if _, err := e.svc.List(e.ctx, e.admin, catalog.Query{Text: long}); !errors.Is(err, catalog.ErrBadQuery) {
		t.Errorf("201 characters: %v", err)
	}
}
