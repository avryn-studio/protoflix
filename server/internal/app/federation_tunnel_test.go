package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/transcoding"

	_ "modernc.org/sqlite"
)

// A server nobody can reach (a box without an open port) still shares: it
// opens connections itself to the server it is linked to, which sends its
// requests through them (ADR 0050, the reverse connection).
func TestReverseConnection(t *testing.T) {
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
	a := startLinkedServer(t, "alice") // behind its box
	b := startLinkedServer(t, "bruno") // reachable

	films := filepath.Join(t.TempDir(), "films")
	clip := filepath.Join(films, "Le Film Lointain (2022)", "Le Film Lointain (2022).mp4")
	makeClip(t, ffmpeg, clip, 3, "-b:v", "3M", "-minrate", "3M", "-maxrate", "3M", "-bufsize", "3M", "-x264-params", "nal-hrd=cbr")
	var lib struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/libraries", map[string]any{"name": "Films", "kind": "movies", "paths": []string{films}}, 201), &lib)
	waitFor(t, "the film of A identified", 60*time.Second, func() bool {
		var page itemsPage
		a.get("/api/v1/items?limit=5", &page)
		return len(page.Items) == 1
	})
	bfilms := filepath.Join(t.TempDir(), "bfilms")
	_ = os.MkdirAll(bfilms, 0o755)
	var blib struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/libraries", map[string]any{"name": "Films de Bruno", "kind": "movies", "paths": []string{bfilms}}, 201), &blib)

	// Alice cannot be reached: Bruno invites, Alice accepts.
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Alice"}, 201), &inv)
	var alink struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201), &alink)
	var blinks []struct {
		ID string `json:"id"`
	}
	b.get("/api/v1/federation/links", &blinks)
	if len(blinks) != 1 {
		t.Fatalf("B has %d links", len(blinks))
	}
	blink := blinks[0].ID
	// What Alice's server gave as its address leads nowhere from Bruno's.
	db, err := sql.Open(sqlitedb.DriverName, sqlitedb.DSN(filepath.Join(b.dir, "protoflix.db"), false, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), `UPDATE federation_links SET peer_addresses = '["http://127.0.0.1:9"]'`); err != nil {
		t.Fatal(err)
	}

	// Alice's film has a chapter and an opening to skip: they come along.
	adb, err := sql.Open(sqlitedb.DriverName, sqlitedb.DSN(filepath.Join(a.dir, "protoflix.db"), false, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer adb.Close()
	// Once its analysis is written: it replaces the file's chapters (none in the clip).
	waitFor(t, "the film of A analysed", 60*time.Second, func() bool {
		var n int
		return adb.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM media_analyses`).Scan(&n) == nil && n == 1
	})
	for _, q := range []string{
		`DELETE FROM media_chapters`,
		`INSERT INTO media_chapters (file_id, position, start_ms, end_ms, title) SELECT id, 0, 0, 3000, 'Début' FROM media_files`,
		`INSERT INTO media_markers (file_id, kind, start_ms, end_ms) SELECT id, 'intro', 500, 1500 FROM media_files`,
	} {
		if _, err := adb.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}

	// And its seek bar images, made over there.
	var fb []byte
	var fsize, fmtime int64
	if err := adb.QueryRowContext(context.Background(), `SELECT id, size_bytes, mtime FROM media_files`).Scan(&fb, &fsize, &fmtime); err != nil {
		t.Fatal(err)
	}
	afile, _ := id.FromBytes(fb)
	pdir := filepath.Join(a.dir, "cache", "previews", transcoding.PreviewKey(afile, fsize, fmtime))
	sheet := append([]byte{0xff, 0xd8, 0xff}, bytes.Repeat([]byte("sheet"), 200)...)
	if err := os.MkdirAll(pdir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(pdir, "manifest.json"), []byte(`{"interval_ms":10000,"tile_width":320,"tile_height":180,"columns":10,"rows":10,"frames":1,"sheets":1}`), 0o600)
	_ = os.WriteFile(filepath.Join(pdir, "sheet001.jpg"), sheet, 0o600)

	// Alice shares; Bruno's server reads it through the connections Alice's opened.
	a.do("PUT", "/api/v1/federation/links/"+alink.ID+"/grants", []map[string]string{{"scope": "library", "target_id": lib.ID, "level": "copy"}}, 200)
	var recv []struct {
		LibraryID string `json:"library_id"`
		ItemCount int    `json:"item_count"`
	}
	waitFor(t, "B to read A's shares through the tunnel", 30*time.Second, func() bool {
		b.do("POST", "/api/v1/federation/links/"+blink+"/sync", nil, 0)
		b.get("/api/v1/federation/links/"+blink+"/received", &recv)
		return len(recv) == 1 && recv[0].ItemCount == 1
	})
	// Each page says how: Bruno's server reached Alice's through her
	// connections; Alice's keeps them open at Bruno's.
	var route struct {
		Route struct {
			Via  string `json:"via"`
			Back bool   `json:"back"`
		} `json:"route"`
	}
	b.get("/api/v1/federation/links/"+blink, &route)
	if route.Route.Via != "reverse" {
		t.Fatalf("B reached A by %q", route.Route.Via)
	}
	a.get("/api/v1/federation/links/"+alink.ID, &route)
	if !route.Route.Back {
		t.Fatal("A keeps no connection open at B")
	}
	// Listed once its file is analysed over there (a title comes before it).
	var page itemsPage
	waitFor(t, "B to list the film", 30*time.Second, func() bool {
		b.do("POST", "/api/v1/federation/links/"+blink+"/sync", nil, 0)
		b.get("/api/v1/items?library_id="+recv[0].LibraryID, &page)
		return len(page.Items) == 1
	})
	item := page.Items[0].ID
	var det struct {
		Editions []struct {
			Versions []struct {
				Chapters []struct {
					Title string `json:"title"`
				} `json:"chapters"`
				Markers []struct {
					Kind string `json:"kind"`
				} `json:"markers"`
				Previews *struct {
					Sheets []string `json:"sheets"`
				} `json:"previews"`
			} `json:"versions"`
		} `json:"editions"`
	}
	b.get("/api/v1/items/"+item, &det)
	if len(det.Editions) == 0 || len(det.Editions[0].Versions) == 0 {
		t.Fatal("no version at B")
	}
	if p := det.Editions[0].Versions[0].Previews; p == nil || len(p.Sheets) != 1 {
		t.Fatalf("no seek bar images at B: %+v", p)
	} else {
		got := b.do("GET", p.Sheets[0], nil, 200)
		if !bytes.Equal(got, sheet) {
			t.Fatalf("sheet through the link: %d bytes", len(got))
		}
	}
	if v := det.Editions[0].Versions[0]; len(v.Chapters) != 1 || v.Chapters[0].Title != "Début" || len(v.Markers) != 1 || v.Markers[0].Kind != "intro" {
		t.Fatalf("chapters and markers at B: %+v", v)
	}
	// Bruno's administrator cannot delete it: it is Alice's.
	del, _ := http.NewRequest("DELETE", b.base+"/api/v1/admin/items/"+item, nil)
	del.Header.Set("Authorization", "Bearer "+b.token)
	del.Header.Set("X-Confirm-Delete", "item")
	dr, err := http.DefaultClient.Do(del)
	if err != nil {
		t.Fatal(err)
	}
	dbody, _ := io.ReadAll(dr.Body)
	dr.Body.Close()
	if dr.StatusCode != 409 || !strings.Contains(string(dbody), "shared_by_link") {
		t.Fatalf("delete of a shared film: %d %s", dr.StatusCode, dbody)
	}
	// Nor keep a subtitle for it here: its tracks are Alice's.
	sub, _ := http.NewRequest("DELETE", b.base+"/api/v1/items/"+item+"/subtitles/s900001", nil)
	sub.Header.Set("Authorization", "Bearer "+b.token)
	sr, err := http.DefaultClient.Do(sub)
	if err != nil {
		t.Fatal(err)
	}
	sbody, _ := io.ReadAll(sr.Body)
	sr.Body.Close()
	if sr.StatusCode != 409 || !strings.Contains(string(sbody), "shared_by_link") {
		t.Fatalf("subtitle of a shared film: %d %s", sr.StatusCode, sbody)
	}

	// Alice caps what Bruno's server may draw: it still plays, paced.
	var capped struct {
		MaxMbps int `json:"max_mbps"`
	}
	_ = json.Unmarshal(a.do("PATCH", "/api/v1/federation/links/"+alink.ID, map[string]any{"max_mbps": 200}, 200), &capped)
	if capped.MaxMbps != 200 {
		t.Fatalf("max_mbps %d", capped.MaxMbps)
	}

	// It plays, through the tunnel.
	caps := map[string]any{"profile": "test", "containers": []string{"mp4"},
		"video": []map[string]any{{"codec": "h264", "max_width": 1920, "max_height": 1080}},
		"audio": []map[string]any{{"codec": "aac", "max_channels": 2}}}
	var sess struct {
		ID       string `json:"id"`
		Delivery struct {
			URL string `json:"url"`
		} `json:"delivery"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": item, "capabilities": caps}, 201), &sess)
	resp, err := http.Get(b.base + sess.Delivery.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	want, _ := os.ReadFile(clip)
	if resp.StatusCode != 200 || !bytes.Equal(got, want) {
		t.Fatalf("file through the tunnel: %d, %d bytes, want %d", resp.StatusCode, len(got), len(want))
	}
	b.do("DELETE", "/api/v1/playback/sessions/"+sess.ID, nil, 0)

	// Bruno keeps it on his phone: Alice allows copying it; the file comes
	// from her server, through his.
	var kept struct {
		ID    string `json:"id"`
		State string `json:"state"`
		Mode  string `json:"mode"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/me/offline", map[string]any{"item_id": item, "quality": "original", "capabilities": caps}, 0), &kept)
	if kept.State != "ready" || kept.Mode != "original" {
		t.Fatalf("kept on the phone: %+v", kept)
	}
	if got := b.do("GET", "/api/v1/me/offline/"+kept.ID+"/file", nil, 200); !bytes.Equal(got, want) {
		t.Fatalf("the phone's copy: %d bytes, want %d", len(got), len(want))
	}
	// His phone's download manager gets an address of this file alone, never his session.
	var pass struct{ URL string }
	_ = json.Unmarshal(b.do("POST", "/api/v1/me/offline/"+kept.ID+"/ticket", nil, 201), &pass)
	open := func(path string) (int, []byte) {
		t.Helper()
		resp, err := http.Get(b.base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, got
	}
	if code, got := open(pass.URL); code != 200 || !bytes.Equal(got, want) {
		t.Fatalf("the ticket: %d, %d bytes, want %d", code, len(got), len(want))
	}
	if code, _ := open(strings.Replace(pass.URL, kept.ID, item, 1)); code != 401 {
		t.Fatalf("the ticket opens another file: %d", code)
	}
	b.do("DELETE", "/api/v1/me/offline/"+kept.ID, nil, 0)
	if code, _ := open(pass.URL); code != 404 {
		t.Fatalf("the ticket of a removed copy: %d", code)
	}

	// And it is copied, through the tunnel.
	b.do("POST", "/api/v1/federation/copies", map[string]any{"item_id": item, "library_id": blib.ID}, 202)
	waitFor(t, "the copy through the tunnel", 30*time.Second, func() bool {
		var copies []struct {
			State string `json:"state"`
			Error string `json:"error"`
		}
		b.get("/api/v1/federation/copies", &copies)
		if len(copies) > 0 && copies[0].State == "failed" {
			t.Fatalf("copy failed: %s", copies[0].Error)
		}
		return len(copies) > 0 && copies[0].State == "done"
	})
	copied, err := os.ReadFile(filepath.Join(bfilms, "Le Film Lointain (2022)", "Le Film Lointain (2022).mp4"))
	if err != nil || !bytes.Equal(copied, want) {
		t.Fatalf("copied file: %v", err)
	}

	// Bruno now has the film himself: it shows once, his own, and its page
	// says Alice has it too.
	var all itemsPage
	waitFor(t, "the copy in Bruno's library, alone in the list", 60*time.Second, func() bool {
		b.get("/api/v1/items?kind=movie&limit=50", &all)
		return len(all.Items) == 1 && all.Items[0].ID != item
	})
	var own struct {
		Also []struct {
			ID     string `json:"id"`
			Origin *struct {
				PeerName string `json:"peer_name"`
			} `json:"origin"`
		} `json:"also"`
	}
	b.get("/api/v1/items/"+all.Items[0].ID, &own)
	if len(own.Also) != 1 || own.Also[0].ID != item || own.Also[0].Origin == nil || own.Also[0].Origin.PeerName == "" {
		t.Fatalf("also: %+v", own.Also)
	}
	// Bruno's server once believed the link undone over there (a backup
	// since restored there): « Refresh » asks again, and the link is back.
	if _, err := db.ExecContext(context.Background(), `UPDATE federation_links SET state = 'revoked_by_peer'`); err != nil {
		t.Fatal(err)
	}
	b.do("POST", "/api/v1/federation/links/"+blink+"/sync", nil, 200)
	var back struct {
		State string `json:"state"`
	}
	b.get("/api/v1/federation/links/"+blink, &back)
	if back.State != "active" {
		t.Fatalf("link not revived: %s", back.State)
	}

	// Alice caps the link at 1 Mbit/s: the film, about 3, is converted over
	// there rather than sent as it is.
	a.do("PATCH", "/api/v1/federation/links/"+alink.ID, map[string]any{"max_mbps": 1}, 200)
	cappedPlay := b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": item, "capabilities": caps}, 201)
	if !bytes.Contains(cappedPlay, []byte(`"transcode"`)) {
		t.Fatalf("a file above the cap is not converted: %s", cappedPlay)
	}
	var cs struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(cappedPlay, &cs)
	b.do("DELETE", "/api/v1/playback/sessions/"+cs.ID, nil, 0)

	// The list of the link still shows all it brings.
	b.get("/api/v1/items?origin=shared&limit=50", &all)
	var linkList itemsPage
	b.get("/api/v1/items?origin="+blink+"&limit=50", &linkList)
	if len(all.Items) != 0 || len(linkList.Items) != 1 {
		t.Fatalf("shared row %d, link list %d", len(all.Items), len(linkList.Items))
	}
	if !strings.HasPrefix(inv.Code, "pfl1.") {
		t.Fatal(inv.Code)
	}

	// Bruno undoes the link. He cannot tell Alice's server, which only its
	// tunnel reaches (as one in Docker): it learns it from the tunnel itself.
	// The link made an hour ago: a younger one is not taken as undone when
	// the other server says it does not know it (it may not have it yet).
	if _, err := adb.ExecContext(context.Background(), `UPDATE federation_links SET created_at = created_at - 3600000`); err != nil {
		t.Fatal(err)
	}
	b.do("DELETE", "/api/v1/federation/links/"+blink, nil, 204)
	waitFor(t, "A to learn the link was undone", 30*time.Second, func() bool {
		var l struct {
			State string `json:"state"`
		}
		a.get("/api/v1/federation/links/"+alink.ID, &l)
		return l.State == "revoked_by_peer"
	})
}
