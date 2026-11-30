package sqlstore_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	if err := m.Apply(e.ctx, f, itemID, catalog.Movie, "438631"); err != nil { // the provider says "Dune"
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
