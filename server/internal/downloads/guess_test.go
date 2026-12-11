package downloads

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/surfaces"
)

// asked keeps what a fake recognizer was asked.
type asked struct {
	mu   sync.Mutex
	what []string
}

func (a *asked) add(s string) {
	a.mu.Lock()
	a.what = append(a.what, s)
	a.mu.Unlock()
}

func (a *asked) list() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.what...)
}

// got reads a download as the service would, its guess with it.
func (e *env) got(did id.ID) Download {
	e.t.Helper()
	d, _, err := e.store.Get(e.ctx, did)
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

// fakeRecognizer knows one film, one series and nothing else.
func fakeRecognizer(t *testing.T, a *asked) Recognizer {
	pic := filepath.Join(t.TempDir(), "poster.jpg")
	if err := os.WriteFile(pic, []byte("\xff\xd8\xffjpeg"), 0o600); err != nil {
		t.Fatal(err)
	}
	return Recognizer{
		Work: func(_ context.Context, kind metadata.Kind, title string, year int) (Found, bool, error) {
			a.add(string(kind) + ":" + title)
			switch {
			case kind == metadata.Movie && title == "Big Buck Bunny" && year == 2008:
				return Found{Title: "Big Buck Bunny", Year: 2008, Poster: "tmdb:/bbb.jpg", Backdrop: "tmdb:/bbb-wide.jpg"}, true, nil
			case kind == metadata.Series && title == "Severance":
				return Found{Title: "Severance", Year: 2022, Poster: "tmdb:/sev.jpg"}, true, nil
			}
			return Found{}, false, nil
		},
		Picture: func(_ context.Context, ref, kind string, _ int) (string, string, error) {
			a.add("picture:" + kind + ":" + ref)
			return pic, "image/jpeg", nil
		},
	}
}

// A film is recognised from its name when it is added: its title and picture
// show before any file is there, through this server; another name, another guess.
func TestGuessFromTheName(t *testing.T) {
	e := newEnv(t)
	var a asked
	e.s.SetRecognizer(fakeRecognizer(t, &a))
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "https://files.example.test/Big.Buck.Bunny.2008.1080p.BluRay.x264.mkv", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	e.s.recognizeNow(d.ID)
	v := e.s.Views(e.ctx, e.adult, []Download{e.got(d.ID)})[0]
	did := id.Encode(id.Download, d.ID)
	if v.Guess == nil || v.Guess.Kind != "movie" || v.Guess.Source != "tmdb" || v.Guess.Title != "Big Buck Bunny" || v.Guess.Year != 2008 ||
		v.Guess.Image != "/api/v1/downloads/"+did+"/image" || v.Guess.Backdrop != "/api/v1/downloads/"+did+"/image?kind=backdrop" {
		t.Fatalf("%+v", v.Guess)
	}
	// The TV's page shows it on the row, wide.
	page, err := (&QueueSurface{S: e.s}).RenderFor(e.ctx, e.adult, surfaces.Request{Locale: "fr"})
	if err != nil || !strings.Contains(string(page), `"image":{"url":"/api/v1/downloads/`+did+`/image?kind=backdrop"}`) {
		t.Fatalf("%s, %v", page, err)
	}
	// The picture is the provider's, fetched by the server for whoever sees the download.
	file, ct, err := e.s.Picture(e.ctx, e.adult, d.ID, "backdrop", 720)
	if err != nil || ct != "image/jpeg" || file == "" {
		t.Fatalf("%q %q %v", file, ct, err)
	}
	if got := a.list(); got[len(got)-1] != "picture:backdrop:tmdb:/bbb-wide.jpg" {
		t.Fatalf("%v", got)
	}
	// Someone else's download: no picture either.
	other := e.adult
	other.AccountID = id.New()
	if _, _, err := e.s.Picture(e.ctx, other, d.ID, "", 0); err == nil {
		t.Fatal("someone else's download gave its picture")
	}
	// The name changes (the provider gave the real one): the old guess is no longer shown.
	row := e.got(d.ID)
	row.Name = "autre-nom.mkv"
	if err := e.store.Update(e.ctx, row); err != nil {
		t.Fatal(err)
	}
	if v := e.s.View(e.got(d.ID)); v.Guess != nil {
		t.Fatalf("an old guess: %+v", v.Guess)
	}
	if _, _, err := e.s.Picture(e.ctx, e.adult, d.ID, "", 0); err == nil {
		t.Fatal("an old guess's picture")
	}
}

// An episode is searched as a series; a name nobody knows is a guess too, and
// is not asked again.
func TestGuessSeriesAndUnknown(t *testing.T) {
	e := newEnv(t)
	var a asked
	e.s.SetRecognizer(fakeRecognizer(t, &a))
	d := Download{ID: id.New(), Owner: e.adult.AccountID, Library: e.lib.ID, Name: "Severance.S02E01.2160p.ATVP.WEB-DL.DV.H265-FLUX.mkv", State: Queued}
	g, err := e.s.recognize(e.ctx, d)
	if err != nil || g.Kind != "series" || g.Title != "Severance" || g.Poster != "tmdb:/sev.jpg" {
		t.Fatalf("%+v %v", g, err)
	}
	d.Name = "Vacances.Bretagne.zip"
	if g, err = e.s.recognize(e.ctx, d); err != nil || g.Kind != "" || g.From != d.Name {
		t.Fatalf("%+v %v", g, err)
	}
	if got := a.list(); strings.Join(got, ",") != "series:Severance,movie:Vacances Bretagne,series:Vacances Bretagne" {
		t.Fatalf("%v", got)
	}
}

// A name that says an album is looked for in the music library, else at the
// albums' source, only when it names one album for sure.
func TestGuessAnAlbum(t *testing.T) {
	e, music, _ := musicEnv(t)
	var a asked
	r := fakeRecognizer(t, &a)
	r.LibraryAlbum = func(_ context.Context, lib id.ID, artist, album string) (Found, bool, error) {
		a.add("library:" + artist + "/" + album)
		if lib == music.ID && album == "Racine carrée" {
			return Found{Title: "Racine carrée", Artist: "Stromae", Year: 2013, Poster: "/api/v1/music/albums/itm_x/cover"}, true, nil
		}
		return Found{}, false, nil
	}
	e.s.SetRecognizer(r)
	e.s.UseAlbums(func() metadata.MusicSource {
		return albums{{ID: "r1", GroupID: "g1", Title: "Discovery", Artist: "Daft Punk", Score: 100, Date: "2001-03-12"}}
	})
	d := Download{ID: id.New(), Owner: e.adult.AccountID, Library: music.ID, Name: "Stromae - Racine carrée (2013) [FLAC 24bit]", State: Queued}
	g, err := e.s.recognize(e.ctx, d)
	if err != nil || g.Kind != "album" || g.Artist != "Stromae" || g.Source != "library" || g.Poster != "/api/v1/music/albums/itm_x/cover" {
		t.Fatalf("%+v %v", g, err)
	}
	// An album already in the library: its own cover, served as it is.
	if v := guessView(d, g); v == nil || v.Image != "/api/v1/music/albums/itm_x/cover" {
		t.Fatalf("%+v", v)
	}
	// Not in the library, in automatic mode: the albums' source.
	d = Download{ID: id.New(), Owner: e.adult.AccountID, Library: e.lib.ID, Name: "Daft_Punk-Discovery-WEB-2001-GRP", State: Queued, DestinationAuto: true}
	if g, err = e.s.recognize(e.ctx, d); err != nil || g.Kind != "album" || g.Title != "Discovery" || g.Source != "musicbrainz" || g.Year != 2001 || g.Poster != "mb:release-group:g1" {
		t.Fatalf("%+v %v", g, err)
	}
	// Words of a film are not taken for an album's.
	d.Name = "Discovery.2001.1080p.WEB-DL.x264.FLAC"
	if g, _ = e.s.recognize(e.ctx, d); g.Kind == "album" {
		t.Fatalf("%+v", g)
	}
}

// « Which album? » proposes what the tracks' tags said, the name for the rest.
func TestAlbumProposalFromTheTags(t *testing.T) {
	e, _, _ := musicEnv(t)
	body := makeZip(t, entry{name: "01 - Titre.mp3", data: []byte("artist=Niska")}, entry{name: "02 - Autre.mp3", data: []byte("")})
	d := e.addAuto(serveBytes(t, body) + "/Lova-Wawacity.top.zip")
	if d.ErrCode != needsAlbumCode {
		t.Fatalf("%+v", d)
	}
	v := e.s.View(e.got(d.ID))
	if v.AlbumHint == nil || *v.AlbumHint != (AlbumHint{Artist: "Niska", Album: "Lova"}) {
		t.Fatalf("%+v", v.AlbumHint)
	}
	q := &QueueSurface{S: e.s}
	req := surfaces.Request{Locale: "fr", Params: map[string]string{"id": id.Encode(id.Download, d.ID)}}
	form, err := q.ActionFor(e.ctx, e.adult, req, "album_ask", nil)
	if err != nil || !strings.Contains(string(form), `"value":"Niska"`) {
		t.Fatalf("%s, %v", form, err)
	}
	// The job's later saves keep the proposal (it is written apart).
	row := e.got(d.ID)
	row.Guess = Guess{}
	if err := e.store.Update(e.ctx, row); err != nil {
		t.Fatal(err)
	}
	e.s.forgetGuess(d.ID)
	if v := e.s.View(e.got(d.ID)); v.AlbumHint == nil || *v.AlbumHint != (AlbumHint{Artist: "Niska", Album: "Lova"}) {
		t.Fatalf("%+v", v.AlbumHint)
	}
}

// The name read for an album: a site's, a year's and a rip's notes left out.
func TestAlbumHintCleansTheName(t *testing.T) {
	for name, want := range map[string][2]string{
		"Stromae - Racine carrée (2013) [FLAC 24bit]": {"Stromae", "Racine carrée"},
		"Lova-Wawacity.top.rar":                       {"", "Lova"},
		"Daft_Punk-Discovery-WEB-2001-GRP":            {"Daft Punk", "Discovery"},
		"Air_-_Moon_Safari":                           {"Air", "Moon Safari"},
		"Artiste - Titre.flac":                        {"Artiste", "Titre"},
	} {
		a, b := albumHint(Download{Name: name})
		if a != want[0] || b != want[1] {
			t.Errorf("%q: %q, %q", name, a, b)
		}
	}
}

// A download to someone's own space is never looked for outside: its name stays on the server.
func TestGuessNotForThePrivateSpace(t *testing.T) {
	e, _, _ := spaceEnv(t, 1<<30)
	var a asked
	e.s.SetRecognizer(fakeRecognizer(t, &a))
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "https://files.example.test/Big.Buck.Bunny.2008.1080p.mkv", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	e.s.recognizeNow(d.ID)
	if v := e.s.View(e.got(d.ID)); v.Guess != nil || len(a.list()) != 0 {
		t.Fatalf("%+v, asked %v", v.Guess, a.list())
	}
}

// A source that is not on yet keeps nothing: the name is asked about again later.
func TestGuessWaitsForItsSource(t *testing.T) {
	e := newEnv(t)
	e.s.SetRecognizer(Recognizer{Work: func(context.Context, metadata.Kind, string, int) (Found, bool, error) {
		return Found{}, false, metadata.ErrUnavailable
	}})
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "https://files.example.test/Big.Buck.Bunny.2008.mkv", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	e.s.recognizeNow(d.ID)
	if g := e.got(d.ID).Guess; g.From != "" {
		t.Fatalf("kept: %+v", g)
	}
	if !e.s.guessable(e.got(d.ID)) {
		t.Fatal("no longer asked")
	}
}
