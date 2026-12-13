package downloads

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/surfaces"
)

func TestNatureOf(t *testing.T) {
	for rel, want := range map[string]nature{
		"Severance.S02E01.2160p.mkv":                 natEpisode,
		"The.Bear.S03.1080p/The.Bear.S03E05.mkv":     natEpisode,
		"Lost/Saison 1/Lost - 1x02.mkv":              natEpisode,
		"Oppenheimer.2023.2160p.mkv":                 natFilm,
		"Dune (2021)/Dune.mkv":                       natFilm,
		"Daft Punk - Random Access Memories/01.flac": natAudio,
		"Concert 1994 (SHN)/d1t01.shn":               natAudio,
		"Album (TAK)/03.tak":                         natAudio,
		"Album DSD/01.dff":                           natAudio,
		"Album/02.wv":                                natAudio,
		"bbb_sunflower_1080p_30fps_normal.mp4":       natUnknown,
		"clip.mkv":                                   natUnknown,
		// A set says film for the one whose name does not; a season's folder never.
		"Transformers.COLLECTION.2007.2017/Transformers.mkv": natFilm,
		"Matrix.Trilogy.1080p/CD1/Matrix.mkv":                natFilm,
		"Lost.Collection/Saison 2/03 - Orientation.mkv":      natUnknown,
		"Kaamelott.Integrale/Heat.mkv":                       natUnknown,
		"bbb_sunflower.zip/bbb_sunflower_1080p_30fp.mp4":     natUnknown,
	} {
		if got := natureOf(rel); got != want {
			t.Errorf("%q: %v, want %v", rel, got, want)
		}
	}
}

// autoEnv has a films library (the env's) and a series one, both open to downloads.
func autoEnv(t *testing.T, seriesOpen bool) (*env, library.Library) {
	e := newEnv(t)
	root := filepath.Join(t.TempDir(), "series")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	lib, err := e.libs.Create(e.ctx, e.admin, "Séries", library.Series, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if seriesOpen {
		if lib, err = e.libs.SetAcceptsDownloads(e.ctx, e.admin, lib.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	e.s.o.MayDownload = func(_ context.Context, account, libraryID id.ID) (bool, error) {
		l, err := e.libs.Get(e.ctx, e.adult, libraryID)
		return err == nil && MayDownloadTo(e.adult, l), nil
	}
	return e, lib
}

func (e *env) addAuto(link string) Download {
	e.t.Helper()
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: link, Auto: true})
	if err != nil {
		e.t.Fatal(err)
	}
	return e.runJob(d.ID)
}

func (e *env) runJob(did id.ID) Download {
	e.t.Helper()
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, did)})
	if _, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {}); err != nil {
		e.t.Fatal(err)
	}
	return e.store.rows[did]
}

func files(t *testing.T, root string) []string {
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func movie(t *testing.T) string {
	return serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		rw.Write([]byte("movie"))
	})
}

func TestAutoPicksTheLibraryOfEachKind(t *testing.T) {
	e, series := autoEnv(t, true)
	base := movie(t)
	ep := e.addAuto(base + "/Severance.S02E01.2160p.mkv")
	film := e.addAuto(base + "/Oppenheimer.2023.2160p.mkv")
	if ep.State != Completed || ep.Library != series.ID || !ep.DestinationAuto {
		t.Fatalf("episode: %+v", ep)
	}
	if film.State != Completed || film.Library != e.lib.ID {
		t.Fatalf("film: %+v", film)
	}
	if got := files(t, series.Sources[0].Root); !slices.Equal(got, []string{"Severance/Saison 2/Severance.S02E01.2160p.mkv"}) {
		t.Fatalf("series: %v", got)
	}
	if got := e.library(); !slices.Equal(got, []string{"Oppenheimer (2023)/Oppenheimer.2023.2160p.mkv"}) {
		t.Fatalf("films: %v", got)
	}
}

// A series library closed to downloads is not chosen for an account that may
// not use it: the episode goes to a library it may fill.
func TestAutoKeepsToTheAccountsRights(t *testing.T) {
	e, series := autoEnv(t, false)
	ep := e.addAuto(movie(t) + "/Severance.S02E01.mkv")
	if ep.State != Completed || ep.Library != e.lib.ID {
		t.Fatalf("%+v", ep)
	}
	if got := files(t, series.Sources[0].Root); len(got) != 0 {
		t.Fatalf("closed library filled: %v", got)
	}
}

