package downloads

import (
	"context"
	"testing"
)

// Every viewer learns the work its download became, with its picture, from
// the moment it is in the catalogue; a failed download shows none.
func TestViewsShowTheWork(t *testing.T) {
	e := newEnv(t)
	e.s.o.WorkOf = func(_ context.Context, d Download) (Work, bool, error) {
		return Work{ItemID: "itm_1", Kind: "movie", Title: "Mon Film", Image: "/api/v1/artwork/art_1"}, true, nil
	}
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "https://example.test/f.mkv", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	for state, want := range map[State]bool{Downloading: true, Completed: true, Failed: false, Queued: false} {
		d.State = state
		v := e.s.Views(e.ctx, e.adult, []Download{d})[0]
		if (v.Work != nil) != want || (want && v.Work.Image != "/api/v1/artwork/art_1") {
			t.Errorf("%s: %+v", state, v.Work)
		}
	}
}

// A filed album's cover is linked only once it has one: until then its card
// keeps the picture its name found, never a link that leads nowhere.
func TestAlbumCoverOnlyWhenThere(t *testing.T) {
	e := newEnv(t)
	e.s.o.WorkOf = func(_ context.Context, d Download) (Work, bool, error) {
		return Work{ItemID: "itm_a", Kind: "album", Title: "The Slip", Image: "/api/v1/music/albums/itm_a/cover"}, true, nil
	}
	has := false
	e.s.SetCoverCheck(func(_ context.Context, item string) bool { return item == "itm_a" && has })
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "https://example.test/f.zip", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	d.State = Completed
	if v := e.s.Views(e.ctx, e.adult, []Download{d})[0]; v.Work == nil || v.Work.Image != "" || v.Work.Title != "The Slip" {
		t.Fatalf("without a cover: %+v", v.Work)
	}
	has = true // MusicBrainz gave it since, or a cover.jpg came
	if v := e.s.Views(e.ctx, e.adult, []Download{d})[0]; v.Work == nil || v.Work.Image != "/api/v1/music/albums/itm_a/cover" {
		t.Fatalf("with a cover: %+v", v.Work)
	}
}
