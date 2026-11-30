package sqlstore_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

func TestArtworkToneOnceFromTheFile(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune.2021.mkv", "dune")
	e.sync("Films")
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for i := range img.Pix {
		if i%4 == 0 {
			img.Pix[i] = 200
		} else if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	img.Set(0, 0, color.NRGBA{200, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	f := &fakeTMDB{calls: map[string]int{}, imageBytes: b.Bytes()}
	if _, err := catalog.NewMatcher(e.store, nil).MatchLibrary(e.ctx, f, e.srcs["Films"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	view := func() catalog.ArtworkView { return e.list(e.admin, catalog.Query{})[0].Artwork[0] }
	first := view()
	if first.DominantColor != "" || first.FocusX != nil {
		t.Fatalf("before any download: %+v", first)
	}
	dir := t.TempDir()
	cache := &catalog.ArtworkCache{Dir: dir, Provider: func(string) metadata.Provider { return f }}
	artID := decode(t, id.Artwork, first.URL[len("/api/v1/artwork/"):])
	served, err := e.svc.Artwork(e.ctx, e.admin, cache, artID)
	if err != nil {
		t.Fatal(err)
	}
	got := view()
	if got.DominantColor != "#c80000" || got.FocusX == nil {
		t.Fatalf("after the first download: %+v", got)
	}

	// Once: another file changes nothing, even served again.
	if err := os.WriteFile(served.Path, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Artwork(e.ctx, e.admin, cache, artID); err != nil {
		t.Fatal(err)
	}
	if view().DominantColor != "#c80000" {
		t.Fatalf("analysed twice: %+v", view())
	}
}

func TestCachedArtworkAnalyzedAfterAnUpdate(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune.2021.mkv", "dune")
	e.sync("Films")
	f := &fakeTMDB{calls: map[string]int{}}
	if _, err := catalog.NewMatcher(e.store, nil).MatchLibrary(e.ctx, f, e.srcs["Films"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	all := e.list(e.admin, catalog.Query{})[0].Artwork
	// The poster was in the cache before this version; the rest never fetched.
	artID := decode(t, id.Artwork, all[0].URL[len("/api/v1/artwork/"):])
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		if i%4 == 1 {
			img.Pix[i] = 150
		} else if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := hexOf(artID) + ".png"
	if err := os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.AnalyzeCachedArtwork(e.ctx, &catalog.ArtworkCache{Dir: dir})
	if err != nil || n != 1 {
		t.Fatalf("sweep: %d, %v", n, err)
	}
	if got := e.list(e.admin, catalog.Query{})[0].Artwork[0]; got.DominantColor != "#009600" {
		t.Fatalf("after the sweep: %+v", got)
	}
}

func hexOf(v id.ID) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 32)
	for _, c := range v.Bytes() {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}
