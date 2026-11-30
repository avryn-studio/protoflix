package sqlstore_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

type trailerTMDB struct {
	*fakeTMDB
	videos map[string][]metadata.Video
	asked  map[string]int
}

func (f *trailerTMDB) Videos(_ context.Context, _ metadata.Kind, xid string) ([]metadata.Video, error) {
	f.asked[xid]++
	return f.videos[xid], nil
}

func TestLocalTrailersFollowTheFiles(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021)/Dune (2021).mkv", "dune")
	e.write("Films", "Dune (2021)/Dune (2021)-trailer.mp4", "la bande-annonce")
	e.write("Films", "Autre (2001)/Autre (2001).mkv", "autre")
	e.write("Films", "Autre (2001)/Autre (2001)-sample.mkv", "un extrait")
	e.svc.EnableTrailers(catalog.TrailerOptions{Store: e.store})
	e.sync("Films")
	dune, autre := e.byTitle()["Dune"], e.byTitle()["Autre"]

	d, err := e.svc.Get(e.ctx, e.admin, dune)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Trailers) != 1 || d.Trailers[0].Source != "local" || d.Trailers[0].Type != "trailer" || !strings.Contains(d.Trailers[0].StreamURL, "/trailers/trl_") {
		t.Fatalf("%+v", d.Trailers)
	}
	if d, err := e.svc.Get(e.ctx, e.admin, autre); err != nil || len(d.Trailers) != 0 {
		t.Fatalf("a sample is not a trailer: %+v %v", d.Trailers, err)
	}
	tid, err := id.Decode(id.Trailer, d.Trailers[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	f, err := e.svc.OpenTrailer(e.ctx, e.admin, dune, tid)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f.File)
	f.File.Close()
	if string(b) != "la bande-annonce" || f.ContentType != "video/mp4" {
		t.Errorf("%q %s", b, f.ContentType)
	}

	// Only through its own work, and only for who may see that work.
	if _, err := e.svc.OpenTrailer(e.ctx, e.admin, autre, tid); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("through another work: %v", err)
	}
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age12}}
	if _, err := e.svc.OpenTrailer(e.ctx, kid, dune, tid); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("a child, on a work without a rating: %v", err)
	}
	stranger := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{AgeLimit: e.admin.Policy.AgeLimit}}
	if _, err := e.svc.OpenTrailer(e.ctx, stranger, dune, tid); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("no right on the library: %v", err)
	}

	// Gone from the disk: not offered, and the next pass forgets it.
	e.sql(`UPDATE media_files SET presence = 'missing' WHERE rel_path LIKE '%-trailer.mp4'`)
	if d, err := e.svc.Get(e.ctx, e.admin, dune); err != nil || len(d.Trailers) != 0 {
		t.Fatalf("missing file offered: %+v %v", d.Trailers, err)
	}
	if _, err := e.svc.OpenTrailer(e.ctx, e.admin, dune, tid); !errors.Is(err, catalog.ErrMediaUnavailable) {
		t.Errorf("missing file: %v", err)
	}
	if err := os.Remove(filepath.Join(e.dirs["Films"], "Dune (2021)", "Dune (2021)-trailer.mp4")); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	if list, err := e.store.TrailersOf(e.ctx, dune); err != nil || len(list) != 0 {
		t.Errorf("after a pass: %+v %v", list, err)
	}
}

func TestProviderVideosAreAskedOnceAndCanBeRefused(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021).mkv", "dune")
	e.write("Films", "Autre (2001).mkv", "autre")
	e.sync("Films")
	allowed := true
	e.svc.EnableTrailers(catalog.TrailerOptions{Store: e.store, ExternalAllowed: func() bool { return allowed },
		Languages: func(context.Context, identity.Principal) []string { return []string{"fre"} }})
	base := &fakeTMDB{calls: map[string]int{}}
	m := catalog.NewMatcher(e.store, nil)
	films := e.srcs["Films"].LibraryID
	if _, err := m.MatchLibrary(e.ctx, base, films, nil); err != nil {
		t.Fatal(err)
	}
	dune := e.byTitle()["Dune"]
	list, err := e.store.VideosToAsk(e.ctx, films, "tmdb", time.Now(), 100)
	if err != nil || len(list) == 0 {
		t.Fatalf("%v %v", list, err)
	}
	f := &trailerTMDB{fakeTMDB: base, asked: map[string]int{}, videos: map[string][]metadata.Video{}}
	for _, r := range list {
		if r.ItemID == dune {
			f.videos[r.ExternalID] = []metadata.Video{
				{Key: "enTrailer01", Kind: "trailer", Name: "Official", Language: "en", Official: true},
				{Key: "frTrailer01", Kind: "trailer", Name: "Officielle", Language: "fr", Official: true},
				{Key: "bad key <>", Kind: "trailer", Name: "Pirate", Language: "fr"},
			}
		}
	}
	n, err := m.SyncVideos(e.ctx, f, e.store, films)
	if err != nil || n != len(list) {
		t.Fatalf("n=%d err=%v", n, err)
	}
	d, err := e.svc.Get(e.ctx, e.admin, dune)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Trailers) != 2 || d.Trailers[0].YouTubeKey != "frTrailer01" || d.Trailers[1].YouTubeKey != "enTrailer01" || d.Trailers[0].StreamURL != "" {
		t.Fatalf("%+v", d.Trailers)
	}

	// Asked once: the next run has nothing to ask.
	if n, err := m.SyncVideos(e.ctx, f, e.store, films); err != nil || n != 0 {
		t.Fatalf("second run: n=%d err=%v", n, err)
	}
	// Matched to another work: asked again, and the old ones are forgotten.
	e.sql(`UPDATE external_ids SET external_id = '424242' WHERE item_id = ? AND provider = 'tmdb'`, dune.Bytes())
	if n, err := m.SyncVideos(e.ctx, f, e.store, films); err != nil || n != 1 {
		t.Fatalf("rematched: n=%d err=%v", n, err)
	}
	if d, _ := e.svc.Get(e.ctx, e.admin, dune); len(d.Trailers) != 0 {
		t.Fatalf("still the old work's: %+v", d.Trailers)
	}

	// Refused by the administrator: none shown, whatever is stored.
	if err := e.store.ReplaceVideos(e.ctx, catalog.VideoRef{ItemID: dune, Kind: catalog.Movie, ExternalID: "424242"}, "tmdb",
		[]metadata.Video{{Key: "frTrailer01", Kind: "trailer", Name: "BA"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	allowed = false
	if d, _ := e.svc.Get(e.ctx, e.admin, dune); len(d.Trailers) != 0 {
		t.Fatalf("refused, still shown: %+v", d.Trailers)
	}
}
