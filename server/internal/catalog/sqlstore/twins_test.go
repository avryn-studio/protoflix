package sqlstore_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"protoflix/server/internal/catalog"
	fedstore "protoflix/server/internal/federation/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
)

// The same film in two libraries of this server shows once, by its best
// picture; the other copy is on its page ("also"). A list of one library
// shows all it holds (revue V1, 2.5: L'Odyssée in HDR10 and Dolby Vision).
func TestFilmHeldTwiceHereShowsOnce(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "Films 4K")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := e.libs.Create(e.ctx, e.admin, "Films 4K", library.Movies, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	e.dirs["Films 4K"], e.srcs["Films 4K"], e.kinds["Films 4K"] = dir, l.Sources[0], library.Movies
	e.svc.SetTwins(fedstore.New(e.db).Twins)

	e.write("Films", "Dune (2021).mkv", "dune hd")
	e.write("Films", "Tenet (2020).mkv", "tenet")
	e.sync("Films")
	e.write("Films 4K", "Dune (2021) 2160p.mkv", "dune 4k")
	e.sync("Films 4K")

	all := e.list(e.admin, catalog.Query{Sort: catalog.SortTitle})
	if got := titles(all); !slices.Equal(got, []string{"Dune", "Tenet"}) {
		t.Fatalf("list: %v", got)
	}
	var dune catalog.Summary
	for _, s := range all {
		if s.Title == "Dune" {
			dune = s
		}
	}
	d, err := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, dune.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(d.Badges, catalog.Badge2160p) {
		t.Fatalf("the 1080p copy is shown rather than the 4K one: %+v", d)
	}
	if len(d.Also) != 1 || d.Also[0].Origin != nil {
		t.Fatalf("also: %+v", d.Also)
	}
	other, err := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, d.Also[0].ID))
	if err != nil || len(other.Also) != 1 || other.Also[0].ID != dune.ID {
		t.Fatalf("the hidden copy does not lead back: %+v, %v", other.Also, err)
	}

	if got := e.search(e.admin, "dune"); !slices.Equal(got, []string{"Dune"}) {
		t.Fatalf("search: %v", got)
	}
	if fc, err := e.svc.Facets(e.ctx, e.admin, catalog.Query{}); err != nil || fc.Total != 2 {
		t.Fatalf("facets: %+v, %v", fc, err)
	}

	// V2: an administrator chooses the copy the card shows, then gives the
	// choice back.
	card := func(itemID string) *catalog.CardChoice {
		t.Helper()
		d, err := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, itemID))
		if err != nil || d.Admin == nil {
			t.Fatalf("detail: %+v, %v", d, err)
		}
		return d.Admin.Card
	}
	if c := card(dune.ID); c == nil || !c.Shown || c.Chosen {
		t.Fatalf("4K, automatic: %+v", c)
	}
	if err := e.svc.ChooseCard(e.ctx, e.admin, decode(t, id.Item, other.ID), false); err != nil {
		t.Fatal(err)
	}
	shown := func() string {
		t.Helper()
		for _, s := range e.list(e.admin, catalog.Query{Sort: catalog.SortTitle}) {
			if s.Title == "Dune" {
				return s.ID
			}
		}
		return ""
	}
	if got := shown(); got != other.ID {
		t.Fatalf("the copy chosen is not the one listed: %s", got)
	}
	if c := card(other.ID); c == nil || !c.Shown || !c.Chosen {
		t.Fatalf("1080p, chosen: %+v", c)
	}
	if c := card(dune.ID); c == nil || c.Shown || c.Chosen {
		t.Fatalf("4K, not chosen: %+v", c)
	}
	// Choosing the other one forgets the first choice.
	if err := e.svc.ChooseCard(e.ctx, e.admin, decode(t, id.Item, dune.ID), false); err != nil {
		t.Fatal(err)
	}
	if c := card(other.ID); c == nil || c.Shown || c.Chosen {
		t.Fatalf("first choice kept: %+v", c)
	}
	if err := e.svc.ChooseCard(e.ctx, e.admin, decode(t, id.Item, other.ID), true); err != nil {
		t.Fatal(err)
	}
	if got := shown(); got != dune.ID {
		t.Fatalf("automatic again: %s", got)
	}
	if c := card(dune.ID); c == nil || !c.Shown || c.Chosen {
		t.Fatalf("automatic again: %+v", c)
	}
	// Only for an administrator, and only for a work held twice.
	member := e.account(identity.AgeNone)
	if err := e.svc.ChooseCard(e.ctx, member, decode(t, id.Item, other.ID), false); err == nil {
		t.Fatal("a member chose")
	}
	for _, s := range all {
		if s.Title == "Tenet" {
			if err := e.svc.ChooseCard(e.ctx, e.admin, decode(t, id.Item, s.ID), false); !errors.Is(err, catalog.ErrNotTwin) {
				t.Fatalf("held once: %v", err)
			}
			if c := card(s.ID); c != nil {
				t.Fatalf("held once: %+v", c)
			}
		}
	}
	// One library: what it holds, all of it.
	films := e.srcs["Films"].LibraryID
	if got := titles(e.list(e.admin, catalog.Query{Libraries: []id.ID{films}, Sort: catalog.SortTitle})); !slices.Equal(got, []string{"Dune", "Tenet"}) {
		t.Fatalf("list of one library: %v", got)
	}
}