// What the name does not tell waits for an answer, file kept; the answer files it.
func TestAutoAsksWhenTheNameSaysNothing(t *testing.T) {
	e, series := autoEnv(t, true)
	d := e.addAuto(movie(t) + "/clip.mkv")
	if d.State != Paused || d.ErrCode != needsChoiceCode {
		t.Fatalf("%+v", d)
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
		t.Fatalf("file not kept: %v", err)
	}
	if len(e.library()) != 0 || len(files(t, series.Sources[0].Root)) != 0 {
		t.Fatal("filed without an answer")
	}
	// The page offers the two answers.
	page, err := (&QueueSurface{S: e.s}).RenderFor(e.ctx, e.adult, surfaces.Request{Locale: "fr"})
	if err != nil || !strings.Contains(string(page), "classify_series") || !strings.Contains(string(page), "Film ou série") {
		t.Fatalf("%s, %v", page, err)
	}
	if _, err := (&QueueSurface{S: e.s}).ActionFor(e.ctx, e.adult, surfaces.Request{Params: map[string]string{"id": id.Encode(id.Download, d.ID)}}, "classify_series", nil); err != nil {
		t.Fatal(err)
	}
	if d = e.store.rows[d.ID]; d.State != Queued || d.Library != series.ID || d.DestinationAuto {
		t.Fatalf("after the answer: %+v", d)
	}
	if d = e.runJob(d.ID); d.State != Completed {
		t.Fatalf("%+v", d)
	}
	if got := files(t, series.Sources[0].Root); !slices.Equal(got, []string{"clip/Saison 1/clip.mkv"}) {
		t.Fatalf("series: %v", got)
	}
}

// The TMDB id, when given, goes beside the files as the NFO the catalogue reads;
// a series gets it in its tvshow.nfo.
func TestClassifyWithTMDBWritesTheNFO(t *testing.T) {
	e, series := autoEnv(t, true)
	q := &QueueSurface{S: e.s}
	base := movie(t)
	film := e.addAuto(base + "/clip.mkv")
	show := e.addAuto(base + "/bonus.mkv")
	params := func(d Download) surfaces.Request {
		return surfaces.Request{Locale: "fr", Params: map[string]string{"id": id.Encode(id.Download, d.ID)}}
	}
	form, err := q.ActionFor(e.ctx, e.adult, params(film), "classify_ask", nil)
	if err != nil || !strings.Contains(string(form), `"key":"tmdb"`) {
		t.Fatalf("%s, %v", form, err)
	}
	if _, err := q.ActionFor(e.ctx, e.adult, params(film), "classify", map[string]any{"kind": "movie", "tmdb": "x"}); err == nil {
		t.Fatal("a bad id was taken")
	}
	if _, err := q.ActionFor(e.ctx, e.adult, params(film), "classify", map[string]any{"kind": "movie",
		"tmdb": "https://www.themoviedb.org/movie/10378-big-buck-bunny"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.ActionFor(e.ctx, e.adult, params(show), "classify", map[string]any{"kind": "series", "tmdb": " 1399 "}); err != nil {
		t.Fatal(err)
	}
	e.runJob(film.ID)
	e.runJob(show.ID)
	nfo, err := os.ReadFile(filepath.Join(e.root, "clip", "clip.nfo"))
	if err != nil || string(nfo) != "https://www.themoviedb.org/movie/10378\n" {
		t.Fatalf("film nfo %q, %v (%v)", nfo, err, e.library())
	}
	nfo, err = os.ReadFile(filepath.Join(series.Sources[0].Root, "bonus", "tvshow.nfo"))
	if err != nil || string(nfo) != "https://www.themoviedb.org/tv/1399\n" {
		t.Fatalf("series nfo %q, %v (%v)", nfo, err, files(t, series.Sources[0].Root))
	}
	// Skipping it is the two quick answers: no NFO.
	other := e.addAuto(base + "/other.mkv")
	if _, err := q.ActionFor(e.ctx, e.adult, params(other), "classify_movie", nil); err != nil {
		t.Fatal(err)
	}
	e.runJob(other.ID)
	if _, err := os.Stat(filepath.Join(e.root, "other", "other.nfo")); err == nil {
		t.Fatal("an NFO without an id")
	}
}
