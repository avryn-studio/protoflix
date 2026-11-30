package downloads

import (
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
)

// filed is where a film named name lands in the test's films library: its own folder.
func filed(name string) string {
	return filepath.Join(strings.TrimSuffix(name, filepath.Ext(name)), name)
}

func TestFolderFor(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"Severance (2022)/Season 02", "Dune Part Two (2024)", "Lost/Saison 1", "Tulsa King/Spéciaux"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		kind      library.Kind
		rel, want string
	}{
		{library.Movies, "Oppenheimer.2023.2160p.UHD.BluRay.x265-GROUP.mkv", "Oppenheimer (2023)"},
		{library.Movies, "dune.part.two.2024.MULTi.1080p.WEB.mkv", "Dune Part Two (2024)"}, // taken over
		{library.Movies, "bbb_sunflower_1080p_30fps_normal.mp4/bbb_sunflower_1080p_30fps_normal.mp4", "bbb sunflower"},
		{library.Series, "Severance.S02E01.2160p.ATVP.WEB-DL.mkv", "Severance (2022)/Season 02"}, // both taken over
		{library.Series, "The.Bear.S03E04.1080p.mkv", "The Bear/Saison 3"},
		{library.Series, "The.Bear.S03.1080p/The.Bear.S03E05.1080p.mkv", "The Bear/Saison 3"},
		{library.Series, "Lost/Saison 1/Lost - 1x02.mkv", "Lost/Saison 1"},
		{library.Series, "Tulsa.King.S00E01.mkv", "Tulsa King/Spéciaux"},
		{library.Series, "a series with no episode.mkv", "a series with no episode/Saison 1"},
		{library.Music, "Artist - Album/01 - Song.flac", ""},
		{library.Private, "Oppenheimer.2023.mkv", ""},
	}
	for _, c := range cases {
		if got := folderFor(root, c.kind, c.rel); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.kind, c.rel, got, c.want)
		}
	}
}

// A season pack in a ZIP, sent to a series library, lands in its season folder.
func TestArchiveFiledIntoSeasons(t *testing.T) {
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
		entry{name: "The.Bear.S03.1080p/The.Bear.S03E01.1080p.mkv", data: []byte("one")},
		entry{name: "The.Bear.S03.1080p/The.Bear.S03E02.1080p.mkv", data: []byte("two")},
		entry{name: "The.Bear.S03.1080p/The.Bear.S03.sample.mkv", data: []byte("s")},
	)
	d, err := e.s.Add(e.ctx, e.admin, Request{Kind: "url", Source: serveBytes(t, body) + "/The.Bear.S03.1080p.zip", Library: lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	if _, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	d = e.store.rows[d.ID]
	if d.State != Completed {
		t.Fatalf("%+v", d)
	}
	e.root = root
	got := e.library()
	want := []string{"The Bear/Saison 3/The.Bear.S03E01.1080p.mkv", "The Bear/Saison 3/The.Bear.S03E02.1080p.mkv"}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Fatalf("library: %v", got)
		}
	}
	if len(got) != 2 || d.ImportedAs != "The Bear/Saison 3/The.Bear.S03E02.1080p.mkv" { // the sample stays out
		t.Fatalf("imported as %q", d.ImportedAs)
	}
}

// A direct link to a film lands in its own folder.
func TestDirectFilmFiled(t *testing.T) {
	e := newEnv(t)
	base := serve(t, func(rw http.ResponseWriter, _ *http.Request) { rw.Write([]byte("movie")) })
	d, err := e.fetch(base+"/Oppenheimer.2023.2160p.mkv", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if got := e.library(); !slices.Equal(got, []string{"Oppenheimer (2023)/Oppenheimer.2023.2160p.mkv"}) {
		t.Fatalf("library: %v", got)
	}
}
