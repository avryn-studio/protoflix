package main

import (
	"context"
	"os"
	"strings"
	"testing"
)

// TestLyricsLive reads the lyrics of the video YTM_LYRICS_LIVE names,
// without an account.
func TestLyricsLive(t *testing.T) {
	vid := os.Getenv("YTM_LYRICS_LIVE")
	if vid == "" {
		t.Skip("YTM_LYRICS_LIVE not set")
	}
	c := newClient(t.TempDir())
	serverNet(t, c)
	l, err := c.lyrics(context.Background(), vid)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d lines, source %q, first %q", len(l.Lines), l.Source, l.Lines[0])
}

func TestLyricsOf(t *testing.T) {
	v := map[string]any{"contents": map[string]any{"musicDescriptionShelfRenderer": map[string]any{
		"description": map[string]any{"runs": []any{map[string]any{"text": "Un\r\nDeux\r\n\r\nTrois"}}},
		"footer":      map[string]any{"runs": []any{map[string]any{"text": "Source: LyricFind"}}},
	}}}
	l, err := lyricsOf(v)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(l.Lines, "|"); got != "Un|Deux||Trois" || l.Source != "LyricFind" {
		t.Fatalf("%q %q", got, l.Source)
	}
	if _, err := lyricsOf(map[string]any{}); err == nil {
		t.Fatal("no shelf, no lyrics")
	}
}
