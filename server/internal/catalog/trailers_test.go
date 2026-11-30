package catalog

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

func TestTrailerLinks(t *testing.T) {
	src, other := id.New(), id.New()
	dune, inception, show := id.New(), id.New(), id.New()
	works := []LocalFile{
		{SourceID: src, RootID: dune, RelPath: "Films/Dune (2021)/Dune (2021).mkv"},
		{SourceID: src, RootID: dune, RelPath: "Films/Dune (2021)/Dune (2021) - 4K.mkv"},
		{SourceID: src, RootID: inception, RelPath: "A plat/Inception.mkv"},
		{SourceID: src, RootID: dune, RelPath: "A plat/Dune.mkv"},
		{SourceID: src, RootID: show, RelPath: "Séries/Lost/Saison 1/Lost S01E01.mkv"},
		{SourceID: other, RootID: inception, RelPath: "Ailleurs/Inception.mkv"},
	}
	for _, c := range []struct {
		rel, kind, name string
		want            id.ID
	}{
		{"Films/Dune (2021)/Dune (2021)-trailer.mp4", "trailer", "Bande-annonce", dune},
		{"Films/Dune (2021)/Dune (2021)-TEASER.mp4", "teaser", "Teaser", dune},
		{"Films/Dune (2021)/Trailers/Version longue.mp4", "trailer", "Version longue", dune},
		{"Films/Dune (2021)/trailer.mp4", "trailer", "Bande-annonce", dune},
		{"A plat/Inception-trailer.mp4", "trailer", "Bande-annonce", inception},
		{"Séries/Lost/trailers/Saison 1.mp4", "trailer", "Saison 1", show},
		// A folder of several works says nothing.
		{"A plat/trailer.mp4", "", "", id.Nil},
		{"A plat/Trailers/Bande-annonce.mp4", "", "", id.Nil},
		{"A plat/Absent-trailer.mp4", "", "", id.Nil},
		// The top of a source neither.
		{"trailer.mp4", "", "", id.Nil},
		// Not a trailer.
		{"Films/Dune (2021)/Dune (2021)-sample.mkv", "", "", id.Nil},
		{"Films/Dune (2021)/Extras/Interview.mkv", "", "", id.Nil},
	} {
		got := TrailerLinks([]LocalFile{{SourceID: src, RelPath: c.rel}}, works)
		if c.want == id.Nil {
			if len(got) != 0 {
				t.Errorf("%s: linked to %v", c.rel, got)
			}
			continue
		}
		if len(got) != 1 || got[0].ItemID != c.want || got[0].Kind != c.kind || got[0].Name != c.name {
			t.Errorf("%s: got %+v", c.rel, got)
		}
	}
	if got := TrailerLinks([]LocalFile{{SourceID: other, RelPath: "A plat/Inception-trailer.mp4"}}, works); len(got) != 0 {
		t.Errorf("another source's file was linked: %+v", got)
	}
}

func TestShortLanguage(t *testing.T) {
	for in, want := range map[string]string{"fr": "fr", "fre": "fr", "fra": "fr", "FR-ca": "fr", "eng": "en", "en_US": "en",
		"ger": "de", "hi": "hi", "und": "", "": "", "n'importe quoi": ""} {
		for range 20 { // never at the mercy of a map's order
			if got := shortLanguage(in); got != want {
				t.Fatalf("%q: %q, want %q", in, got, want)
			}
		}
	}
}

