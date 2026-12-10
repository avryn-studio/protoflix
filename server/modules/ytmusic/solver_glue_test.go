package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestSolverRuns loads yt-dlp-ejs as solve does and hands it a script that is
// no YouTube player: the solver itself must answer (it finds no function), not
// QuickJS (a missing library, an entry point that moved between versions).
func TestSolverRuns(t *testing.T) {
	c := &Client{cache: t.TempDir(), playerID: "test", player: []byte("var notAPlayer = 1;")}
	_, err := c.solve(context.Background(), "abcdefgh", "")
	if err == nil {
		t.Fatal("a script without challenges was solved")
	}
	msg := err.Error()
	for _, bad := range []string{"Missing library", "not a function", "not defined", "ReferenceError", "TypeError"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("the solver did not load: %s", msg)
		}
	}
	t.Log(msg)
}

// TestSolverLive asks YouTube, without an account, for the sound of the video
// YTM_SOLVE_LIVE names, solves its challenges with today's player and reads
// only its first 4 KiB: a wrong answer is refused (403). Run it after each
// update of yt-dlp-ejs (« Suivre yt-dlp » in docs/design/youtube-music).
func TestSolverLive(t *testing.T) {
	id := os.Getenv("YTM_SOLVE_LIVE")
	if id == "" {
		t.Skip("YTM_SOLVE_LIVE not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := newClient(t.TempDir())
	serverNet(t, c)
	start := time.Now()
	a, err := c.audio(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("player %s, sts %d, itag %d, %d kb/s, solved in %v", c.playerID, c.sts, a.Itag, a.Bitrate/1000, time.Since(start).Round(time.Millisecond))
	if d := time.Until(a.NotBefore); d > 0 {
		time.Sleep(d + 500*time.Millisecond)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", a.URL, nil)
	req.Header.Set("Range", "bytes=0-4095")
	req.Header.Set("User-Agent", tvUA)
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusPartialContent || len(got) != 4096 {
		t.Fatalf("%s, %d bytes", res.Status, len(got))
	}
}

func TestSTSDigits(t *testing.T) {
	for in, want := range map[string]string{"signatureTimestamp:20794": "20794", "sts: 20260704,": "20260704", "sts:123": ""} {
		m := reSTS.FindStringSubmatch(in)
		if got := ""; m != nil {
			got = m[1]
			if got != want {
				t.Errorf("%q: %q, want %q", in, got, want)
			}
		} else if want != "" {
			t.Errorf("%q: nothing, want %q", in, want)
		}
	}
}
