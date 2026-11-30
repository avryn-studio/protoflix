package sqlstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// creditedTMDB adds who made the works of fakeTMDB, and a saga for Dune.
type creditedTMDB struct {
	*fakeTMDB
	details int
}

func (f *creditedTMDB) Details(ctx context.Context, k metadata.Kind, xid string) (metadata.Details, error) {
	f.details++
	d, err := f.fakeTMDB.Details(ctx, k, xid)
	if err != nil {
		return d, err
	}
	d.Credits = []metadata.Credit{
		{ID: "137427", Name: "Denis Villeneuve", Role: metadata.RoleDirector, PhotoPath: "/denis.jpg"},
		{ID: "1190668", Name: "Timothée Chalamet", Role: metadata.RoleActor, Character: "Paul Atréides", PhotoPath: "/timothee.jpg"},
		{ID: "1190668", Name: "Timothée Chalamet", Role: metadata.RoleActor, Character: "Encore lui"},
		{ID: "505710", Name: "Zendaya", Role: metadata.RoleActor, Character: "Chani"},
	}
	d.Collection = &metadata.CollectionRef{ID: "726871", Name: "Dune : la saga", PosterPath: "/saga.jpg", BackdropPath: "/sagaback.jpg"}
	return d, nil
}

func TestCreditsAndSagasFollowTheRights(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021).mkv", "dune")
	e.write("Films", "Autre (2001).mkv", "autre")
	e.sync("Films")
	f := &creditedTMDB{fakeTMDB: &fakeTMDB{calls: map[string]int{}}}
	m := catalog.NewMatcher(e.store, nil)
	films := e.srcs["Films"].LibraryID
	if _, err := m.MatchLibrary(e.ctx, f, films, nil); err != nil {
		t.Fatal(err)
	}
	dune := e.byTitle()["Dune"]
	d, err := e.svc.Get(e.ctx, e.admin, dune)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, c := range d.Credits {
		names = append(names, c.Role+":"+c.Name)
	}
	if !slices.Equal(names, []string{"director:Denis Villeneuve", "actor:Timothée Chalamet", "actor:Zendaya"}) {
		t.Fatalf("credits: %v", names)
	}
	if c := d.Credits[1]; c.Character != "Paul Atréides" || c.PhotoURL == nil {
		t.Fatalf("actor: %+v", c)
	}
	if d.Credits[2].PhotoURL != nil {
		t.Fatalf("no photo: %+v", d.Credits[2])
	}
	if d.Collection == nil || d.Collection.Name != "Dune : la saga" {
		t.Fatalf("saga: %+v", d.Collection)
	}
	person := decode(t, id.Person, d.Credits[0].PersonID)
	saga := decode(t, id.Collection, d.Collection.ID)

	// A work without saga or credits still answers empty lists.
	other, err := e.svc.Get(e.ctx, e.admin, e.byTitle()["Autre"])
	if err != nil || other.Credits == nil || len(other.Credits) != 0 || other.Collection != nil {
		t.Fatalf("other: %+v, %v", other, err)
	}

	// From a person or a saga to the works.
	if got := titles(e.list(e.admin, catalog.Query{Person: &person})); !slices.Equal(got, []string{"Dune"}) {
		t.Fatalf("works of the person: %v", got)
	}
	if got := titles(e.list(e.admin, catalog.Query{Saga: &saga})); !slices.Equal(got, []string{"Dune"}) {
		t.Fatalf("works of the saga: %v", got)
	}
	if fc, err := e.svc.Facets(e.ctx, e.admin, catalog.Query{Saga: &saga}); err != nil || fc.Total != 1 {
		t.Fatalf("facets of the saga: %+v, %v", fc, err)
	}
	stranger := id.New()
	if got := e.list(e.admin, catalog.Query{Person: &stranger}); len(got) != 0 {
		t.Fatalf("unknown person: %v", got)
	}

	// Search by the name of a person or a saga, accents ignored, title first.
	for _, q := range []string{"timothee", "villeneuve", "saga"} {
		if got := e.search(e.admin, q); !slices.Equal(got, []string{"Dune"}) {
			t.Errorf("search %s: %v", q, got)
		}
	}

	// Within the rights: another library, or an age limit, sees nobody.
	perso := e.srcs["Perso"].LibraryID
	other2 := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{LibraryIDs: []id.ID{perso}, AgeLimit: identity.AgeNone}}
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age10}}
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET age_min = 16 WHERE title = 'Dune'`); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]identity.Principal{"other library": other2, "age limit": kid} {
		if _, err := e.svc.GetPerson(e.ctx, p, person); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("%s: person: %v", name, err)
		}
		if _, err := e.svc.PersonPhoto(e.ctx, p, nil, person, 0); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("%s: photo: %v", name, err)
		}
		if _, err := e.svc.GetCollection(e.ctx, p, saga); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("%s: saga: %v", name, err)
		}
		if _, err := e.svc.CollectionArtwork(e.ctx, p, nil, saga, "poster", 0); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("%s: saga image: %v", name, err)
		}
		if list, err := e.svc.Collections(e.ctx, p, catalog.Query{}); err != nil || list == nil || len(list) != 0 {
			t.Errorf("%s: sagas: %+v, %v", name, list, err)
		}
		if got := e.list(p, catalog.Query{Person: &person}); len(got) != 0 {
			t.Errorf("%s: works: %v", name, got)
		}
		if got := e.search(p, "timothee"); len(got) != 0 {
			t.Errorf("%s: search: %v", name, got)
		}
	}
	if pv, err := e.svc.GetPerson(e.ctx, e.admin, person); err != nil || pv.Name != "Denis Villeneuve" || pv.PhotoURL == nil {
		t.Fatalf("person: %+v, %v", pv, err)
	}
	if list, err := e.svc.Collections(e.ctx, e.admin, catalog.Query{}); err != nil || len(list) != 1 || list[0].ItemCount != 1 || list[0].PosterURL == nil {
		t.Fatalf("sagas: %+v, %v", list, err)
	}

	// Images come through the cache.
	cache := &catalog.ArtworkCache{Dir: t.TempDir(), Provider: func(string) metadata.Provider { return f }}
	f.imageBytes = []byte("jpeg")
	if img, err := e.svc.PersonPhoto(e.ctx, e.admin, cache, person, 0); err != nil || img.Path == "" {
		t.Fatalf("photo: %+v, %v", img, err)
	}
	if f.lastSize != "h632" {
		t.Fatalf("photo size: %s", f.lastSize)
	}
	if _, err := e.svc.CollectionArtwork(e.ctx, e.admin, cache, saga, "backdrop", 0); err != nil || f.lastSize != "w1280" {
		t.Fatalf("saga image: %s, %v", f.lastSize, err)
	}
	if _, err := e.svc.CollectionArtwork(e.ctx, e.admin, cache, saga, "logo", 0); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("unknown kind: %v", err)
	}

	// A correction stays locked when the work is asked again, and the work
	// still gets what it lacked.
	if _, err := e.svc.Correct(e.ctx, e.admin, dune, catalog.Correction{"title": json.RawMessage(`"Dune corrigé"`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `DELETE FROM item_credits; UPDATE media_items SET provider_checked_at = NULL WHERE id = ?`, dune.Bytes()); err != nil {
		t.Fatal(err)
	}
	before := f.details
	if _, err := m.MatchLibrary(e.ctx, f, films, nil); err != nil {
		t.Fatal(err)
	}
	if f.details == before {
		t.Fatal("a corrected work with a provider id was not asked again")
	}
	if d, err = e.svc.Get(e.ctx, e.admin, dune); err != nil || d.Title != "Dune corrigé" || len(d.Credits) != 3 {
		t.Fatalf("corrected: %q, %d credits, %v", d.Title, len(d.Credits), err)
	}

	// Nobody refers to them any more: forgotten.
	if _, err := e.db.Writer().ExecContext(e.ctx, `DELETE FROM item_credits; DELETE FROM item_collections`); err != nil {
		t.Fatal(err)
	}
	if err := m.PurgeUnused(e.ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := e.db.Writer().QueryRowContext(e.ctx, `SELECT (SELECT count(*) FROM people) + (SELECT count(*) FROM collections)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("left: %d, %v", left, err)
	}
}
