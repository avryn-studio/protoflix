package sqlstore_test

import (
	"errors"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// V2, catalogue: a saga's missing work goes into the account's wishes; once
// a work with its id arrives, the wish leads to it.
func TestWishesFromASaga(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021).mkv", "dune")
	e.sync("Films")
	f := &knowingTMDB{creditedTMDB: &creditedTMDB{fakeTMDB: &fakeTMDB{calls: map[string]int{}}}}
	if _, err := catalog.NewMatcher(e.store, nil).MatchLibrary(e.ctx, f, e.srcs["Films"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	e.svc.SetCuration(e.store, func(source string) metadata.Provider {
		if source == "provider:tmdb" {
			return f
		}
		return nil
	})
	me := e.account(identity.AgeNone)
	saga := decode(t, id.Collection, mustDetail(t, e, id.Encode(id.Item, e.byTitle()["Dune"])).Collection.ID)
	if _, err := e.svc.GetCollection(e.ctx, me, saga); err != nil { // the parts are asked here
		t.Fatal(err)
	}

	if err := e.svc.AddWish(e.ctx, me, saga, "nope"); !errors.Is(err, catalog.ErrNotWishable) {
		t.Fatalf("a work the saga does not list: %v", err)
	}
	for range 2 { // twice: kept once
		if err := e.svc.AddWish(e.ctx, me, saga, "693134"); err != nil {
			t.Fatal(err)
		}
	}
	list, err := e.svc.Wishes(e.ctx, me)
	if err != nil || len(list) != 1 {
		t.Fatalf("wishes: %+v, %v", list, err)
	}
	w := list[0]
	if w.ID != "tmdb-693134" || w.Title != "Dune : Deuxième partie" || w.Year == nil || *w.Year != 2024 || w.PosterURL == nil || w.ItemID != nil ||
		w.CollectionID == nil || *w.CollectionID != id.Encode(id.Collection, saga) {
		t.Fatalf("wish: %+v", w)
	}
	cv, err := e.svc.GetCollection(e.ctx, me, saga)
	if err != nil || cv.Parts[1].ID != "693134" || !cv.Parts[1].Wished || cv.Parts[2].Wished || cv.Parts[0].Wished {
		t.Fatalf("saga parts: %+v, %v", cv.Parts, err)
	}
	// Under an age limit, a work that is not here has no known age: not named, not wished (audit 2026-12, D7).
	kid := e.account(identity.Age16)
	kid.AccountID = me.AccountID
	if cv, err := e.svc.GetCollection(e.ctx, kid, saga); err == nil {
		for _, p := range cv.Parts {
			if p.ItemID == nil {
				t.Errorf("a limited account reads %q, which is not here", p.Title)
			}
		}
	} else {
		t.Fatal(err)
	}
	if err := e.svc.AddWish(e.ctx, kid, saga, "693134"); !errors.Is(err, catalog.ErrNotWishable) {
		t.Errorf("a limited account wishes a work it may not see: %v", err)
	}
	// Another account has its own wishes.
	other := e.account(identity.AgeNone)
	if list, err := e.svc.Wishes(e.ctx, other); err != nil || len(list) != 0 {
		t.Fatalf("other account: %+v, %v", list, err)
	}

	arrivals := func(p identity.Principal) (out []string) {
		t.Helper()
		if err := e.svc.TellArrived(e.ctx, p, func(w catalog.ArrivedWish) error { out = append(out, w.Wish.Title); return nil }); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if who, err := e.svc.Wishers(e.ctx); err != nil || len(who) != 1 || who[0] != me.AccountID || len(arrivals(me)) != 0 {
		t.Fatalf("still waiting: %v, %v", who, err)
	}

	// The work arrives: the wish leads to it, and the saga no longer offers it.
	e.write("Films", "Dune Part Two (2024).mkv", "dune2")
	e.sync("Films")
	e.sql(`INSERT INTO external_ids (item_id, library_id, provider, external_id)
SELECT id, library_id, 'tmdb', '693134' FROM media_items WHERE title = 'Dune Part Two'`)
	list, err = e.svc.Wishes(e.ctx, me)
	if err != nil || len(list) != 1 || list[0].ItemID == nil || *list[0].ItemID != id.Encode(id.Item, e.byTitle()["Dune Part Two"]) {
		t.Fatalf("arrived: %+v, %v", list, err)
	}
	if cv, _ := e.svc.GetCollection(e.ctx, me, saga); cv.Parts[1].ItemID == nil || cv.Parts[1].Wished {
		t.Fatalf("held part still wished: %+v", cv.Parts[1])
	}

	// Told where the account sees it, once; a failed telling is tried again.
	blind := me
	blind.Policy = identity.Policy{AgeLimit: identity.AgeNone}
	if got := arrivals(blind); len(got) != 0 {
		t.Fatalf("told of a work out of sight: %v", got)
	}
	if err := e.svc.TellArrived(e.ctx, me, func(catalog.ArrivedWish) error { return errors.New("no") }); err == nil {
		t.Fatal("the failure is lost")
	}
	if got := arrivals(me); len(got) != 1 || got[0] != "Dune : Deuxième partie" {
		t.Fatalf("arrival: %v", got)
	}
	if got := arrivals(me); len(got) != 0 {
		t.Fatalf("told twice: %v", got)
	}
	if who, _ := e.svc.Wishers(e.ctx); len(who) != 0 {
		t.Fatalf("still waiting: %v", who)
	}

	// Removed; a malformed id changes nothing and says so.
	if err := e.svc.RemoveWish(e.ctx, me, "tmdb-693134"); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.svc.Wishes(e.ctx, me); len(list) != 0 {
		t.Fatalf("after removal: %+v", list)
	}
	if err := e.svc.RemoveWish(e.ctx, me, "x"); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("malformed id: %v", err)
	}
	// A saga the account cannot see: nothing to wish from.
	kid = identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age10}}
	if err := e.svc.AddWish(e.ctx, kid, saga, "693134"); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("hidden saga: %v", err)
	}
}
