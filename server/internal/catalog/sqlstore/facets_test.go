package sqlstore_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

func (e *env) setGenres(itemID id.ID, genres ...string) {
	e.t.Helper()
	raw, err := json.Marshal(genres)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.svc.Correct(e.ctx, e.admin, itemID, catalog.Correction{"genres": raw}); err != nil {
		e.t.Fatal(err)
	}
}

func TestListFiltersTotalAndFacets(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Ancien (1990).mkv", "a")
	e.write("Films", "Moyen (2000).mkv", "b")
	e.write("Films", "Recent (2020) 2160p.mkv", "c")
	e.write("Films", "Sans date.mkv", "d")
	e.sync("Films")
	ids := e.byTitle()
	e.setGenres(ids["Ancien"], "Drame", "Action")
	e.setGenres(ids["Moyen"], "drame")
	e.setGenres(ids["Recent"], "Action")

	show := func(q catalog.Query) ([]string, int) {
		t.Helper()
		q.Sort = catalog.SortTitle
		page, err := e.svc.List(e.ctx, e.admin, q)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total == nil {
			t.Fatal("first page without a total")
		}
		return titles(page.Items), *page.Total
	}
	for name, c := range map[string]struct {
		q    catalog.Query
		want []string
	}{
		"nothing":    {catalog.Query{}, []string{"Ancien", "Moyen", "Recent", "Sans date"}},
		"from":       {catalog.Query{YearMin: 2000}, []string{"Moyen", "Recent"}},
		"until":      {catalog.Query{YearMax: 2000}, []string{"Ancien", "Moyen"}},
		"one year":   {catalog.Query{YearMin: 1990, YearMax: 1990}, []string{"Ancien"}},
		"4K":         {catalog.Query{Quality: catalog.Quality2160p}, []string{"Recent"}},
		"HDR":        {catalog.Query{Quality: catalog.QualityHDR}, []string{"Recent"}},
		"together":   {catalog.Query{Genre: "action", YearMax: 2000}, []string{"Ancien"}},
		"no such":    {catalog.Query{Genre: "drame", Quality: catalog.Quality2160p}, nil},
		"other kind": {catalog.Query{Kind: catalog.Series}, nil},
	} {
		got, total := show(c.q)
		if !slices.Equal(got, c.want) || total != len(c.want) {
			t.Errorf("%s: %v, total %d, want %v", name, got, total, c.want)
		}
	}

	// The total counts every page, and only the first page says it.
	page, err := e.svc.List(e.ctx, e.admin, catalog.Query{Sort: catalog.SortTitle, Limit: 1})
	if err != nil || page.Total == nil || *page.Total != 4 || page.NextCursor == nil {
		t.Fatalf("first page: %+v, %v", page, err)
	}
	if page, err = e.svc.List(e.ctx, e.admin, catalog.Query{Sort: catalog.SortTitle, Limit: 1, Cursor: *page.NextCursor}); err != nil || page.Total != nil {
		t.Fatalf("next page: %+v, %v", page, err)
	}

	for name, bad := range map[string]catalog.Query{"quality": {Quality: "8k"}, "years": {YearMin: 2020, YearMax: 2000}} {
		if _, err := e.svc.List(e.ctx, e.admin, bad); !errors.Is(err, catalog.ErrBadQuery) {
			t.Errorf("list, %s: %v", name, err)
		}
		if _, err := e.svc.Facets(e.ctx, e.admin, bad); !errors.Is(err, catalog.ErrBadQuery) {
			t.Errorf("facets, %s: %v", name, err)
		}
	}

	// Everything on offer. Two spellings of a genre are one choice.
	f, err := e.svc.Facets(e.ctx, e.admin, catalog.Query{})
	if err != nil {
		t.Fatal(err)
	}
	type gs = []catalog.FacetCount[string]
	if f.Total != 4 || len(f.Genres) != 2 || f.Genres[0] != (catalog.FacetCount[string]{Value: "Action", Count: 2}) || f.Genres[1].Count != 2 ||
		!reflect.DeepEqual(f.Years, []catalog.FacetCount[int]{{Value: 2020, Count: 1}, {Value: 2000, Count: 1}, {Value: 1990, Count: 1}}) ||
		!reflect.DeepEqual(f.Qualities, gs{{Value: catalog.Quality2160p, Count: 1}, {Value: catalog.QualityHDR, Count: 1}}) {
		t.Fatalf("all: %+v", f)
	}
	// Each choice finds what it announces.
	for _, g := range f.Genres {
		if _, total := show(catalog.Query{Genre: g.Value}); total != g.Count {
			t.Errorf("genre %s: %d, announced %d", g.Value, total, g.Count)
		}
	}
	for _, y := range f.Years {
		if _, total := show(catalog.Query{YearMin: y.Value, YearMax: y.Value}); total != y.Count {
			t.Errorf("year %d: %d, announced %d", y.Value, total, y.Count)
		}
	}
	for _, q := range f.Qualities {
		if _, total := show(catalog.Query{Quality: q.Value}); total != q.Count {
			t.Errorf("quality %s: %d, announced %d", q.Value, total, q.Count)
		}
	}
	// A filter keeps its own choices and narrows the others.
	if f, err = e.svc.Facets(e.ctx, e.admin, catalog.Query{Genre: "ACTION"}); err != nil {
		t.Fatal(err)
	}
	if f.Total != 2 || len(f.Genres) != 2 || len(f.Years) != 2 || len(f.Qualities) != 2 {
		t.Fatalf("under a genre: %+v", f)
	}
	if f, err = e.svc.Facets(e.ctx, e.admin, catalog.Query{Quality: catalog.Quality2160p}); err != nil {
		t.Fatal(err)
	}
	if f.Total != 1 || !reflect.DeepEqual(f.Genres, gs{{Value: "Action", Count: 1}}) || len(f.Qualities) != 2 {
		t.Fatalf("under a quality: %+v", f)
	}

	// A film whose file left stops counting.
	if err := os.Remove(filepath.Join(e.dirs["Films"], "Recent (2020) 2160p.mkv")); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	if f, err = e.svc.Facets(e.ctx, e.admin, catalog.Query{}); err != nil || f.Total != 3 || len(f.Qualities) != 0 {
		t.Fatalf("after removal: %+v, %v", f, err)
	}
	if _, total := show(catalog.Query{}); total != 3 {
		t.Fatalf("total after removal: %d", total)
	}
}

