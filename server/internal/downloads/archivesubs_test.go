package downloads

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transfer"
)

// A film's subtitles come out of its archive beside it, named after it, where
// the catalog finds them with their language; what it cannot read stays out.
func TestArchiveSubtitlesBesideTheFilm(t *testing.T) {
	e := archivesEnv(t)
	body := makeZip(t,
		entry{name: "Dune.2021/Dune.2021.1080p.mkv", data: []byte("movie")},
		entry{name: "Dune.2021/Dune.2021.1080p.fr.forced.srt", data: []byte("1\n00:00:01,000 --> 00:00:02,000\nBonjour\n")},
		entry{name: "Dune.2021/Subs/English.srt", data: []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n")},
		entry{name: "Dune.2021/Dune.2021.1080p.sup", data: []byte("PG")},
		entry{name: "Dune.2021/Subs/notes.txt", data: []byte("hi")},
	)
	d, err := e.fetch(serveBytes(t, body)+"/Dune.2021.zip", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	want := []string{"Dune (2021)/Dune.2021.1080p.English.srt", "Dune (2021)/Dune.2021.1080p.fr.forced.srt", "Dune (2021)/Dune.2021.1080p.mkv"}
	if got := e.library(); !slices.Equal(got, want) {
		t.Fatalf("library: %v", got)
	}
	if d.ImportDone != 1 || d.ImportedAs != "Dune (2021)/Dune.2021.1080p.mkv" {
		t.Fatalf("counts: %+v", d)
	}
	root, err := storage.OpenRoot(e.root)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var langs []string
	for _, s := range catalog.FindSidecars(root, "Dune (2021)/Dune.2021.1080p.mkv") {
		langs = append(langs, s.Stream.Language)
	}
	if slices.Sort(langs); !slices.Equal(langs, []string{"eng", "fre"}) {
		t.Fatalf("tracks seen by the catalog: %v", langs)
	}
	if left := e.incomingFiles(); len(left) != 0 {
		t.Fatalf("incoming folder: %v", left)
	}
}

// In a season, each episode gets its own: by its name, or by its folder under
// Subs. One that belongs to none stays out.
func TestArchiveSubtitlesOfEachEpisode(t *testing.T) {
	e := archivesEnv(t)
	root := filepath.Join(t.TempDir(), "series")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	lib, err := e.libs.Create(e.ctx, e.admin, "Séries", library.Series, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	body := makeZip(t,
		entry{name: "The.Bear.S03/The.Bear.S03E01.mkv", data: []byte("one")},
		entry{name: "The.Bear.S03/The.Bear.S03E02.mkv", data: []byte("two")},
		entry{name: "The.Bear.S03/The.Bear.S03E01.en.srt", data: []byte("a")},
		entry{name: "The.Bear.S03/Subs/The.Bear.S03E02/2_French.srt", data: []byte("b")},
		entry{name: "The.Bear.S03/Subs/whatever.srt", data: []byte("c")},
	)
	d, err := e.s.Add(e.ctx, e.admin, Request{Kind: "url", Source: serveBytes(t, body) + "/The.Bear.S03.zip", Library: lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	if _, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	if d = e.store.rows[d.ID]; d.State != Completed {
		t.Fatalf("%+v", d)
	}
	e.root = root
	want := []string{"The Bear/Saison 3/The.Bear.S03E01.en.srt", "The Bear/Saison 3/The.Bear.S03E01.mkv",
		"The Bear/Saison 3/The.Bear.S03E02.2.French.srt", "The Bear/Saison 3/The.Bear.S03E02.mkv"}
	if got := e.library(); !slices.Equal(got, want) {
		t.Fatalf("library: %v", got)
	}
}

func TestSubtitleTarget(t *testing.T) {
	videos := []placedVideo{{orig: "Show/Show.S01E01.mkv"}, {orig: "Show/Show.S01E01.part2.mkv"}, {orig: "Show/Show.S01E02.mkv"}}
	for sub, want := range map[string]struct {
		i    int
		tags string
	}{
		"Show/Show.S01E01.fr.srt":         {0, ".fr"},
		"Show/Show.S01E01.part2.srt":      {1, ""}, // the longest name wins
		"Show/subs/Show.S01E02.sdh.srt":   {2, ".sdh"},
		"Show/Subs/Show.S01E02/3_Eng.srt": {2, ".3.Eng"},
		"Show/Show.S01E0.srt":             {-1, ""},
		"Show/Show.S01E012.srt":           {-1, ""}, // "Show.S01E01" then "2": another name
		"Other/Show.S01E01.fr.srt":        {-1, ""}, // another folder
		`Show\Show.S01E02.de.srt`:         {2, ".de"},
		"Show/English.srt":                {-1, ""}, // three videos: whose?
	} {
		if i, tags := subtitleTarget(sub, videos); i != want.i || tags != want.tags {
			t.Errorf("%s: %d %q, want %d %q", sub, i, tags, want.i, want.tags)
		}
	}
	if i, tags := subtitleTarget("Film/Subs/English Forced.srt", videos[:1]); i != 0 || tags != ".English.Forced" {
		t.Errorf("the only video: %d %q", i, tags)
	}
}

// besideVideo says that the library holds the video ending in video and, in
// its folder, each subtitle name.
func besideVideo(t *testing.T, got []string, video string, subs ...string) {
	t.Helper()
	i := slices.IndexFunc(got, func(p string) bool { return path.Base(p) == video })
	if i < 0 {
		t.Fatalf("no %s in %v", video, got)
	}
	for _, s := range subs {
		if !slices.Contains(got, path.Join(path.Dir(got[i]), s)) {
			t.Errorf("no %s beside %s: %v", s, got[i], got)
		}
	}
	if len(got) != 1+len(subs) {
		t.Errorf("library: %v", got)
	}
}

// A drop of files keeps the subtitles that came with the film.
func TestDroppedSubtitlesBesideTheFilm(t *testing.T) {
	e := newEnv(t)
	d, err := e.drop(e.adult, e.lib.ID, 3, dropped{"Le Film (2020).mkv", []byte("une vidéo")},
		dropped{"Le Film (2020).fr.srt", []byte("1\n00:00:01,000 --> 00:00:02,000\nSalut\n")}, dropped{"lisez-moi.txt", []byte("pub")})
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	besideVideo(t, e.library(), "Le Film (2020).mkv", "Le Film (2020).fr.srt")
	if len(e.incomingFiles()) != 0 {
		t.Fatalf("incoming: %v", e.incomingFiles())
	}
}

// A torrent client's subtitles are copied beside the film; the client keeps its own.
func TestClientSubtitlesBesideTheFilm(t *testing.T) {
	e := newEnv(t)
	folder := t.TempDir()
	write(t, filepath.Join(folder, "Film.2020/Film.2020.mkv"), "movie")
	write(t, filepath.Join(folder, "Film.2020/Film.2020.en.srt"), "a")
	write(t, filepath.Join(folder, "Film.2020/Subs/French.srt"), "b")
	c := &fakeClient{st: transfer.Status{Ref: "abc", Name: "Film.2020", Ratio: 1, Done: true, Files: []transfer.File{
		{Path: "Film.2020/Film.2020.mkv"}, {Path: "Film.2020/Film.2020.en.srt"}, {Path: "Film.2020/Subs/French.srt"}}}}
	e.attach(c, folder)
	d := e.magnet()
	if err := e.run(d); err != nil {
		t.Fatal(err)
	}
	if got := e.store.rows[d.ID]; got.State != Completed {
		t.Fatalf("%+v", got)
	}
	besideVideo(t, e.library(), "Film.2020.mkv", "Film.2020.en.srt", "Film.2020.French.srt")
	if _, err := os.Stat(filepath.Join(folder, "Film.2020/Subs/French.srt")); err != nil {
		t.Errorf("the client lost its copy: %v", err)
	}
}

// The torrent module's subtitles are taken beside their episode.
func TestTorrentSubtitlesBesideTheEpisode(t *testing.T) {
	e := newEnv(t)
	f := withProgram(t, e)
	ep1 := f.file(t, "aa/Série/E01.mkv", 2000)
	sub := f.file(t, "aa/Série/E01.fr.srt", 30)
	f.status = func(int) torrentwire.Status {
		return torrentwire.Status{Ref: "aa", Name: "Série", HasInfo: true, Size: 2030, Done: 2030, Complete: true, Files: []torrentwire.File{ep1, sub}}
	}
	d, err := e.runMagnet(t)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	besideVideo(t, e.library(), "E01.mkv", "E01.fr.srt")
}
