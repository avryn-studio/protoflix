package catalog

import "testing"

func TestShownArtworkPrefersTheLibraryUnlessChosen(t *testing.T) {
	art := []ArtworkRef{
		{Kind: "poster", Source: "provider:tmdb"},
		{Kind: "poster", Source: "local:src_x"},
		{Kind: "backdrop", Source: "provider:tmdb", Locked: true},
		{Kind: "backdrop", Source: "local:src_x"},
		{Kind: "logo", Source: "provider:tmdb"},
	}
	got := map[string]string{}
	for _, a := range shownArtwork(art) {
		if _, dup := got[a.Kind]; dup {
			t.Fatalf("two %s", a.Kind)
		}
		got[a.Kind] = a.Source
	}
	want := map[string]string{"poster": "local:src_x", "backdrop": "provider:tmdb", "logo": "provider:tmdb"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	if n := len(shownArtwork(art[:1])); n != 1 {
		t.Errorf("provider only: %d", n)
	}
}