func TestFacetsStayWithinRights(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Secret (1999).mkv", "a")
	e.write("Perso", "Vacances/Bretagne_2024.mp4", "b")
	e.sync("Films")
	e.sync("Perso")
	e.setGenres(e.byTitle()["Secret"], "Thriller")
	films, perso := e.srcs["Films"].LibraryID, e.srcs["Perso"].LibraryID

	// Another library: neither its films, nor its count, nor its genres.
	other := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{LibraryIDs: []id.ID{perso}, AgeLimit: identity.AgeNone}}
	f, err := e.svc.Facets(e.ctx, other, catalog.Query{})
	if err != nil || f.Total != 1 || len(f.Genres) != 0 {
		t.Fatalf("other library: %+v, %v", f, err)
	}
	f, err = e.svc.Facets(e.ctx, other, catalog.Query{Libraries: []id.ID{films}})
	if err != nil || f.Total != 0 || f.Genres == nil || f.Years == nil || f.Qualities == nil {
		t.Fatalf("a library filter widened the rights: %+v, %v", f, err)
	}
	page, err := e.svc.List(e.ctx, other, catalog.Query{Libraries: []id.ID{films}})
	if err != nil || page.Total == nil || *page.Total != 0 {
		t.Fatalf("list of a refused library: %+v, %v", page, err)
	}
	// An age limit: a work of unknown age counts for nobody under it.
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age12}}
	if f, err = e.svc.Facets(e.ctx, kid, catalog.Query{}); err != nil || f.Total != 0 || len(f.Genres) != 0 || len(f.Years) != 0 {
		t.Fatalf("under an age limit: %+v, %v", f, err)
	}
	if page, err = e.svc.List(e.ctx, kid, catalog.Query{}); err != nil || page.Total == nil || *page.Total != 0 {
		t.Fatalf("list under an age limit: %+v, %v", page, err)
	}
}

// The choices are kept from one opening of a list to the next, and made again once the library says it
// changed (audit 2026-12).
func TestFacetsAreKeptUntilAChange(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.sync("Films")
	total := func() int {
		t.Helper()
		f, err := e.svc.Facets(e.ctx, e.admin, catalog.Query{})
		if err != nil {
			t.Fatal(err)
		}
		return f.Total
	}
	if n := total(); n != 1 {
		t.Fatalf("%d films", n)
	}
	e.sql(`UPDATE media_files SET presence = 'deleted'`)
	if n := total(); n != 1 {
		t.Fatalf("counted again: %d", n)
	}
	e.libs.CatalogChanged(e.srcs["Films"].LibraryID)
	if n := total(); n != 0 {
		t.Fatalf("%d films kept after the change", n)
	}
}
