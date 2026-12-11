package migration

import (
	"maps"
	"testing"
)

// Provider IDs from the current agents' Guid list, else the legacy guid.
func TestPlexProviders(t *testing.T) {
	g := func(ids ...string) []struct {
		ID string `json:"id"`
	} {
		out := make([]struct {
			ID string `json:"id"`
		}, len(ids))
		for i, id := range ids {
			out[i].ID = id
		}
		return out
	}
	for _, c := range []struct {
		it   plexItem
		want map[string]string
	}{
		{plexItem{Type: "movie", GUID: "plex://movie/5d776825880197001ec967c6", GUIDs: g("imdb://tt0078748", "tmdb://348", "tvdb://16")},
			map[string]string{"imdb": "tt0078748", "tmdb": "348", "tvdb": "16"}},
		{plexItem{Type: "movie", GUID: "com.plexapp.agents.imdb://tt0113277?lang=en"}, map[string]string{"imdb": "tt0113277"}},
		{plexItem{Type: "movie", GUID: "com.plexapp.agents.themoviedb://949?lang=fr"}, map[string]string{"tmdb": "949"}},
		{plexItem{Type: "show", GUID: "com.plexapp.agents.thetvdb://334824?lang=fr"}, map[string]string{"tvdb": "334824"}},
		// An episode's legacy guid is its series': the series decides.
		{plexItem{Type: "episode", GUID: "com.plexapp.agents.thetvdb://334824/1/2?lang=fr"}, map[string]string{}},
		{plexItem{Type: "movie", GUID: "local://103"}, map[string]string{}},
		{plexItem{Type: "movie", GUID: "com.plexapp.agents.none://103?lang=fr"}, map[string]string{}},
	} {
		if got := plexProviders(c.it); !maps.Equal(got, c.want) {
			t.Errorf("%s %v: %v, want %v", c.it.GUID, c.it.GUIDs, got, c.want)
		}
	}
}

// The owner's state: a position started again after a viewing wins.
func TestPlexOwnerState(t *testing.T) {
	if _, ok := plexState(plexItem{RatingKey: "1"}); ok {
		t.Fatal("an untouched item has a state")
	}
	st, _ := plexState(plexItem{RatingKey: "1", ViewCount: 2, LastViewedAt: 1700000000})
	if !st.Played || st.PlayCount != 2 || st.LastPlayed.Unix() != 1700000000 {
		t.Fatalf("watched: %+v", st)
	}
	st, _ = plexState(plexItem{RatingKey: "1", ViewCount: 1, ViewOffset: 5000})
	if st.Played || st.PositionMs != 5000 {
		t.Fatalf("watched then started again: %+v", st)
	}
}
