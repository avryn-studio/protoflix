package catalog

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"protoflix/server/internal/storage"
)

func TestParseSidecar(t *testing.T) {
	for _, c := range []struct {
		name, lang, title, codec string
		forced, hi, ok           bool
	}{
		{name: "Film.srt", codec: "subrip", ok: true},
		{name: "film.SRT", codec: "subrip", ok: true},
		{name: "Film.fr.srt", lang: "fre", codec: "subrip", ok: true},
		{name: "Film.FRA.forced.srt", lang: "fre", codec: "subrip", forced: true, ok: true},
		{name: "Film.en.sdh.vtt", lang: "eng", codec: "webvtt", hi: true, ok: true},
		{name: "Film.fr-CA.ass", lang: "fre", codec: "ass", ok: true},
		{name: "Film.VFF.ssa", lang: "fre", codec: "ssa", ok: true},
		{name: "Film.fr.commentaire.srt", lang: "fre", title: "commentaire", codec: "subrip", ok: true},
		{name: "Film.xyz.srt", title: "xyz", codec: "subrip", ok: true},
		{name: "Film 2.srt"},
		{name: "Filmographie.srt"},
		{name: "Autre.fr.srt"},
		{name: "Film.fr.txt"},
		{name: "Film.fr.sub"},
		{name: "Film.mkv"},
	} {
		st, ok := parseSidecar(c.name, "Film")
		if ok != c.ok {
			t.Errorf("%s: ok=%v", c.name, ok)
			continue
		}
		if ok && (st.Language != c.lang || st.Title != c.title || st.Codec != c.codec || st.Forced != c.forced || st.HearingImpaired != c.hi || st.SubtitleFormat != "text") {
			t.Errorf("%s: %+v", c.name, st)
		}
	}
}

func TestFindSidecars(t *testing.T) {
	dir := t.TempDir()
	write := func(rel string, size int) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Repeat("x", size)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"films/Film.mkv", "films/Film.fr.srt", "films/Film.en.forced.vtt", "films/Film.2.mkv", "films/Film.2.srt",
		"films/Subs/Film.es.ass", "films/Autre/Film.de.srt", "films/Autre.fr.srt"} {
		write(f, 10)
	}
	write("films/Film.it.srt", SidecarMaxBytes+1) // too big
	if err := os.MkdirAll(filepath.Join(dir, "films", "Film.dir.srt"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := storage.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	got := FindSidecars(root, "films/Film.mkv")
	var paths []string
	seen := map[int]bool{}
	for _, s := range got {
		paths = append(paths, s.RelPath)
		if s.Stream.Index < sidecarBase || s.Stream.Index >= sidecarBase+sidecarSpan || seen[s.Stream.Index] {
			t.Errorf("index of %s: %d", s.RelPath, s.Stream.Index)
		}
		seen[s.Stream.Index] = true
	}
	if j := strings.Join(paths, "|"); j != "films/Film.en.forced.vtt|films/Film.fr.srt|films/Subs/Film.es.ass" && j != "films/Film.en.forced.vtt|films/Subs/Film.es.ass|films/Film.fr.srt" {
		t.Fatalf("found: %s", j)
	}
	// The same name keeps its track id.
	if again := FindSidecars(root, "films/Film.mkv"); again[0].Stream.Index != got[0].Stream.Index {
		t.Fatal("track id changed between two looks")
	}
	if got := FindSidecars(root, "films/Film.2.mkv"); len(got) != 1 || got[0].RelPath != "films/Film.2.srt" {
		t.Fatalf("Film.2: %+v", got)
	}
	if got := FindSidecars(root, "absent/Film.mkv"); got != nil {
		t.Fatalf("missing folder: %+v", got)
	}
}

func TestSidecarLinkOutOfTheSourceIsIgnored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	dir, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.srt")
	if err := os.WriteFile(secret, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "Film.fr.srt")); err != nil {
		t.Fatal(err)
	}
	root, err := storage.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if got := FindSidecars(root, "Film.mkv"); len(got) != 0 {
		t.Fatalf("followed: %+v", got)
	}
}
