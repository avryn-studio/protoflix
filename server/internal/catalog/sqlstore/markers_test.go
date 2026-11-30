package sqlstore_test

import (
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

func TestMarkersReachTheDetailOfTheirFile(t *testing.T) {
	e := newEnv(t)
	e.write("Séries", "Show/Season 1/Show.S01E01.mkv", "one")
	e.write("Séries", "Show/Season 1/Show.S01E02.mkv", "two")
	e.sync("Séries")
	lib := e.srcs["Séries"].LibraryID
	eps, err := e.store.MarkerEpisodes(e.ctx, lib)
	if err != nil || len(eps) != 2 || eps[0].SeasonID != eps[1].SeasonID || eps[0].Checked || eps[0].AudioIndex != 1 || eps[0].DurationMs != 7200000 {
		t.Fatalf("episodes: %+v, %v", eps, err)
	}
	if !slices.IsSortedFunc(eps, func(a, b catalog.MarkerEpisode) int {
		if a.RelPath < b.RelPath {
			return -1
		}
		return 1
	}) {
		t.Fatalf("order: %+v", eps)
	}
	want := []catalog.Marker{{Kind: catalog.MarkerRecap, StartMs: 2000, EndMs: 9000}, {Kind: catalog.MarkerIntro, StartMs: 10000, EndMs: 70000}, {Kind: catalog.MarkerCredits, StartMs: 7000000, EndMs: 7200000}}
	if err := e.store.SaveMarkers(e.ctx, eps, map[id.ID][]catalog.Marker{eps[0].FileID: want}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if eps, _ = e.store.MarkerEpisodes(e.ctx, lib); !eps[0].Checked || !eps[1].Checked {
		t.Fatalf("not checked: %+v", eps)
	}

	seasons := e.list(e.admin, catalog.Query{Kind: catalog.Series})
	kids, err := e.svc.Children(e.ctx, e.admin, decode(t, id.Item, seasons[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	ep, err := e.svc.Children(e.ctx, e.admin, decode(t, id.Item, kids.Items[0].ID))
	if err != nil || len(ep.Items) != 2 {
		t.Fatalf("episodes: %+v, %v", ep, err)
	}
	d, err := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, ep.Items[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Editions[0].Versions[0].Markers; !slices.Equal(got, want) {
		t.Fatalf("markers: %+v", got)
	}
	d, err = e.svc.Get(e.ctx, e.admin, decode(t, id.Item, ep.Items[1].ID))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Editions[0].Versions[0].Markers; got == nil || len(got) != 0 {
		t.Fatalf("none: %#v", got)
	}

	// A second comparison replaces what was found.
	if err := e.store.SaveMarkers(e.ctx, eps, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	d, _ = e.svc.Get(e.ctx, e.admin, decode(t, id.Item, ep.Items[0].ID))
	if got := d.Editions[0].Versions[0].Markers; len(got) != 0 {
		t.Fatalf("not replaced: %+v", got)
	}

	// The file changes: it is compared again.
	e.write("Séries", "Show/Season 1/Show.S01E01.mkv", "another content, longer")
	e.sync("Séries")
	eps, err = e.store.MarkerEpisodes(e.ctx, lib)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(eps, func(x catalog.MarkerEpisode) bool { return !x.Checked }) {
		t.Fatalf("a changed file stays checked: %+v", eps)
	}
}