func TestCleanVideosKeepsOnlyWhatIsSafe(t *testing.T) {
	in := []metadata.Video{
		{Key: "abcDEF_123-", Kind: "trailer", Name: " Officielle ", Language: "fr"},
		{Key: "abcDEF_123-", Kind: "trailer", Name: "Doublon"},
		{Key: `x"><script>`, Kind: "trailer", Name: "Pirate"},
		{Key: "../../evil", Kind: "trailer", Name: "Pirate"},
		{Key: "short", Kind: "trailer", Name: "Trop court"},
		{Key: "abcDEF_clip1", Kind: "clip", Name: "Extrait"},
		{Key: "abcDEF_noname", Kind: "teaser", Name: "  ", Language: "xx"},
		{Key: "abcDEF_long", Kind: "teaser", Name: strings.Repeat("é", 300)},
	}
	got := cleanVideos(in)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if got[0].Name != "Officielle" || got[0].Language != "fr" {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Name != "Bande-annonce" || got[1].Language != "xx" {
		t.Errorf("second: %+v", got[1])
	}
	if n := len([]rune(got[2].Name)); n != 200 {
		t.Errorf("name of %d characters", n)
	}
	var many []metadata.Video
	for _, c := range "abcdefghijklmn" {
		many = append(many, metadata.Video{Key: "keykey" + string(c), Kind: "trailer", Name: "x"})
	}
	if n := len(cleanVideos(many)); n != maxVideos {
		t.Errorf("%d kept", n)
	}
}

func TestSortTrailers(t *testing.T) {
	fr, en := "fr", "en"
	in := []TrailerView{
		{ID: "yt-en", Source: TrailerYouTube, Type: "trailer", Language: &en},
		{ID: "yt-none", Source: TrailerYouTube, Type: "trailer"},
		{ID: "yt-fr-teaser", Source: TrailerYouTube, Type: "teaser", Language: &fr},
		{ID: "yt-fr", Source: TrailerYouTube, Type: "trailer", Language: &fr},
		{ID: "local-fr", Source: TrailerLocal, Type: "trailer", Language: &fr},
	}
	sortTrailers(in, []string{"fr", "en"})
	var ids []string
	for _, v := range in {
		ids = append(ids, v.ID)
	}
	if want := []string{"local-fr", "yt-fr", "yt-fr-teaser", "yt-en", "yt-none"}; !slices.Equal(ids, want) {
		t.Errorf("%v", ids)
	}
}

type fakeVideos struct {
	asked []string
	fail  map[string]error
}

func (*fakeVideos) Name() string { return "tmdb" }
func (f *fakeVideos) Videos(_ context.Context, _ metadata.Kind, id string) ([]metadata.Video, error) {
	f.asked = append(f.asked, id)
	if err := f.fail[id]; err != nil {
		return nil, err
	}
	return []metadata.Video{{Key: "video-of-" + id, Kind: "trailer", Name: "BA"}}, nil
}

type fakeVideoStore struct {
	TrailerStore
	todo []VideoRef
	got  map[string][]metadata.Video
}

func (f *fakeVideoStore) VideosToAsk(_ context.Context, _ id.ID, _ string, _ time.Time, limit int) ([]VideoRef, error) {
	return slices.Clone(f.todo[:min(limit, len(f.todo))]), nil
}

func (f *fakeVideoStore) ReplaceVideos(_ context.Context, ref VideoRef, _ string, v []metadata.Video, _ time.Time) error {
	f.got[ref.ExternalID] = v
	f.todo = slices.DeleteFunc(f.todo, func(x VideoRef) bool { return x.ExternalID == ref.ExternalID })
	return nil
}

func TestSyncVideos(t *testing.T) {
	gone := errors.New("down")
	store := &fakeVideoStore{got: map[string][]metadata.Video{},
		todo: []VideoRef{{ExternalID: "1", Kind: Movie}, {ExternalID: "2", Kind: Series}, {ExternalID: "3", Kind: Movie}, {ExternalID: "4", Kind: Movie}}}
	p := &fakeVideos{fail: map[string]error{"2": metadata.ErrNotFound, "3": gone}}
	m := NewMatcher(nil, nil)
	n, err := m.SyncVideos(context.Background(), p, store, id.New())
	if !errors.Is(err, gone) || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(store.got["1"]) != 1 {
		t.Errorf("first work: %+v", store.got["1"])
	}
	if v, ok := store.got["2"]; !ok || len(v) != 0 {
		t.Errorf("a work the provider does not know is settled, with none: %v %v", v, ok)
	}
	if _, ok := store.got["3"]; ok {
		t.Error("a failure must leave the work to ask again")
	}
	p.fail = nil
	if n, err := m.SyncVideos(context.Background(), p, store, id.New()); err != nil || n != 2 {
		t.Fatalf("second run n=%d err=%v", n, err)
	}
}
