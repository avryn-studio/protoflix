package sqlstore_test

import (
	"testing"

	"protoflix/server/internal/platform/id"
)

// A song of the library is found by its YouTube video, or by its artist and
// title whatever their case; nothing else matches (ADR 0051).
func TestFileWithTags(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("Cozik/Bambins/01 - Bambins.opus", map[string]string{"title": "Bambins", "artist": "Cozik", "album": "Bambins", "youtube": "aaaaaaaaaa1"})
	m.sync()
	for _, c := range []struct {
		want map[string]string
		ok   bool
	}{
		{map[string]string{"youtube": "aaaaaaaaaa1"}, true},
		{map[string]string{"title": "BAMBINS ", "artist": "cozik"}, true},
		{map[string]string{"youtube": "zzzzzzzzzz1"}, false},
		{map[string]string{"title": "Bambins", "artist": "Quelqu'un d'autre"}, false},
		{map[string]string{"title); DROP TABLE x;--": "a"}, false},
	} {
		src, rel, _, ok, err := m.store.FileWithTags(m.ctx, m.src.LibraryID, c.want, 0)
		if err != nil || ok != c.ok {
			t.Errorf("%v: %v %v", c.want, ok, err)
		}
		if ok && (src != m.src.ID || rel != "Cozik/Bambins/01 - Bambins.opus") {
			t.Errorf("%v: %v %q", c.want, src, rel)
		}
	}
	if _, _, _, ok, _ := m.store.FileWithTags(m.ctx, id.New(), map[string]string{"youtube": "aaaaaaaaaa1"}, 0); ok {
		t.Error("found in another library")
	}
}

// The YouTube videos of a library's songs: what YouTube Music need not suggest
// again (ADR 0051).
func TestYouTubeVideosOfALibrary(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("Cozik/Bambins/01 - Bambins.opus", map[string]string{"title": "Bambins", "artist": "Cozik", "youtube": "aaaaaaaaaa1"})
	m.tone("Cozik/Bambins/02 - Ocean.opus", map[string]string{"title": "Ocean", "artist": "Cozik"})
	m.sync()
	got, err := m.store.YouTubeVideos(m.ctx, []id.ID{m.src.LibraryID}, 10)
	if err != nil || len(got) != 1 || got[0] != "aaaaaaaaaa1" {
		t.Fatalf("%v %v", got, err)
	}
	if got, _ := m.store.YouTubeVideos(m.ctx, []id.ID{id.New()}, 10); len(got) != 0 {
		t.Errorf("another library: %v", got)
	}
}
