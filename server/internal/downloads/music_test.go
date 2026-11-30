package downloads

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/surfaces"
)

func TestStripSite(t *testing.T) {
	for in, want := range map[string]string{
		"Lova-Wawacity.top":                      "Lova",
		"Lova - Mon Album-Wawacity.top":          "Lova - Mon Album",
		"[www.Wawacity.top] Lova - Mon Album":    "Lova - Mon Album",
		"Lova - Mon Album (2023) [Wawacity.top]": "Lova - Mon Album (2023)",
		"Wawacity.top - Mon Album":               "Mon Album",
		"www.zone-telechargement.com_Mon Album":  "Mon Album",
		"Lova_wawacity.cool":                     "Lova",
		// Names that only look like a site's.
		"Will.i.am":               "Will.i.am",
		"Mr. Oizo - Flat Beat":    "Mr. Oizo - Flat Beat",
		"Daft Punk - Discovery":   "Daft Punk - Discovery",
		"Ep.1":                    "Ep.1",
		"Wawacity.top":            "",
		"Saint-Germain - Tourist": "Saint-Germain - Tourist",
	} {
		if got := stripSite(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"Lova-Wawacity.top.rar":      "Lova",
		"Mon.Film.2020-Site.top.zip": "Mon.Film.2020",
		"Série.S01.torrent":          "Série.S01",
		"film.mkv":                   "film.mkv",
	} {
		if got := containerName(in); got != want {
			t.Errorf("container %q: %q, want %q", in, got, want)
		}
	}
}

func TestAlbumOf(t *testing.T) {
	for _, c := range []struct {
		why           string
		tags          map[string]string
		rel           string
		artist, album string
		sure          bool
	}{
		// The tags win over a name that says something else.
		{"tags over a misleading name", map[string]string{"album_artist": "Lova", "album": "Le vrai album", "artist": "Lova feat. Niska"},
			"Wawacity/Autre Artiste - Autre Album/CD1/01 - Titre.mp3", "Lova", "Le vrai album", true},
		{"track artist when no album artist", map[string]string{"artist": "Lova", "album": "A"}, "x/01.mp3", "Lova", "A", true},
		{"a compilation", map[string]string{"compilation": "1", "album": "Hits 2024", "artist": "Quelqu'un"}, "x/01.mp3", variousArtists, "Hits 2024", true},
		{"tagged album, artist from the folder", map[string]string{"album": "Mon Album"}, "Lova - Mon Album/01.mp3", "Lova", "Mon Album", true},
		// No tags: the folders.
		{"artist - album folder, rip tags", nil, "Lova/Lova - Mon Album (2023) [MP3 320]/01 - Titre.mp3", "Lova", "Mon Album", true},
		{"artist/album/disc", nil, "Téléchargements/Lova/Mon Album/CD 2/03.flac", "Lova", "Mon Album", true},
		{"a scene name", nil, "x/Daft_Punk-Discovery-WEB-2001-GRP/01-one_more_time.mp3", "Daft Punk", "Discovery", true},
		{"a scene name, catalogue number", nil, "Lova-Hors-Serie-(CAT123)-WEB-FR-2023-OND/01.flac", "Lova", "Hors-Serie", true},
		{"the site's name is no album", nil, "Mon Album-Wawacity.top/Lova/01.mp3", "Mon Album", "Lova", true},
		// What is not sure.
		{"the download's name alone", nil, "Lova-Wawacity.top/01 - Titre.mp3", "", "Lova", false},
		{"the same word twice", nil, "Lova/Lova/01.mp3", "Lova", "Lova", false},
		{"a file alone", nil, "01 - Titre.mp3", "", "", false},
		{"a file alone with an artist", nil, "Lova - Titre.mp3", "Lova", "", false},
		{"a tagged artist and the download's name", map[string]string{"artist": "Lova"}, "Lova/01.mp3", "Lova", "Lova", false},
		{"empty tags", map[string]string{"artist": " ", "album": ""}, "Lova-Wawacity.top/01.mp3", "", "Lova", false},
	} {
		g := albumOf(c.tags, c.rel)
		if g.artist != c.artist || g.album != c.album || g.sure() != c.sure {
			t.Errorf("%s: %q / %q sure=%v, want %q / %q sure=%v", c.why, g.artist, g.album, g.sure(), c.artist, c.album, c.sure)
		}
	}
}

// tagProbe reads a file's tags from its content: "artist=…;album=…" (empty: none).
type tagProbe struct{}

func (tagProbe) Probe(_ context.Context, root *storage.Root, name string) (ma.Analysis, error) {
	f, err := root.Open(name)
	if err != nil {
		return ma.Analysis{}, err
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	tags := map[string]string{}
	for _, kv := range strings.Split(string(b), ";") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			tags[k] = v
		}
	}
	a := ma.Analysis{Streams: []ma.Stream{{Kind: ma.Audio}}, Tags: tags}
	if n, err := strconv.Atoi(tags["seconds"]); err == nil {
		a.Duration = time.Duration(n) * time.Second
		delete(tags, "seconds")
	}
	return a, nil
}

