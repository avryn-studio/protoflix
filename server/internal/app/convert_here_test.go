package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/sqlitedb"
)

// Conversion where it is received (ADR 0050): Alice's server does not convert
// for this link; Bruno's player cannot read the film as it is. Bruno's server
// reads the original from Alice's, as a Direct Play session there, and
// converts it itself: the player gets its playlist, a seek restarts it on
// Bruno's server, and the end of the session ends Alice's. With the offer
// turned off, Bruno's server is refused as before.
func TestReceiverConverts(t *testing.T) {
	if testing.Short() {
		t.Skip("two whole servers")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("no ffprobe")
	}
	a := startLinkedServer(t, "alice")
	b := startLinkedServer(t, "bruno")

	films := filepath.Join(t.TempDir(), "films")
	film := filepath.Join(films, "Le Film Lourd (2022)", "Le Film Lourd (2022).mkv")
	makeClip(t, ffmpeg, film, 8)
	var lib struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/libraries", map[string]any{"name": "Films", "kind": "movies", "paths": []string{films}}, 201), &lib)
	waitFor(t, "the film of A identified", 60*time.Second, func() bool {
		var page itemsPage
		a.get("/api/v1/items?limit=5", &page)
		return len(page.Items) == 1
	})

	blink, alink := linkServers(t, a, b)
	// Alice shares to play, and converts nothing for this link.
	a.do("PATCH", "/api/v1/federation/links/"+alink, map[string]any{"transcode_allowed": false}, 200)
	a.do("PUT", "/api/v1/federation/links/"+alink+"/grants", []map[string]string{{"scope": "library", "target_id": lib.ID, "level": "play"}}, 200)
	var bpage itemsPage
	waitFor(t, "B to list the film", 30*time.Second, func() bool {
		b.do("POST", "/api/v1/federation/links/"+blink+"/sync", nil, 0)
		b.get("/api/v1/items?kind=movie", &bpage)
		return len(bpage.Items) == 1
	})
	item := bpage.Items[0].ID

	// An original heavier than what B can take from A in time: not offered,
	// and A, which converts nothing for this link, refuses as before.
	defer func(v int64) { federation.SourceUnmeasured = v }(federation.SourceUnmeasured)
	federation.SourceUnmeasured = 100_000
	b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": item, "capabilities": map[string]any{"profile": "test",
		"containers": []string{"mp4"}, "protocols": []string{"hls"}, "video": []map[string]any{{"codec": "h264", "max_width": 160, "max_height": 120}},
		"audio": []map[string]any{{"codec": "aac", "max_channels": 2}}}}, 409)
	federation.SourceUnmeasured = 20_000_000

	// A player whose screen is smaller than the film: the picture must be converted.
	caps := map[string]any{"profile": "test", "containers": []string{"mp4"}, "protocols": []string{"hls"},
		"video": []map[string]any{{"codec": "h264", "max_width": 160, "max_height": 120}},
		"audio": []map[string]any{{"codec": "aac", "max_channels": 2}}}
	var sess struct {
		ID       string `json:"id"`
		Mode     string `json:"mode"`
		Delivery struct {
			URL string `json:"url"`
		} `json:"delivery"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": item, "capabilities": caps}, 201), &sess)
	if sess.Mode != "transcode" || !strings.Contains(sess.Delivery.URL, "/hls/") {
		t.Fatalf("session on B: %+v", sess)
	}
	segment := func(what string) {
		t.Helper()
		var playlist []byte
		waitFor(t, what, 60*time.Second, func() bool {
			resp, err := http.Get(b.base + sess.Delivery.URL)
			if err != nil {
				return false
			}
			playlist, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			return resp.StatusCode == 200 && strings.Contains(string(playlist), "#EXTINF")
		})
		seg := ""
		for _, line := range strings.Split(string(playlist), "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				seg = strings.TrimSpace(line)
				break
			}
		}
		resp, err := http.Get(b.base + sess.Delivery.URL[:strings.LastIndex(sess.Delivery.URL, "/")+1] + seg)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || len(body) < 1000 {
			t.Fatalf("%s: segment %s: %d, %d bytes", what, seg, resp.StatusCode, len(body))
		}
	}
	segment("the playlist made on B")

	// Over there, a session that sends the file as it is.
	adb := openDB(t, a.dir)
	var mode string
	if err := adb.QueryRowContext(context.Background(), `SELECT mode FROM playback_sessions WHERE ended_at IS NULL`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "direct_play" {
		t.Fatalf("A's session: %s, want direct_play", mode)
	}

	// A seek restarts the conversion on B, still reading from A.
	_ = json.Unmarshal(b.do("PATCH", "/api/v1/playback/sessions/"+sess.ID, map[string]any{"position_ms": 4000}, 200), &sess)
	segment("the playlist after a seek")

	// The end of the session ends A's.
	b.do("DELETE", "/api/v1/playback/sessions/"+sess.ID, nil, 0)
	waitFor(t, "A's session to end", 20*time.Second, func() bool {
		var open int
		_ = adb.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM playback_sessions WHERE ended_at IS NULL`).Scan(&open)
		return open == 0
	})
}

func openDB(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqlitedb.DriverName, sqlitedb.DSN(filepath.Join(dir, "protoflix.db"), false, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// linkServers: a invites, b accepts; the link's id on each side.
func linkServers(t *testing.T, a, b *e2eServer) (blink, alink string) {
	t.Helper()
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno"}, 201), &inv)
	var bl struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201), &bl)
	var al []struct {
		ID string `json:"id"`
	}
	a.get("/api/v1/federation/links", &al)
	if len(al) != 1 {
		t.Fatalf("A has %d links", len(al))
	}
	return bl.ID, al[0].ID
}
