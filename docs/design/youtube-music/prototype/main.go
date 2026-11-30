// Prototype of the YouTube Music module: search, albums, tracks into tagged Ogg Opus.
//
//	ytm search songs|albums <query>
//	ytm album <MPREb_…> <folder> [max tracks]
//	ytm playlist <PL…|OLAK5uy_…> [max tracks]
//	ytm account         (with YTM_COOKIES: is the session an account's?)
//	ytm formats <id>    (audio formats offered, chosen one, ad wait, read test)
//	ytm solve           (times the solver, cache ignored)
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ERROR:", err)
	os.Exit(1)
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func main() {
	cache := os.Getenv("YTM_CACHE")
	if cache == "" {
		cache = "."
	}
	c := NewClient(cache)
	c.Log = func(f string, a ...any) { fmt.Printf("  "+f+"\n", a...) }
	if path := os.Getenv("YTM_COOKIES"); path != "" {
		n, err := c.LoadCookies(path)
		if err != nil {
			fail(fmt.Errorf("cookies: %w", err))
		}
		fmt.Printf("%d cookies YouTube lus\n", n)
	}
	if os.Getenv("YTM_OAUTH") != "" && c.LoadOAuth(cache) {
		fmt.Println("connexion TV : jeton chargé")
	}
	if len(os.Args) < 2 {
		fail(fmt.Errorf("no command"))
	}
	switch os.Args[1] {
	case "search":
		t := time.Now()
		rs, err := c.Search(os.Args[3], os.Args[2])
		if err != nil {
			fail(err)
		}
		fmt.Printf("%d results in %v\n", len(rs), time.Since(t).Round(time.Millisecond))
		for i, r := range rs {
			if i == 8 {
				break
			}
			fmt.Println(" ", r.BrowseID, r.VideoID, strings.Join(r.Columns, " | "))
		}
	case "playlist":
		t := time.Now()
		max := 100000
		if len(os.Args) > 3 {
			max, _ = strconv.Atoi(os.Args[3])
		}
		title, tracks, err := c.PlaylistOf(os.Args[2], max)
		if err != nil {
			fail(err)
		}
		fmt.Printf("%q: %d tracks in %v\n", title, len(tracks), time.Since(t).Round(time.Millisecond))
		for i, tr := range tracks {
			if i >= 3 && i < len(tracks)-2 {
				continue
			}
			fmt.Printf("  %4d ", i+1)
			fmt.Printf("  %s | %s | %s | %s | %s\n", tr.VideoID, tr.Title, tr.Artist, tr.Album, tr.Duration)
		}
	case "tvrefresh":
		if err := TVRefresh(cache); err != nil {
			fail(err)
		}
	case "tvlogin":
		if err := TVLogin(cache); err != nil {
			fail(err)
		}
	case "account":
		in, err := c.SignedIn()
		if err != nil {
			fail(err)
		}
		fmt.Println("connecté à un compte :", in)
	case "formats":
		f, err := c.Audio(os.Args[2])
		if err != nil {
			fail(err)
		}
		for _, x := range c.formats {
			fmt.Println(" ", x)
		}
		fmt.Printf("choisi : itag %d, %d kb/s ; attente de publicité : %v\n", f.Itag, f.Bitrate/1000, c.lastWait)
		var buf countWriter
		if err := c.Read(f, &buf, 4<<20); err != nil {
			fail(err)
		}
		fmt.Printf("audio lu : %d octets sur %d\n", buf.n, f.Size)
	case "solve":
		// The whole player, then the cache, on one known n.
		if err := c.session("dQw4w9WgXcQ"); err != nil {
			fail(err)
		}
		os.Remove(filepath.Join(cache, "player-"+c.playerID+"-"+strconv.Itoa(len(c.player))+".js"))
		for i := range 2 {
			t := time.Now()
			a, err := c.solve("zhIRqk0Qpt5bng", "")
			if err != nil {
				fail(err)
			}
			fmt.Printf("run %d: %v, n -> %s\n", i+1, time.Since(t).Round(time.Millisecond), a["zhIRqk0Qpt5bng"])
		}
	case "album":
		t0 := time.Now()
		a, err := c.AlbumOf(os.Args[2])
		if err != nil {
			fail(err)
		}
		max := len(a.Tracks)
		if len(os.Args) > 4 {
			max, _ = strconv.Atoi(os.Args[4])
		}
		fmt.Printf("%s - %s (%s, %s): %d tracks, cover %v; read in %v\n", a.Artist, a.Title, a.Kind, a.Year, len(a.Tracks), a.Cover != "", time.Since(t0).Round(time.Millisecond))
		dir := filepath.Join(os.Args[3], clean(a.Artist), clean(a.Title))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fail(err)
		}
		if a.Cover != "" {
			if b, err := c.get(a.Cover, webUA); err == nil {
				os.WriteFile(filepath.Join(dir, "cover.jpg"), b, 0o644)
				fmt.Printf("  cover %d bytes\n", len(b))
			} else {
				fmt.Println("  cover:", err)
			}
		}
		var bytesTotal int64
		ok := 0
		for i, tr := range a.Tracks {
			if i == max {
				break
			}
			t := time.Now()
			f, err := c.Audio(tr.VideoID)
			if err != nil {
				fmt.Printf("%02d %s: %v\n", tr.Number, tr.Title, err)
				continue
			}
			api := time.Since(t)
			var buf bytes.Buffer
			if err := c.Read(f, &buf, 4<<20); err != nil {
				fmt.Printf("%02d %s: %v\n", tr.Number, tr.Title, err)
				continue
			}
			name := fmt.Sprintf("%02d - %s", tr.Number, clean(tr.Title))
			tags := map[string]string{"title": tr.Title, "artist": tr.Artist, "album": a.Title, "albumartist": a.Artist,
				"tracknumber": strconv.Itoa(tr.Number), "date": a.Year}
			var out bytes.Buffer
			ext := ".opus"
			if strings.HasPrefix(f.Mime, "audio/webm") {
				if err := WebmToOgg(&buf, &out, tags); err != nil {
					fmt.Printf("%02d %s: %v\n", tr.Number, tr.Title, err)
					continue
				}
			} else {
				out, ext = buf, ".m4a" // AAC: tags not written by the prototype
			}
			if err := os.WriteFile(filepath.Join(dir, name+ext), out.Bytes(), 0o644); err != nil {
				fail(err)
			}
			bytesTotal += f.Size
			ok++
			fmt.Printf("%02d %s: itag %d, %d kb/s, %d bytes; API+solve %v, total %v\n", tr.Number, tr.Title, f.Itag, f.Bitrate/1000, f.Size,
				api.Round(time.Millisecond), time.Since(t).Round(time.Millisecond))
		}
		fmt.Printf("%d of %d tracks, %d bytes, in %v\n", ok, min(max, len(a.Tracks)), bytesTotal, time.Since(t0).Round(time.Millisecond))
	default:
		fail(fmt.Errorf("unknown command %q", os.Args[1]))
	}
}

type countWriter struct{ n int64 }

func (w *countWriter) Write(p []byte) (int, error) { w.n += int64(len(p)); return len(p), nil }
