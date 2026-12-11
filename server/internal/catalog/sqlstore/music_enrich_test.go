package sqlstore_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// A picture, for its first bytes.
var fakeCover = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

type fakeBrainz struct {
	releases map[string][]metadata.MusicRelease
	searched []string
	covers   []string
	fail     error
	picture  []byte
}

func (*fakeBrainz) Name() string { return "musicbrainz" }

func (f *fakeBrainz) Search(_ context.Context, album, artist string) ([]metadata.MusicRelease, error) {
	f.searched = append(f.searched, album)
	if f.fail != nil {
		return nil, f.fail
	}
	return f.releases[album], nil
}

func (f *fakeBrainz) Cover(_ context.Context, kind, mb string) ([]byte, error) {
	f.covers = append(f.covers, kind+"/"+mb)
	if f.picture == nil {
		return nil, metadata.ErrNotFound
	}
	return f.picture, nil
}

func albumsByTitle(t *testing.T, m *musicEnv, p identity.Principal) map[string]catalog.AlbumSummary {
	t.Helper()
	page, err := m.svc.Albums(m.ctx, p, catalog.MusicQuery{Limit: 50}, "")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]catalog.AlbumSummary{}
	for _, a := range page.Items {
		out[a.Title] = a
	}
	return out
}

func TestEnrichMusic(t *testing.T) {
	m := newMusicEnv(t)
	tag := func(album string, extra map[string]string) {
		tags := map[string]string{"title": "Piste", "album": album, "artist": "Artiste"}
		for k, v := range extra {
			tags[k] = v
		}
		m.tone(album+"/1.mp3", tags)
	}
	tag("Sans rien", nil)
	tag("Inconnu", nil)
	tag("Homonyme", nil)
	tag("Daté", map[string]string{"date": "1999"})
	m.tone("Avec pochette/1.mp3", map[string]string{"title": "Piste", "album": "Avec pochette", "artist": "Artiste"})
	if err := os.WriteFile(filepath.Join(m.dir, "Avec pochette", "cover.png"), fakeCover, 0o644); err != nil {
		t.Fatal(err)
	}
	m.sync()
	lib := m.src.LibraryID
	f := &fakeBrainz{picture: fakeCover, releases: map[string][]metadata.MusicRelease{
		"Sans rien": {
			{ID: "autre-edition", GroupID: "g1", Title: "Sans Rien", Artist: "Artiste", Date: "2005-01-01", Score: 100, Tracks: 12},
			{ID: "bonne", GroupID: "g1", Title: "Sans rien", Artist: "ARTISTE", Date: "2001", Score: 95, Tracks: 1},
			{ID: "plus-tard", GroupID: "g1", Title: "Sans rien", Artist: "Artiste", Date: "2010", Score: 95, Tracks: 1},
		},
		"Homonyme": {
			{ID: "faux", GroupID: "g2", Title: "Homonyme", Artist: "Un autre", Date: "1980", Score: 100, Tracks: 1},
			{ID: "douteux", GroupID: "g3", Title: "Homonyme", Artist: "Artiste", Date: "1981", Score: 50, Tracks: 1},
		},
		"Daté":          {{ID: "d", GroupID: "g4", Title: "Daté", Artist: "Artiste", Date: "2020", Score: 100, Tracks: 1}},
		"Avec pochette": {{ID: "p", GroupID: "g5", Title: "Avec pochette", Artist: "Artiste", Date: "2000", Score: 100, Tracks: 1}},
	}}
	n, err := m.svc.EnrichMusic(m.ctx, f, lib)
	if err != nil || n != 5 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	albums := albumsByTitle(t, m, m.admin)
	if y := albums["Sans rien"].Year; y == nil || *y != 2001 {
		t.Errorf("the earliest of those that match: %v", y)
	}
	if y := albums["Daté"].Year; y == nil || *y != 1999 {
		t.Errorf("what the tags say comes first: %v", y)
	}
	if y := albums["Homonyme"].Year; y != nil {
		t.Errorf("a doubtful match gives nothing: %d", *y)
	}
	img := func(title string) (catalog.Image, error) {
		a, err := id.Decode(id.Item, albums[title].ID)
		if err != nil {
			t.Fatal(err)
		}
		return m.svc.AlbumCover(m.ctx, m.admin, a)
	}
	if im, err := img("Sans rien"); err != nil || im.ContentType != "image/png" {
		t.Errorf("fetched picture: %+v %v", im, err)
	}
	if _, err := img("Homonyme"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("no match, no picture: %v", err)
	}
	for _, c := range f.covers {
		if c == "release-group/g5" {
			t.Error("an album with its own picture does not need one")
		}
	}

	// Asked once, and what was not found waits.
	before := len(f.searched)
	if n, err := m.svc.EnrichMusic(m.ctx, f, lib); err != nil || n != 0 || len(f.searched) != before {
		t.Errorf("second pass: n=%d err=%v searched %v", n, err, f.searched[before:])
	}
}

func TestEnrichStopsWhenBusyAndResumes(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("Un/1.mp3", map[string]string{"title": "P", "album": "Un", "artist": "A"})
	m.sync()
	f := &fakeBrainz{fail: metadata.ErrUnavailable, picture: fakeCover, releases: map[string][]metadata.MusicRelease{
		"Un": {{ID: "r", GroupID: "g", Title: "Un", Artist: "A", Date: "2008", Score: 100, Tracks: 1}}}}
	album, err := id.Decode(id.Item, albumsByTitle(t, m, m.admin)["Un"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.svc.EnrichMusic(m.ctx, f, m.src.LibraryID); !errors.Is(err, metadata.ErrUnavailable) {
		t.Fatalf("%v", err)
	}
	// Refused: no picture yet, so none is promised (a download's card).
	if m.svc.HasAlbumCover(m.ctx, album) {
		t.Error("a cover while MusicBrainz said no")
	}
	f.fail = nil
	if n, err := m.svc.EnrichMusic(m.ctx, f, m.src.LibraryID); err != nil || n != 1 {
		t.Errorf("after: n=%d err=%v", n, err)
	}
	if !m.svc.HasAlbumCover(m.ctx, album) {
		t.Error("the cover MusicBrainz gave at the next pass")
	}
}

func TestEnrichNeverGuessesACompilationButReadsItsTags(t *testing.T) {
	m := newMusicEnv(t)
	const mb = "01234567-89ab-cdef-0123-456789abcdef"
	m.tone("Best of/1.mp3", map[string]string{"title": "P", "album": "Best of", "artist": "A", "compilation": "1"})
	m.tone("Etiqueté/1.mp3", map[string]string{"title": "P", "album": "Etiqueté", "artist": "A", "MusicBrainz Album Id": mb})
	m.sync()
	f := &fakeBrainz{picture: fakeCover}
	if _, err := m.svc.EnrichMusic(m.ctx, f, m.src.LibraryID); err != nil {
		t.Fatal(err)
	}
	for _, s := range f.searched {
		if s == "Best of" {
			t.Error("searched a compilation")
		}
	}
	t.Logf("searched %v, covers %v", f.searched, f.covers)
}
