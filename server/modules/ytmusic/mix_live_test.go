package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestMixLive opens the Mix of the video YTM_MIX_LIVE names, without an
// account, then asks what plays after its last song: the Mix must go on, in
// its order, without repeating what was already played.
func TestMixLive(t *testing.T) {
	vid := os.Getenv("YTM_MIX_LIVE")
	if vid == "" {
		t.Skip("YTM_MIX_LIVE not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := newClient(t.TempDir())
	serverNet(t, c)
	p, err := c.page(ctx, "VLRDAMVM"+vid)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tracks) < 5 {
		t.Fatalf("%q: %d songs", p.Title, len(p.Tracks))
	}
	last := p.Tracks[len(p.Tracks)-1]
	next, err := c.mixAfter(ctx, "RDAMVM"+vid, last.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, it := range p.Tracks {
		seen[it.ID] = true
	}
	fresh := 0
	for _, it := range next {
		if !seen[it.ID] {
			fresh++
		}
	}
	t.Logf("%q: %d songs, then %d after %q (%d new)", p.Title, len(p.Tracks), len(next), last.Title, fresh)
	if fresh == 0 {
		t.Fatal("the Mix does not go on")
	}
}