// albums is a source that knows some albums.
type albums []metadata.MusicRelease

func (albums) Name() string { return "test" }
func (a albums) Search(_ context.Context, album, artist string) ([]metadata.MusicRelease, error) {
	return a, nil
}
func (albums) Cover(context.Context, string, string) ([]byte, error) {
	return nil, metadata.ErrNotFound
}

// musicEnv adds a music library open to downloads, and the tags of each file.
func musicEnv(t *testing.T) (*env, library.Library, *[]string) {
	e := archivesEnv(t)
	root := filepath.Join(t.TempDir(), "musique")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	lib, err := e.libs.Create(e.ctx, e.admin, "Musique", library.Music, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if lib, err = e.libs.SetAcceptsDownloads(e.ctx, e.admin, lib.ID, true); err != nil {
		t.Fatal(err)
	}
	e.s.o.MayDownload = func(_ context.Context, account, libraryID id.ID) (bool, error) {
		l, err := e.libs.Get(e.ctx, e.adult, libraryID)
		return err == nil && MayDownloadTo(e.adult, l), nil
	}
	e.s.o.Probe = tagProbe{}
	e.s.o.IsMedia = func(n string) bool { return natureOf(n) == natAudio || path.Ext(n) == ".mkv" }
	var scanned []string
	e.s.o.Scan = func(_ context.Context, src library.Source) error {
		scanned = append(scanned, src.Root)
		return nil
	}
	return e, lib, &scanned
}

// The real case: an album in an archive whose name says nothing but a site's.
func TestAutoFilesATaggedAlbum(t *testing.T) {
	e, music, scanned := musicEnv(t)
	body := makeZip(t,
		entry{name: "01 - Intro.mp3", data: []byte("album_artist=Lova;artist=Lova;album=Mon Album")},
		entry{name: "02 - Featuring.mp3", data: []byte("artist=Lova feat. Niska;album=Mon Album")},
		entry{name: "03 - Sans tags.mp3", data: []byte("")},
		entry{name: "cover.jpg", data: []byte("jpeg")},
	)
	d := e.addAuto(serveBytes(t, body) + "/Lova-Wawacity.top.rar")
	if d.State != Completed || d.Library != music.ID {
		t.Fatalf("%+v", d)
	}
	root := music.Sources[0].Root
	want := []string{"Lova/Mon Album/01 - Intro.mp3", "Lova/Mon Album/02 - Featuring.mp3", "Lova/Mon Album/03 - Sans tags.mp3"}
	if got := files(t, root); !slices.Equal(got, want) {
		t.Fatalf("music: %v", got)
	}
	if d.MusicArtist != "Lova" || d.MusicAlbum != "Mon Album" || d.ImportedAs != want[2] {
		t.Fatalf("%+v", d)
	}
	if !slices.Contains(*scanned, root) {
		t.Fatalf("the music library was not scanned: %v", *scanned)
	}
	if len(e.library()) != 0 {
		t.Fatalf("films: %v", e.library())
	}
}

// An artist's folder already there is taken, whatever its case.
func TestAutoTakesTheArtistsFolder(t *testing.T) {
	e, music, _ := musicEnv(t)
	root := music.Sources[0].Root
	if err := os.MkdirAll(filepath.Join(root, "LOVA", "Premier album (2021)"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := makeZip(t, entry{name: "Lova/Premier album/01.flac", data: []byte("")})
	if d := e.addAuto(serveBytes(t, body) + "/lova.zip"); d.State != Completed {
		t.Fatalf("%+v", d)
	}
	if got := files(t, root); !slices.Equal(got, []string{"LOVA/Premier album (2021)/01.flac"}) {
		t.Fatalf("music: %v", got)
	}
}

// No tags, a name that says nothing sure: the question, then the answer files it.
func TestAutoAsksWhichAlbum(t *testing.T) {
	e, music, _ := musicEnv(t)
	body := makeZip(t, entry{name: "01 - Titre.mp3", data: []byte("")}, entry{name: "02 - Autre.mp3", data: []byte("")})
	d := e.addAuto(serveBytes(t, body) + "/Lova-Wawacity.top.rar")
	if d.State != Paused || d.ErrCode != needsAlbumCode || d.ImportDone != 0 {
		t.Fatalf("%+v", d)
	}
	root := music.Sources[0].Root
	if got := files(t, root); len(got) != 0 {
		t.Fatalf("filed without an answer: %v", got)
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
		t.Fatalf("archive not kept: %v", err)
	}
	q := &QueueSurface{S: e.s}
	req := surfaces.Request{Locale: "fr", Params: map[string]string{"id": id.Encode(id.Download, d.ID)}}
	page, err := q.RenderFor(e.ctx, e.adult, surfaces.Request{Locale: "fr"})
	if err != nil || !strings.Contains(string(page), "Quel album") || !strings.Contains(string(page), "album_ask") {
		t.Fatalf("%s, %v", page, err)
	}
	// The form proposes the download's name, without the site's.
	form, err := q.ActionFor(e.ctx, e.adult, req, "album_ask", nil)
	if err != nil || !strings.Contains(string(form), `"value":"Lova"`) || strings.Contains(string(form), "Wawacity") {
		t.Fatalf("%s, %v", form, err)
	}
	if _, err := q.ActionFor(e.ctx, e.adult, req, "album", map[string]any{"artist": "Lova", "album": " "}); err == nil {
		t.Fatal("an empty album was taken")
	}
	if _, err := q.ActionFor(e.ctx, e.adult, req, "album", map[string]any{"artist": "Lova", "album": "Mon Album"}); err != nil {
		t.Fatal(err)
	}
	if d = e.store.rows[d.ID]; d.State != Queued {
		t.Fatalf("after the answer: %+v", d)
	}
	if d = e.runJob(d.ID); d.State != Completed {
		t.Fatalf("%+v", d)
	}
	if got := files(t, root); !slices.Equal(got, []string{"Lova/Mon Album/01 - Titre.mp3", "Lova/Mon Album/02 - Autre.mp3"}) {
		t.Fatalf("music: %v", got)
	}
}

// A guess MusicBrainz confirms is filed; one it does not, or that two artists
// share, is asked.
func TestAutoConfirmsWithTheAlbumsSource(t *testing.T) {
	two := makeZip(t, entry{name: "01.mp3", data: []byte("")}, entry{name: "02.mp3", data: []byte("")})
	for _, c := range []struct {
		why   string
		found albums
		filed []string
	}{
		{"one album, two tracks", albums{{Title: "Lova", Artist: "Lova", Score: 100, Tracks: 2}},
			[]string{"Lova/Lova/01.mp3", "Lova/Lova/02.mp3"}},
		{"not the same number of tracks", albums{{Title: "Lova", Artist: "Lova", Score: 100, Tracks: 12}}, nil},
		{"two artists", albums{{Title: "Lova", Artist: "Lova", Score: 100, Tracks: 2}, {Title: "Lova", Artist: "Autre", Score: 95, Tracks: 2}}, nil},
		{"a weak match", albums{{Title: "Lova", Artist: "Lova", Score: 60, Tracks: 2}}, nil},
		{"another title", albums{{Title: "Lovage", Artist: "Lova", Score: 100, Tracks: 2}}, nil},
	} {
		t.Run(c.why, func(t *testing.T) {
			e, music, _ := musicEnv(t)
			e.s.UseAlbums(func() metadata.MusicSource { return c.found })
			d := e.addAuto(serveBytes(t, two) + "/Lova-Wawacity.top.zip")
			got := files(t, music.Sources[0].Root)
			if c.filed == nil {
				if d.ErrCode != needsAlbumCode || len(got) != 0 {
					t.Fatalf("%+v, %v", d, got)
				}
				return
			}
			if d.State != Completed || !slices.Equal(got, c.filed) {
				t.Fatalf("%+v, %v", d, got)
			}
		})
	}
}

// A music library chosen by hand files by album too.
func TestChosenMusicLibraryFilesByAlbum(t *testing.T) {
	e, music, _ := musicEnv(t)
	body := makeZip(t, entry{name: "Lova - Mon Album (2023)/01 - Titre.mp3", data: []byte("")})
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: serveBytes(t, body) + "/a.zip", Library: music.ID})
	if err != nil {
		t.Fatal(err)
	}
	if d = e.runJob(d.ID); d.State != Completed {
		t.Fatalf("%+v", d)
	}
	if got := files(t, music.Sources[0].Root); !slices.Equal(got, []string{"Lova/Mon Album/01 - Titre.mp3"}) {
		t.Fatalf("music: %v", got)
	}
}

// A RAR without the RAR module is named as such, and stays where it arrived.
func TestRarIsSaidUnsupported(t *testing.T) {
	e, _, _ := musicEnv(t)
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: serveBytes(t, []byte("Rar!\x1a\x07\x01\x00rest of a RAR 5")) + "/Lova-Wawacity.top.rar", Auto: true})
	if err != nil {
		t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {})
	d = e.store.rows[d.ID]
	if d.State != Failed || d.ErrCode != "archive_unsupported" || !strings.Contains(d.ErrMsg, "RAR") {
		t.Fatalf("%+v", d)
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
		t.Fatalf("archive not kept: %v", err)
	}
}
