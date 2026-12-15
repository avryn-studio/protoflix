package sqlstore_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// fakeTMDB knows Dune (2021 and 1984), The Expanse, and two "Solaris".
type fakeTMDB struct {
	calls      map[string]int
	down       bool
	imageBytes []byte
	lastSize   string
	failSize   string
}

func (f *fakeTMDB) Name() string { return "tmdb" }

func (f *fakeTMDB) Search(_ context.Context, k metadata.Kind, title string, year int) ([]metadata.Candidate, error) {
	f.calls["search"]++
	if f.down {
		return nil, metadata.ErrUnavailable
	}
	switch {
	case k == metadata.Movie && title == "Dune":
		return []metadata.Candidate{{ID: "841", Title: "Dune", Year: 1984, Popularity: 30}, {ID: "438631", Title: "Dune", Overview: "Paul Atreides…", PosterPath: "/dune.jpg", Year: 2021, Popularity: 120}}, nil
	case k == metadata.Movie && title == "Solaris":
		return []metadata.Candidate{{ID: "593", Title: "Solaris", Year: 1972, Overview: "Tarkovski.", PosterPath: "/solaris72.jpg"}, {ID: "2103", Title: "Solaris", Year: 2002}}, nil
	case k == metadata.Series && title == "The Expanse":
		return []metadata.Candidate{{ID: "63639", Title: "The Expanse", Year: 2015}}, nil
	}
	return nil, nil
}

func (f *fakeTMDB) Details(_ context.Context, k metadata.Kind, xid string) (metadata.Details, error) {
	f.calls["details:"+xid]++
	age := 12
	switch xid {
	case "438631":
		return metadata.Details{ID: xid, Title: "Dune", OriginalTitle: "Dune", Year: 2021, Overview: "Paul Atreides…", AgeMin: &age,
			Genres: []string{"Science-Fiction"}, IDs: map[string]string{"imdb": "tt1160419"},
			Images: []metadata.Image{{Kind: "poster", Path: "/dune.jpg", Width: 780, Height: 1170}, {Kind: "backdrop", Path: "/dune-bg.jpg"}}}, nil
	case "2103":
		return metadata.Details{ID: xid, Title: "Solaris", Year: 2002, Overview: "Remake."}, nil
	case "63639":
		return metadata.Details{ID: xid, Title: "The Expanse", Year: 2015, Overview: "Dans le futur…", AgeMin: &age,
			Images: []metadata.Image{{Kind: "poster", Path: "/expanse.jpg"}}}, nil
	}
	return metadata.Details{}, metadata.ErrNotFound
}

func (f *fakeTMDB) Season(_ context.Context, sid string, n int) (metadata.SeasonDetails, error) {
	f.calls["season"]++
	if sid != "63639" || n != 1 {
		return metadata.SeasonDetails{}, metadata.ErrNotFound
	}
	return metadata.SeasonDetails{Number: 1, Title: "Saison 1", Overview: "Le début.", Poster: &metadata.Image{Path: "/s1.jpg"},
		Episodes: []metadata.Episode{{Number: 1, Title: "Dulcinée", Still: &metadata.Image{Path: "/e1.jpg"}}, {Number: 2, Title: "Le Grand Vide"}}}, nil
}

func (f *fakeTMDB) FindByExternal(_ context.Context, _ metadata.Kind, provider, xid string) (string, error) {
	f.calls["find"]++
	if provider == "imdb" && xid == "tt1160419" {
		return "438631", nil
	}
	return "", nil
}

func (f *fakeTMDB) Images(_ context.Context, _ metadata.Kind, xid string) ([]metadata.Image, error) {
	if f.down {
		return nil, metadata.ErrUnavailable
	}
	if xid != "438631" {
		return nil, metadata.ErrNotFound
	}
	return []metadata.Image{{Kind: "poster", Path: "/dune.jpg"}, {Kind: "poster", Path: "/dune-alt.jpg", Language: "fr", Width: 2000, Height: 3000},
		{Kind: "backdrop", Path: "/dune-bg.jpg"}}, nil
}

