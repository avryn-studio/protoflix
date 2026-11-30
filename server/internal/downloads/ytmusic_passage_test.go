package downloads

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/platform/id"
)

func waitPassage(t *testing.T, e *env, video string) PassageState {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, err := e.s.Passage(video)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != "coming" || time.Now().After(deadline) {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A song the chaining plays comes in like a download but stays out of every
// library, is served from the passing folder, and the module keeps no copy.
func TestYouTubePassingSongStaysOutOfTheLibrary(t *testing.T) {
	e, music, _ := musicEnv(t)
	f := withYTMusic(t, e)
	one := f.tagged(t, "p1/Artiste/Single/Un.opus", "artist=Artiste;album=Single;title=Un")
	f.status = func(n int) (ytmusicwire.Status, error) {
		s := ytmusicwire.Status{Ref: "p1", Size: 100, Done: 10}
		if n >= 2 {
			s.Size, s.Done, s.Complete, s.Files = one.Size, one.Size, true, []ytmusicwire.File{one}
		}
		return s, nil
	}
	if _, err := e.s.Passage("../etc/x"); err == nil {
		t.Fatal("a path was taken for a video id")
	}
	if st := waitPassage(t, e, "dQw4w9WgXcQ"); st.State != "ready" {
		t.Fatalf("%+v, calls %v", st, f.calls)
	}
	p, ok := e.s.PassageFile("dQw4w9WgXcQ")
	if !ok || filepath.Dir(p) != e.s.passageDir() {
		t.Fatalf("%q %v", p, ok)
	}
	if len(f.links) != 1 || f.links[0] != "https://music.youtube.com/watch?v=dQw4w9WgXcQ" || len(f.erased) != 1 {
		t.Errorf("links %v, erased %v", f.links, f.erased)
	}
	_ = filepath.WalkDir(music.Sources[0].Root, func(path string, de os.DirEntry, _ error) error {
		if de != nil && !de.IsDir() {
			t.Errorf("in the library: %s", path)
		}
		return nil
	})
	// Asked again: here already, nothing fetched.
	if st := waitPassage(t, e, "dQw4w9WgXcQ"); st.State != "ready" || len(f.links) != 1 {
		t.Errorf("%+v %v", st, f.links)
	}
}

// Songs not played for a month go.
func TestYouTubePassingSongsAreSwept(t *testing.T) {
	e := newEnv(t)
	withYTMusic(t, e)
	dir := e.s.passageDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	old, fresh := filepath.Join(dir, "oldoldold01.opus"), filepath.Join(dir, "newnewnew01.opus")
	for _, p := range []string{old, fresh} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-passageLife - time.Hour)
	_ = os.Chtimes(old, long, long)
	e.s.sweepPassages()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("a song not played for a month was kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error(err)
	}
}

// The same song asked twice is filed once: the second download points at the
// file already there, found by its YouTube video, or at the same path.
func TestYouTubeSongNeverTwice(t *testing.T) {
	e, music, _ := musicEnv(t)
	f := withYTMusic(t, e)
	seen := map[string]string{} // "key=value;…" → rel, as the catalogue would answer
	const length = 200_000      // ms, the length of every song there
	e.s.o.FileWithTags = func(_ context.Context, lib id.ID, want map[string]string, _ int64) (id.ID, string, int64, bool, error) {
		var keys []string
		for k, v := range want {
			keys = append(keys, k+"="+strings.ToLower(v))
		}
		sort.Strings(keys)
		if rel := seen[strings.Join(keys, ";")]; lib == music.ID && rel != "" {
			return music.Sources[0].ID, rel, length, true, nil
		}
		return id.ID{}, "", 0, false, nil
	}
	fetch := func(ref, rel, tags string) Download {
		t.Helper()
		file := f.tagged(t, ref+"/"+rel, tags)
		f.status = func(n int) (ytmusicwire.Status, error) {
			return ytmusicwire.Status{Ref: ref, Size: file.Size, Done: file.Size, Complete: true, Files: []ytmusicwire.File{file}}, nil
		}
		d, err := e.runYT(t, Request{Kind: "url", Source: "https://music.youtube.com/watch?v=" + ref, Library: music.ID})
		if err != nil || d.State != Completed {
			t.Fatalf("%+v %v", d, err)
		}
		return d
	}
	songs := func() []string {
		var got []string
		_ = filepath.WalkDir(music.Sources[0].Root, func(p string, de os.DirEntry, _ error) error {
			if de != nil && !de.IsDir() {
				got = append(got, p)
			}
			return nil
		})
		return got
	}
	first := fetch("aaaaaaaaaa1", "Cozik/Bambins/01 - Bambins.opus", "artist=Cozik;album_artist=Cozik;album=Bambins;title=Bambins;track=1;youtube=aaaaaaaaaa1")
	seen["youtube=aaaaaaaaaa1"] = first.ImportedAs
	seen["artist=cozik;title=bambins"] = first.ImportedAs
	// The same video by another way, named otherwise: found by its tag.
	again := fetch("aaaaaaaaaa2", "Cozik/Bambins/Bambins.opus", "artist=Cozik;album_artist=Cozik;album=Bambins;title=Bambins;youtube=aaaaaaaaaa1")
	if got := songs(); len(got) != 1 || again.ImportedAs != first.ImportedAs {
		t.Fatalf("by tag: %v, %q vs %q", got, again.ImportedAs, first.ImportedAs)
	}
	// Another video of the same song, same album and number: found by its path.
	third := fetch("aaaaaaaaaa3", "Cozik/Bambins/01 - Bambins.opus", "artist=Cozik;album_artist=Cozik;album=Bambins;title=Bambins;track=1;youtube=bbbbbbbbbb1")
	if got := songs(); len(got) != 1 || third.ImportedAs != first.ImportedAs {
		t.Fatalf("by path: %v, %q", got, third.ImportedAs)
	}
	// The single of a song already there from its album: same artist, same title.
	single := fetch("aaaaaaaaaa4", "Cozik/Bambins (single)/Bambins.opus", "artist=Cozik;album_artist=Cozik;album=Bambins (single);title=BAMBINS;youtube=cccccccccc1;seconds=202")
	if got := songs(); len(got) != 1 || single.ImportedAs != first.ImportedAs {
		t.Fatalf("by artist and title: %v, %q", got, single.ImportedAs)
	}
	// A live of it, the same title but much longer, is another song.
	live := fetch("aaaaaaaaaa6", "Cozik/En concert/Bambins.opus", "artist=Cozik;album_artist=Cozik;album=En concert;title=Bambins;youtube=eeeeeeeeee1;seconds=260")
	if got := songs(); len(got) != 2 || live.ImportedAs == first.ImportedAs {
		t.Fatalf("a live: %v, %q", got, live.ImportedAs)
	}
	// Another song of the artist does come in.
	other := fetch("aaaaaaaaaa5", "Cozik/Bambins/02 - Ocean.opus", "artist=Cozik;album_artist=Cozik;album=Bambins;title=Ocean;track=2;youtube=dddddddddd1")
	if got := songs(); len(got) != 3 || other.ImportedAs == first.ImportedAs {
		t.Fatalf("another song: %v", got)
	}
}
