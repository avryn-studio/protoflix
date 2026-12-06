package sqlstore_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

func pngBytes(t *testing.T, c color.Color) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 6))
	for x := range 4 {
		for y := range 6 {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func artworkKinds(t *testing.T, e *env, itemID id.ID) map[string]string {
	t.Helper()
	d, err := e.svc.Get(e.ctx, e.admin, itemID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, a := range d.Artwork {
		if _, dup := out[a.Kind]; dup {
			t.Errorf("two %s images: %+v", a.Kind, d.Artwork)
		}
		out[a.Kind] = a.URL
	}
	return out
}

func TestLocalArtworkFollowsTheFiles(t *testing.T) {
	e := newEnv(t)
	red, blue := pngBytes(t, color.RGBA{200, 0, 0, 255}), pngBytes(t, color.RGBA{0, 0, 200, 255})
	e.write("Films", "Dune (2021)/Dune (2021).mkv", "dune")
	e.write("Films", "Dune (2021)/poster.jpg", red)
	e.write("Films", "Dune (2021)/Fanart.PNG", blue)
	// A folder of two films: a folder name says nothing, a file's name does.
	e.write("Films", "Vrac/Alien (1979).mkv", "alien")
	e.write("Films", "Vrac/Heat (1995).mkv", "heat")
	e.write("Films", "Vrac/poster.jpg", red)
	e.write("Films", "Vrac/Alien (1979)-poster.png", blue)
	e.write("Films", "Vrac/Heat (1995)-fanart.txt", "not an image")
	e.sync("Films")
	films := e.byTitle()

	dune := artworkKinds(t, e, films["Dune"])
	if dune["poster"] == "" || dune["backdrop"] == "" || len(dune) != 2 {
		t.Fatalf("dune: %v", dune)
	}
	if a := artworkKinds(t, e, films["Alien"]); a["poster"] == "" || len(a) != 1 {
		t.Errorf("alien: %v", a)
	}
	if h := artworkKinds(t, e, films["Heat"]); len(h) != 0 {
		t.Errorf("heat: %v", h)
	}

	cache := &catalog.ArtworkCache{Dir: t.TempDir()}
	artID, err := id.Decode(id.Artwork, strings.TrimPrefix(dune["poster"], "/api/v1/artwork/"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := e.svc.ArtworkAt(e.ctx, e.admin, cache, artID, 360)
	if err != nil || img.ContentType != "image/png" {
		t.Fatalf("%+v %v", img, err)
	}
	if b, _ := os.ReadFile(img.Path); string(b) != red {
		t.Error("not the poster's bytes")
	}
	stranger := e.admin
	stranger.Policy.AllLibraries, stranger.AccountID = false, id.New()
	stranger.Role = "adult"
	if _, err := e.svc.ArtworkAt(e.ctx, stranger, cache, artID, 0); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("no right on the library: %v", err)
	}

	// Another poster is another URL; a removed one leaves.
	later := time.Now().Add(time.Hour)
	p := filepath.Join(e.dirs["Films"], "Dune (2021)", "poster.jpg")
	if err := os.WriteFile(p, []byte(blue+"x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(p, later, later)
	if err := os.Remove(filepath.Join(e.dirs["Films"], "Dune (2021)", "Fanart.PNG")); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	again := artworkKinds(t, e, films["Dune"])
	if again["poster"] == "" || again["poster"] == dune["poster"] || again["backdrop"] != "" {
		t.Errorf("after the change: %v (before %v)", again, dune)
	}
}

func TestLocalArtworkOfSeries(t *testing.T) {
	e := newEnv(t)
	img := pngBytes(t, color.RGBA{0, 120, 0, 255})
	e.write("Séries", "The Expanse (2015)/Season 01/The Expanse - S01E01.mkv", "e1")
	e.write("Séries", "The Expanse (2015)/Season 01/The Expanse - S01E01-thumb.jpg", img)
	e.write("Séries", "The Expanse (2015)/Season 02/The Expanse - S02E01.mkv", "e2")
	e.write("Séries", "The Expanse (2015)/Season 02/folder.jpg", img)
	e.write("Séries", "The Expanse (2015)/poster.jpg", img)
	e.write("Séries", "The Expanse (2015)/backdrop.webp", img)
	e.write("Séries", "The Expanse (2015)/season01-poster.png", img)
	e.sync("Séries")
	show := e.byTitle()["The Expanse"]
	if k := artworkKinds(t, e, show); k["poster"] == "" || k["backdrop"] == "" {
		t.Errorf("series: %v", k)
	}
	seasons, err := e.svc.Children(e.ctx, e.admin, show)
	if err != nil || len(seasons.Items) != 2 {
		t.Fatalf("%+v %v", seasons, err)
	}
	for _, s := range seasons.Items {
		if len(s.Artwork) != 1 || s.Artwork[0].Kind != "poster" {
			t.Errorf("season %d: %+v", *s.IndexNumber, s.Artwork)
		}
	}
	sid, _ := id.Decode(id.Item, seasons.Items[0].ID)
	eps, err := e.svc.Children(e.ctx, e.admin, sid)
	if err != nil || len(eps.Items) != 1 || len(eps.Items[0].Artwork) != 1 || eps.Items[0].Artwork[0].Kind != "still" {
		t.Errorf("episode: %+v %v", eps.Items, err)
	}
}