func (f *fakeTMDB) Image(_ context.Context, path, size string) ([]byte, string, error) {
	f.calls["image"]++
	f.lastSize = size
	if size == f.failSize {
		return nil, "", metadata.ErrUnavailable
	}
	return f.imageBytes, "image/jpeg", nil
}

func TestMatchingWithProvider(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune.2021.1080p.mkv", "dune")
	e.write("Films", "Solaris.mkv", "solaris") // no year: two remakes, ambiguous
	e.write("Films", "Inconnu (1999).mkv", "x")
	e.write("Films", "Heat/Heat.mkv", "heat")
	e.write("Films", "Heat/Heat.nfo", "https://www.imdb.com/title/tt1160419/") // an IMDb link resolved by the provider
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E01.mkv", "e1")
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E02.mkv", "e2")
	e.sync("Films")
	e.sync("Séries")

	f := &fakeTMDB{calls: map[string]int{}, imageBytes: []byte("\xff\xd8jpeg")}
	m := catalog.NewMatcher(e.store, nil)
	films := e.srcs["Films"].LibraryID
	c, err := m.MatchLibrary(e.ctx, f, films, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Dune by search; Heat → Dune via its IMDb id (a contrived but valid
	// NFO), refused as a duplicate id but still filled; Solaris ambiguous;
	// Inconnu not found.
	if c != (catalog.MatchCounters{Matched: 2, Ambiguous: 1, NotFound: 1}) {
		t.Fatalf("counters = %+v", c)
	}
	byTitle := map[string]catalog.Summary{}
	for _, s := range e.list(e.admin, catalog.Query{Kind: catalog.Movie}) {
		byTitle[s.Title] = s
	}
	dune, ok := byTitle["Dune"]
	if !ok || len(dune.Artwork) != 2 || dune.Artwork[0].URL == "" {
		t.Fatalf("dune: %+v (all %v)", dune, byTitle)
	}
	d, _ := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, dune.ID))
	if d.Synopsis != "Paul Atreides…" || d.AgeRating == nil || *d.AgeRating != "12" || !slices.Equal(d.Genres, []string{"Science-Fiction"}) {
		t.Fatalf("dune detail: %+v", d)
	}

	// Ambiguous: candidates kept for the admin, best first (no year: tie
	// broken by nothing → order stable), then the admin chooses. The film
	// the provider did not find waits there too, without candidates.
	review, err := e.store.PendingReview(e.ctx, 10)
	if err != nil || len(review) != 2 || review[0].Title != "Solaris" || review[1].Title != "Inconnu" || review[1].MatchState != catalog.Unmatched {
		t.Fatalf("review: %+v, %v", review, err)
	}
	cands, _ := e.store.Candidates(e.ctx, review[0].ID)
	if len(cands) != 2 {
		t.Fatalf("candidates: %+v", cands)
	}
	if _, err := m.Apply(e.ctx, f, review[0].ID, catalog.Movie, "2103"); err != nil {
		t.Fatal(err)
	}
	sol, _ := e.svc.Get(e.ctx, e.admin, review[0].ID)
	if sol.Year == nil || *sol.Year != 2002 || sol.Synopsis != "Remake." {
		t.Fatalf("solaris after choice: %+v", sol)
	}
	if review, _ := e.store.PendingReview(e.ctx, 10); len(review) != 1 || review[0].Title != "Inconnu" {
		t.Fatalf("still pending: %+v", review)
	}

	// Nothing to do on a second run (no re-asking within 30 days).
	before := f.calls["search"]
	if c, _ := m.MatchLibrary(e.ctx, f, films, nil); c != (catalog.MatchCounters{}) || f.calls["search"] != before {
		t.Fatalf("second run: %+v, searches %d → %d", c, before, f.calls["search"])
	}

	// Series: seasons and episodes get titles and images.
	if _, err := m.MatchLibrary(e.ctx, f, e.srcs["Séries"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	ser := e.list(e.admin, catalog.Query{Kind: catalog.Series})[0]
	seasons, _ := e.svc.Children(e.ctx, e.admin, decode(t, id.Item, ser.ID))
	eps, _ := e.svc.Children(e.ctx, e.admin, decode(t, id.Item, seasons.Items[0].ID))
	if ser.Title != "The Expanse" || len(seasons.Items[0].Artwork) != 1 || !slices.Equal(titles(eps.Items), []string{"Dulcinée", "Le Grand Vide"}) ||
		len(eps.Items[0].Artwork) != 1 {
		t.Fatalf("series: %+v / %+v / %+v", ser, seasons.Items, eps.Items)
	}

	// A new episode makes the series asked again; its title arrives.
	e.write("Séries", "The Expanse/Season 1/The.Expanse.S01E03.mkv", "e3")
	e.sync("Séries")
	if _, err := m.MatchLibrary(e.ctx, f, e.srcs["Séries"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	if f.calls["details:63639"] != 2 {
		t.Fatalf("series not refreshed: %v", f.calls)
	}

	// Provider down: the run stops with the error, nothing marked.
	e.write("Films", "Nouveau (2020).mkv", "new")
	e.sync("Films")
	f.down = true
	if _, err := m.MatchLibrary(e.ctx, f, films, nil); !errors.Is(err, metadata.ErrUnavailable) {
		t.Fatalf("provider down: %v", err)
	}
}

func TestArtworkCache(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune.2021.mkv", "dune")
	e.sync("Films")
	f := &fakeTMDB{calls: map[string]int{}, imageBytes: []byte("\xff\xd8jpeg")}
	if _, err := catalog.NewMatcher(e.store, nil).MatchLibrary(e.ctx, f, e.srcs["Films"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	dune := e.list(e.admin, catalog.Query{})[0]
	artID := decode(t, id.Artwork, dune.Artwork[0].URL[len("/api/v1/artwork/"):])
	enabled := true
	cache := &catalog.ArtworkCache{Dir: t.TempDir(), Provider: func(src string) metadata.Provider {
		if enabled && src == "provider:tmdb" {
			return f
		}
		return nil
	}}
	img, err := e.svc.Artwork(e.ctx, e.admin, cache, artID)
	if err != nil || img.ContentType != "image/jpeg" {
		t.Fatalf("artwork: %+v, %v", img, err)
	}
	if b, _ := os.ReadFile(img.Path); string(b) != "\xff\xd8jpeg" {
		t.Fatal("cached bytes differ")
	}
	// Module disabled: the cached image is still served, nothing fetched.
	enabled = false
	if _, err := e.svc.Artwork(e.ctx, e.admin, cache, artID); err != nil || f.calls["image"] != 1 {
		t.Fatalf("cache not used: %v, %d fetches", err, f.calls["image"])
	}
	// A child account under an age limit cannot fetch it (unknown → hidden
	// films are rated 12 here: allowed at 12, refused at 10).
	kid := e.admin
	kid.Role, kid.Policy.AgeLimit = "child", "10"
	if _, err := e.svc.Artwork(e.ctx, kid, cache, artID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("kid fetched artwork: %v", err)
	}
}

func TestRankSeesTheEnglishTitleAndIgnoresABrand(t *testing.T) {
	cands, scores := catalog.Rank("Money Heist", 0, []metadata.Candidate{
		{ID: "1", Title: "Money Heist: Korea", OriginalTitle: "x"},
		{ID: "2", Title: "La Casa de Papel", OriginalTitle: "La casa de papel", EnglishTitle: "Money Heist"},
	})
	if cands[0].ID != "2" || scores[0] < 0.65 {
		t.Fatalf("english title: %+v, %v", cands, scores)
	}
	cands, scores = catalog.Rank("The Punisher", 2017, []metadata.Candidate{
		{ID: "9", Title: "Marvel's The Punisher", Year: 2017},
		{ID: "8", Title: "Punisher War", Year: 2017},
	})
	if cands[0].ID != "9" || scores[0] < 0.85 {
		t.Fatalf("brand: %+v, %v", cands, scores)
	}
}
