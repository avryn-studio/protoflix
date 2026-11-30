package sqlstore_test

import (
	"context"
	"errors"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// knowingTMDB also knows people and sagas.
type knowingTMDB struct {
	*creditedTMDB
	people, sagas int
	down          bool
}

func (f *knowingTMDB) Person(_ context.Context, xid string) (metadata.PersonDetails, error) {
	f.people++
	if f.down {
		return metadata.PersonDetails{}, metadata.ErrUnavailable
	}
	if xid != "1190668" {
		return metadata.PersonDetails{}, metadata.ErrNotFound
	}
	return metadata.PersonDetails{Biography: "Acteur franco-américain.", Birthday: "1995-12-27", Birthplace: "New York"}, nil
}

func (f *knowingTMDB) Saga(_ context.Context, xid string) ([]metadata.SagaPart, error) {
	f.sagas++
	if xid != "726871" {
		return nil, metadata.ErrNotFound
	}
	return []metadata.SagaPart{{ID: "438631", Title: "Dune", Year: 2021, PosterPath: "/d1.jpg"},
		{ID: "693134", Title: "Dune : Deuxième partie", Year: 2024, PosterPath: "/d2.jpg"}, {ID: "1170608", Title: "Dune : Troisième partie"}}, nil
}

// revue V1, 2.6 to 2.8: people found by name, their role in each work and
// what the provider says of them; a saga's works, held here or not.
func TestPeopleAndSagaPages(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021).mkv", "dune")
	e.sync("Films")
	f := &knowingTMDB{creditedTMDB: &creditedTMDB{fakeTMDB: &fakeTMDB{calls: map[string]int{}}}}
	films := e.srcs["Films"].LibraryID
	if _, err := catalog.NewMatcher(e.store, nil).MatchLibrary(e.ctx, f, films, nil); err != nil {
		t.Fatal(err)
	}
	e.svc.SetCuration(e.store, func(source string) metadata.Provider {
		if source == "provider:tmdb" {
			return f
		}
		return nil
	})
	dune := id.Encode(id.Item, e.byTitle()["Dune"])

	// Search: the work, and the person by their name, accents ignored.
	page, err := e.svc.Search(e.ctx, e.admin, "timothee chal", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || len(page.People) != 1 || page.People[0].Name != "Timothée Chalamet" || page.People[0].WorkCount != 1 ||
		page.People[0].PhotoURL == nil || page.People[0].Biography != "" || page.People[0].Credits != nil {
		t.Fatalf("search: %+v, people %+v", titles(page.Items), page.People)
	}
	if page, _ := e.svc.Search(e.ctx, e.admin, "dune", "", 0); len(page.People) != 0 {
		t.Fatalf("a title finds people: %+v", page.People)
	}
	timothee := decode(t, id.Person, page.People[0].ID)

	// Their page: what they played, and what the provider says, asked once.
	pv, err := e.svc.GetPerson(e.ctx, e.admin, timothee)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Biography != "Acteur franco-américain." || pv.Birthday != "1995-12-27" || pv.Deathday != "" || pv.Birthplace != "New York" {
		t.Fatalf("details: %+v", pv)
	}
	if len(pv.Credits) != 1 || pv.Credits[0] != (catalog.PersonCreditView{ItemID: dune, Role: "actor", Character: "Paul Atréides"}) {
		t.Fatalf("credits: %+v", pv.Credits)
	}
	if pv, err = e.svc.GetPerson(e.ctx, e.admin, timothee); err != nil || pv.Biography == "" || f.people != 1 {
		t.Fatalf("asked again: %d, %+v, %v", f.people, pv, err)
	}
	// Unknown at the provider: asked once, nothing more said.
	denis := decode(t, id.Person, mustDetail(t, e, dune).Credits[0].PersonID)
	for range 2 {
		if pv, err = e.svc.GetPerson(e.ctx, e.admin, denis); err != nil || pv.Biography != "" || pv.Credits[0].Role != "director" {
			t.Fatalf("director: %+v, %v", pv, err)
		}
	}
	if f.people != 2 {
		t.Fatalf("unknown person asked %d times", f.people)
	}
	// The provider down: the page answers, and it is left alone a while.
	f.down = true
	zendaya := decode(t, id.Person, mustDetail(t, e, dune).Credits[2].PersonID)
	for range 2 {
		if pv, err = e.svc.GetPerson(e.ctx, e.admin, zendaya); err != nil || pv.Name != "Zendaya" {
			t.Fatalf("provider down: %+v, %v", pv, err)
		}
	}
	if f.people != 3 {
		t.Fatalf("a provider down asked %d times", f.people-2)
	}
	f.down = false

	// The saga: every work, the one held leads to it.
	saga := decode(t, id.Collection, mustDetail(t, e, dune).Collection.ID)
	cv, err := e.svc.GetCollection(e.ctx, e.admin, saga)
	if err != nil {
		t.Fatal(err)
	}
	if cv.ItemCount != 1 || len(cv.Parts) != 3 {
		t.Fatalf("saga: %+v", cv)
	}
	if p := cv.Parts[0]; p.Title != "Dune" || p.ItemID == nil || *p.ItemID != dune || p.Year == nil || *p.Year != 2021 || p.PosterURL == nil {
		t.Fatalf("held: %+v", p)
	}
	if p := cv.Parts[1]; p.ItemID != nil || p.PosterURL == nil {
		t.Fatalf("absent: %+v", p)
	}
	if p := cv.Parts[2]; p.Year != nil || p.PosterURL != nil {
		t.Fatalf("not out yet: %+v", p)
	}
	if _, err := e.svc.GetCollection(e.ctx, e.admin, saga); err != nil || f.sagas != 1 {
		t.Fatalf("saga asked %d times, %v", f.sagas, err)
	}
	cache := &catalog.ArtworkCache{Dir: t.TempDir(), Provider: func(string) metadata.Provider { return f }}
	f.imageBytes = []byte("jpeg")
	if img, err := e.svc.SagaPartPoster(e.ctx, e.admin, cache, saga, "693134", 0); err != nil || img.Path == "" {
		t.Fatalf("poster of an absent work: %+v, %v", img, err)
	}
	if _, err := e.svc.SagaPartPoster(e.ctx, e.admin, cache, saga, "1", 0); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("a work not in the saga: %v", err)
	}

	// Within the rights: someone who cannot see Dune finds nobody.
	perso := e.srcs["Perso"].LibraryID
	other := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{LibraryIDs: []id.ID{perso}, AgeLimit: identity.AgeNone}}
	e.write("Perso", "vacances.mkv", "v")
	e.sync("Perso")
	if page, err := e.svc.Search(e.ctx, other, "timothee", "", 0); err != nil || len(page.People) != 0 {
		t.Fatalf("another library: %+v, %v", page.People, err)
	}
	if _, err := e.svc.SagaPartPoster(e.ctx, other, cache, saga, "693134", 0); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("another library, saga poster: %v", err)
	}

	// A name changed at the provider is found by its new name.
	e.sql(`UPDATE people SET name = 'Timothée Hal Chalamet' WHERE id = ?`, timothee.Bytes())
	if page, _ := e.svc.Search(e.ctx, e.admin, "hal", "", 0); len(page.People) != 1 {
		t.Fatalf("renamed: %+v", page.People)
	}
}

func mustDetail(t *testing.T, e *env, itemID string) catalog.Detail {
	t.Helper()
	d, err := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, itemID))
	if err != nil {
		t.Fatal(err)
	}
	return d
}
