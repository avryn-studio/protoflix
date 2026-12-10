package main

import (
	"os"
	"testing"

	"protoflix/server/internal/downloads/ytmusicwire"
)

// TestRadioLive asks YouTube Music for real radios, without an account:
// YTM_RADIO=1. Never in CI.
func TestRadioLive(t *testing.T) {
	if os.Getenv("YTM_RADIO") == "" {
		t.Skip("YTM_RADIO not set")
	}
	c := newClient(t.TempDir())
	serverNet(t, c)
	for _, in := range []ytmusicwire.RadioRequest{
		{Video: "fPKVETKHwGk"},
		{Artist: "Cozik", Title: "Bambins"},
		{Artist: "Georgio", Title: "Vendredi 13"},
		{Artist: "Personne Inconnue", Title: "Rien du tout zzz"},
	} {
		r, err := c.radioOf(t.Context(), in)
		if err != nil {
			t.Fatal(in, err)
		}
		t.Logf("%+v → video %q, %d songs", in, r.Video, len(r.Items))
		for i, it := range r.Items {
			if i < 6 {
				t.Logf("   %s — %s (%ds)", it.Title, it.Artist, it.Seconds)
			}
			if it.ID == r.Video {
				t.Errorf("the starting song is in its radio")
			}
		}
	}
}
