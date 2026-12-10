package sqlstore_test

import (
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// V2, catalogue: a search also finds a person by a fragment of their name,
// the sagas and the genres by name, all within the account's rights.
func TestSearchFindsFragmentsSagasAndGenres(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021).mkv", "dune")
	e.write("Films", "Heat (1995).mkv", "heat")
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e")
	e.sync("Films")
	e.sync("Séries")
	f := &creditedTMDB{fakeTMDB: &fakeTMDB{calls: map[string]int{}}}
	if _, err := catalog.NewMatcher(e.store, nil).MatchLibrary(e.ctx, f, e.srcs["Films"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	ids := e.byTitle()
	e.setGenres(ids["Dune"], "Science-Fiction", "Aventure")
	e.setGenres(ids["Heat"], "Policier", "Drame")
	e.setGenres(ids["The Expanse"], "Science-Fiction")

	search := func(p identity.Principal, q string) catalog.Page {
		t.Helper()
		page, err := e.svc.Search(e.ctx, p, q, "", 0)
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		return page
	}
	// A fragment of a name, accents ignored; whole words still first.
	if page := search(e.admin, "lamet"); len(page.People) != 1 || page.People[0].Name != "Timothée Chalamet" {
		t.Errorf("lamet: people %+v", page.People)
	}
	if page := search(e.admin, "endaya"); len(page.People) != 1 || page.People[0].Name != "Zendaya" {
		t.Errorf("endaya: people %+v", page.People)
	}
	if page := search(e.admin, "ze"); len(page.People) != 1 { // two letters: words only
		t.Errorf("ze: people %+v", page.People)
	}
	// A saga by a fragment of its name, accents and case ignored.
	for _, q := range []string{"saga", "DUNE : LA", "a sag"} {
		if page := search(e.admin, q); len(page.Sagas) != 1 || page.Sagas[0].Name != "Dune : la saga" || page.Sagas[0].ItemCount != 1 {
			t.Errorf("%q: sagas %+v", q, page.Sagas)
		}
	}
	if page := search(e.admin, "heat"); len(page.Sagas) != 0 || len(page.Genres) != 0 {
		t.Errorf("heat: sagas %+v, genres %+v", page.Sagas, page.Genres)
	}
	// A genre by its words, the last one a prefix, counted by kind.
	page := search(e.admin, "science fi")
	if len(page.Genres) != 1 || page.Genres[0] != (catalog.GenreHit{Name: "Science-Fiction", Movies: 1, Series: 1}) {
		t.Errorf("science fi: genres %+v", page.Genres)
	}
	if page := search(e.admin, "poli"); len(page.Genres) != 1 || page.Genres[0].Name != "Policier" || page.Genres[0].Movies != 1 {
		t.Errorf("poli: genres %+v", page.Genres)
	}
	// Only on the first page.
	if page := search(e.admin, "science fi"); page.NextCursor != nil {
		t.Fatalf("one page expected")
	}
	// Rights: a child who sees no unrated work finds no saga, genre or person.
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age10}}
	if page := search(kid, "dune"); len(page.Sagas)+len(page.Genres)+len(page.People) != 0 {
		t.Errorf("kid: %+v %+v %+v", page.Sagas, page.Genres, page.People)
	}
	if page := search(kid, "science"); len(page.Genres) != 0 {
		t.Errorf("kid genres: %+v", page.Genres)
	}
}
