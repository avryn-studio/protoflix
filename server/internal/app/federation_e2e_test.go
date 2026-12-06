package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/sqlitedb"
)

// Two servers linked by an invitation (ADR 0050): the one that receives sees
// and plays what is shared, copies a title allowed, and is refused a copy not
// allowed; undoing the link stops it all.

type e2eServer struct {
	t     *testing.T
	base  string
	token string
	dir   string
}

func (s *e2eServer) do(method, path string, body any, want int) []byte {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	} else {
		req.Header.Set("Origin", s.base)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if want != 0 && resp.StatusCode != want {
		s.t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, out)
	}
	return out
}

func (s *e2eServer) get(path string, v any) {
	s.t.Helper()
	if err := json.Unmarshal(s.do("GET", path, nil, 200), v); err != nil {
		s.t.Fatalf("GET %s: %v", path, err)
	}
}

func waitFor(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func startLinkedServer(t *testing.T, name string) *e2eServer {
	t.Helper()
	cfg := testConfig(t)
	cfg.SetupToken = "setup-" + name
	cfg.FederationLoopback = true // both servers on this machine
	base, stop := startRun(t, cfg)
	t.Cleanup(func() { _ = stop() })
	s := &e2eServer{t: t, base: base, dir: cfg.DataDir}
	var g struct {
		Token string `json:"token"`
	}
	b := s.do("POST", "/api/v1/setup", map[string]any{"email": name + "@example.test", "password": "correct horse battery " + name,
		"display_name": strings.ToUpper(name[:1]) + name[1:], "setup_token": cfg.SetupToken, "session_mode": "token",
		"device": map[string]string{"name": "test", "client": "protoflix-web"}}, 201)
	_ = json.Unmarshal(b, &g)
	s.token = g.Token
	return s
}

func makeClip(t *testing.T, ffmpeg, path string, seconds int, video ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", fmt.Sprintf("testsrc=size=320x240:rate=24:duration=%d", seconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:duration=%d", seconds), "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p"}
	args = append(append(args, video...), "-c:a", "aac", "-shortest", "-threads", "2", path)
	out, err := exec.Command(ffmpeg, args...).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg cannot make a clip: %v %s", err, out)
	}
	// Settled: the scanner waits for files written a while ago.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

type itemsPage struct {
	Items []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"items"`
}

func TestLinkedServersShareSeePlayAndCopy(t *testing.T) {
	if testing.Short() {
		t.Skip("two whole servers")
	}
	// One work a page: the catalogue comes in pages, as a large one does.
	defer func(n int) { federation.CatalogPage = n }(federation.CatalogPage)
	federation.CatalogPage = 1
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("no ffprobe")
	}
	a := startLinkedServer(t, "alice")
	b := startLinkedServer(t, "bruno")

	// Alice's films: one she lets be copied, one only played.
	films := filepath.Join(t.TempDir(), "films")
	allowed := filepath.Join(films, "Le Film Permis (2020)", "Le Film Permis (2020).mp4")
	refused := filepath.Join(films, "Le Film Refuse (2021)", "Le Film Refuse (2021).mp4")
	makeClip(t, ffmpeg, allowed, 3)
	makeClip(t, ffmpeg, refused, 2)
	var lib struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/libraries", map[string]any{"name": "Films", "kind": "movies", "paths": []string{films}}, 201), &lib)
	byTitle := map[string]string{}
	waitFor(t, "the films of A identified", 60*time.Second, func() bool {
		var page itemsPage
		a.get("/api/v1/items?limit=50", &page)
		for _, it := range page.Items {
			byTitle[it.Title] = it.ID
		}
		return len(page.Items) == 2
	})
	permis := ""
	for title, id := range byTitle {
		if strings.Contains(title, "Permis") {
			permis = id
		}
	}
	// And a library on B to copy into.
	bfilms := filepath.Join(t.TempDir(), "bfilms")
	_ = os.MkdirAll(bfilms, 0o755)
	var blib struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/libraries", map[string]any{"name": "Films de Bruno", "kind": "movies", "paths": []string{bfilms}}, 201), &blib)

	// No link by default.
	var links []map[string]any
	b.get("/api/v1/federation/links", &links)
	if len(links) != 0 {
		t.Fatalf("links before any invitation: %v", links)
	}

	// Alice invites, Bruno accepts.
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno"}, 201), &inv)
	if !strings.HasPrefix(inv.Code, "pfl1.") {
		t.Fatalf("code = %q", inv.Code)
	}
	var blink struct {
		ID       string `json:"id"`
		PeerName string `json:"peer_name"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201), &blink)
	// The code served once.
	b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 409)
	var alinks []struct {
		ID string `json:"id"`
	}
	a.get("/api/v1/federation/links", &alinks)
	if len(alinks) != 1 {
		t.Fatalf("A has %d links", len(alinks))
	}
	alink := alinks[0].ID

	// An address of Alice's server now leads to something else, which says
	// « peer unknown » without her signature: Bruno's server does not believe
	// it, goes on to her real address, and keeps the link.
	var lied atomic.Int32
	liar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		lied.Add(1)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"peer_unknown","title":"no such link"}`))
	}))
	defer liar.Close()
	bdb, err := sql.Open(sqlitedb.DriverName, sqlitedb.DSN(filepath.Join(b.dir, "protoflix.db"), false, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer bdb.Close()
	var addrs string
	if err := bdb.QueryRowContext(context.Background(), `SELECT peer_addresses FROM federation_links`).Scan(&addrs); err != nil {
		t.Fatal(err)
	}
	var list []string
	_ = json.Unmarshal([]byte(addrs), &list)
	nl, _ := json.Marshal(append([]string{liar.URL}, list...))
	if _, err := bdb.ExecContext(context.Background(), `UPDATE federation_links SET peer_addresses = ?`, string(nl)); err != nil {
		t.Fatal(err)
	}

	// Nothing is shared yet.
	b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 200)
	var recv []struct {
		LibraryID string `json:"library_id"`
		ItemCount int    `json:"item_count"`
		Level     string `json:"level"`
	}
	b.get("/api/v1/federation/links/"+blink.ID+"/received", &recv)
	if len(recv) != 0 {
		t.Fatalf("received before any share: %+v", recv)
	}

	// Alice renames her server: Bruno's link says so at the next read (V1 review, 1.11).
	a.do("PUT", "/api/v1/admin/server/name", map[string]string{"name": "Chez Alice"}, 200)
	b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 200)
	var renamed struct {
		PeerName string `json:"peer_name"`
	}
	b.get("/api/v1/federation/links/"+blink.ID, &renamed)
	if renamed.PeerName != "Chez Alice" {
		t.Fatalf("after the rename: %q (was %q)", renamed.PeerName, blink.PeerName)
	}

	// Alice shares her library to play, and one film to copy.
	a.do("PUT", "/api/v1/federation/links/"+alink+"/grants", []map[string]string{
		{"scope": "library", "target_id": lib.ID, "level": "play"},
		{"scope": "item", "target_id": permis, "level": "copy"},
	}, 200)
	waitFor(t, "B to read the shares", 20*time.Second, func() bool {
		b.get("/api/v1/federation/links/"+blink.ID+"/received", &recv)
		return len(recv) == 1 && recv[0].ItemCount == 2
	})
	// Shown at the best level of its titles: one of them may be copied.
	if recv[0].Level != "copy" {
		t.Errorf("received library at %q, one of its films copyable", recv[0].Level)
	}
	// B sees them among its own titles, and finds them.
	// Listed once their files are analysed over there (a title comes first).
	var bpage itemsPage
	waitFor(t, "B to list both films", 30*time.Second, func() bool {
		b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 0)
		b.get("/api/v1/items?library_id="+recv[0].LibraryID, &bpage)
		return len(bpage.Items) == 2
	})
	var bPermis, bRefuse string
	for _, it := range bpage.Items {
		if strings.Contains(it.Title, "Permis") {
			bPermis = it.ID
		} else {
			bRefuse = it.ID
		}
	}
	var src struct {
		Linked  bool `json:"linked"`
		CanCopy bool `json:"can_copy"`
	}
	b.get("/api/v1/federation/items/"+bPermis, &src)
	if !src.Linked || !src.CanCopy {
		t.Fatalf("source of the allowed film: %+v", src)
	}
	b.get("/api/v1/federation/items/"+bRefuse, &src)
	if !src.Linked || src.CanCopy {
		t.Fatalf("source of the refused film: %+v", src)
	}
	// Each card says where it comes from; lists keep or leave out what a link brought.
	var withOrigin struct {
		Items []struct {
			ID     string `json:"id"`
			Origin *struct {
				LinkID   string `json:"link_id"`
				PeerName string `json:"peer_name"`
			} `json:"origin"`
		} `json:"items"`
	}
	b.get("/api/v1/items?kind=movie", &withOrigin)
	if len(withOrigin.Items) != 2 || withOrigin.Items[0].Origin == nil || withOrigin.Items[0].Origin.LinkID != blink.ID {
		t.Fatalf("received films without their origin: %+v", withOrigin.Items)
	}
	b.get("/api/v1/items?kind=movie&origin=mine", &bpage)
	if len(bpage.Items) != 0 {
		t.Fatalf("origin=mine lists %d received films", len(bpage.Items))
	}
	b.get("/api/v1/items?kind=movie&origin="+blink.ID, &bpage)
	if len(bpage.Items) != 2 {
		t.Fatalf("origin=<link> lists %d films", len(bpage.Items))
	}
	// Reading the shares again when nothing changed sends nothing, and keeps them.
	b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 200)
	b.get("/api/v1/federation/links/"+blink.ID+"/received", &recv)
	if len(recv) != 1 || recv[0].ItemCount != 2 {
		t.Fatalf("after an unchanged read: %+v", recv)
	}
	// Both servers say how they are reached: here, only on this machine.
	var info struct {
		Reach struct {
			From string `json:"from"`
		} `json:"reach"`
	}
	a.get("/api/v1/federation", &info)
	if info.Reach.From != "local" {
		t.Fatalf("reach of a server on 127.0.0.1: %q", info.Reach.From)
	}
	var household []struct {
		DisplayName string `json:"display_name"`
	}
	b.get("/api/v1/federation/household", &household)
	if len(household) != 1 || household[0].DisplayName != "Bruno" {
		t.Fatalf("household: %+v", household)
	}

	// Bruno's server has its own libraries apart: the received one is not listed there.
	var blibs []struct {
		ID string `json:"id"`
	}
	b.get("/api/v1/libraries", &blibs)
	if len(blibs) != 1 {
		t.Fatalf("B lists %d libraries, want its own only", len(blibs))
	}

	// B plays a received film: the file comes from A, through B.
	caps := map[string]any{"profile": "test", "containers": []string{"mp4", "mov"},
		"video": []map[string]any{{"codec": "h264", "max_width": 1920, "max_height": 1080}},
		"audio": []map[string]any{{"codec": "aac", "max_channels": 2}}}
	var sess struct {
		ID       string `json:"id"`
		Mode     string `json:"mode"`
		Delivery struct {
			URL string `json:"url"`
		} `json:"delivery"`
	}
	// Only to play: not kept on a phone either (a file on a phone is a copy).
	if got := b.do("POST", "/api/v1/me/offline", map[string]any{"item_id": bRefuse, "quality": "original", "capabilities": caps}, 403); !bytes.Contains(got, []byte("federation_copy_denied")) {
		t.Fatalf("kept on a phone while only to play: %s", got)
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": bRefuse, "capabilities": caps}, 201), &sess)
	if sess.Mode != "direct_play" || sess.Delivery.URL == "" {
		t.Fatalf("session on B: %+v", sess)
	}
	req, _ := http.NewRequest("GET", b.base+sess.Delivery.URL, nil)
	req.Header.Set("Range", "bytes=100-")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	want, _ := os.ReadFile(refused)
	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(got, want[100:]) {
		t.Fatalf("relayed file: %d, %d bytes, want 206 and %d", resp.StatusCode, len(got), len(want)-100)
	}
	b.do("PUT", "/api/v1/playback/sessions/"+sess.ID+"/progress", map[string]any{"position_ms": 1000, "state": "playing", "seq": 1,
		"client_event_at": time.Now().UTC().Format(time.RFC3339Nano)}, 0)
	b.do("DELETE", "/api/v1/playback/sessions/"+sess.ID, nil, 0)

	// A device that cannot take the file as it is: A converts, B relays the playlist and its segments.
	hlsCaps := map[string]any{"profile": "test", "containers": []string{"webm"}, "protocols": []string{"hls"},
		"video": []map[string]any{{"codec": "h264", "max_width": 1920, "max_height": 1080}},
		"audio": []map[string]any{{"codec": "aac", "max_channels": 2}}}
	_ = json.Unmarshal(b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": bRefuse, "capabilities": hlsCaps}, 201), &sess)
	if sess.Mode == "direct_play" || !strings.Contains(sess.Delivery.URL, "/hls/") {
		t.Fatalf("converted session on B: %+v", sess)
	}
	var playlist []byte
	waitFor(t, "the relayed playlist", 30*time.Second, func() bool {
		resp, err := http.Get(b.base + sess.Delivery.URL)
		if err != nil {
			return false
		}
		playlist, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode == 200 && bytes.Contains(playlist, []byte("#EXTINF"))
	})
	seg := ""
	for _, line := range strings.Split(string(playlist), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			seg = strings.TrimSpace(line)
			break
		}
	}
	segURL := sess.Delivery.URL[:strings.LastIndex(sess.Delivery.URL, "/")+1] + seg
	resp, err = http.Get(b.base + segURL)
	if err != nil {
		t.Fatal(err)
	}
	segment, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(segment) < 1000 {
		t.Fatalf("relayed segment %s: %d, %d bytes", seg, resp.StatusCode, len(segment))
	}
	b.do("DELETE", "/api/v1/playback/sessions/"+sess.ID, nil, 0)

	// A copy refused by A.
	body := b.do("POST", "/api/v1/federation/copies", map[string]any{"item_id": bRefuse, "library_id": blib.ID}, 403)
	if !strings.Contains(string(body), "federation_copy_denied") {
		t.Fatalf("refused copy: %s", body)
	}
	// Bruno starts the film he is about to copy: the copy goes on from there.
	var started struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": bPermis, "capabilities": caps}, 201), &started)
	b.do("PUT", "/api/v1/playback/sessions/"+started.ID+"/progress", map[string]any{"position_ms": 1500, "state": "paused", "seq": 1,
		"client_event_at": time.Now().UTC().Format(time.RFC3339Nano)}, 0)
	b.do("DELETE", "/api/v1/playback/sessions/"+started.ID, nil, 0)

	// A copy allowed: the file arrives whole in B's library.
	b.do("POST", "/api/v1/federation/copies", map[string]any{"item_id": bPermis, "library_id": blib.ID}, 202)
	var copies []struct {
		State string `json:"state"`
		Error string `json:"error"`
	}
	waitFor(t, "the copy", 30*time.Second, func() bool {
		b.get("/api/v1/federation/links/"+blink.ID+"/copies", &copies)
		for _, c := range copies {
			if c.State == "failed" {
				t.Fatalf("copy failed: %s", c.Error)
			}
			if c.State == "done" {
				return true
			}
		}
		return false
	})
	copied, err := os.ReadFile(filepath.Join(bfilms, "Le Film Permis (2020)", "Le Film Permis (2020).mp4"))
	original, _ := os.ReadFile(allowed)
	if err != nil || !bytes.Equal(copied, original) {
		t.Fatalf("copied file: %v, %d bytes, want %d", err, len(copied), len(original))
	}
	// Once scanned, the copy is where Bruno was in the received film.
	waitFor(t, "the copy to go on where Bruno was", 60*time.Second, func() bool {
		var own struct {
			Items []struct {
				Progress *struct {
					PositionMs int64 `json:"position_ms"`
				} `json:"progress"`
			} `json:"items"`
		}
		b.get("/api/v1/items?library_id="+blib.ID+"&limit=5", &own)
		return len(own.Items) == 1 && own.Items[0].Progress != nil && own.Items[0].Progress.PositionMs == 1500
	})
	// The copies are in Bruno's downloads, and he is told the copy arrived.
	var mine []struct {
		State string `json:"state"`
	}
	b.get("/api/v1/federation/copies", &mine)
	if len(mine) != 2 {
		t.Fatalf("Bruno's copies: %+v", mine)
	}
	var notes struct {
		Items []struct {
			Kind   string            `json:"kind"`
			Params map[string]string `json:"params"`
		} `json:"items"`
	}
	waitFor(t, "the notification of the copy", 10*time.Second, func() bool {
		raw := b.do("GET", "/api/v1/me/notifications", nil, 200)
		if json.Unmarshal(raw, &notes) != nil {
			var list []struct {
				Kind   string            `json:"kind"`
				Params map[string]string `json:"params"`
			}
			_ = json.Unmarshal(raw, &list)
			notes.Items = list
		}
		for _, n := range notes.Items {
			if n.Kind == "download.done" && strings.Contains(n.Params["name"], "Permis") {
				return true
			}
		}
		return false
	})
	if len(copies) != 2 || copies[1].State != "refused" {
		t.Fatalf("copies: %+v", copies)
	}

	t.Logf("the lying address answered %d times", lied.Load())

	// Alice keeps only the film she lets copy: read again in pages, the other
	// one leaves Bruno's server.
	a.do("PUT", "/api/v1/federation/links/"+alink+"/grants", []map[string]string{
		{"scope": "item", "target_id": permis, "level": "copy"},
	}, 200)
	waitFor(t, "the withdrawn film to leave B", 20*time.Second, func() bool {
		b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 0)
		var left itemsPage
		// The link's own list: the shared row hides the film now that Bruno has
		// his copy of it.
		b.get("/api/v1/items?origin="+blink.ID+"&limit=50", &left)
		return len(left.Items) == 1 && left.Items[0].ID == bPermis
	})

	// Alice undoes the link: B is told, and nothing more is served.
	a.do("DELETE", "/api/v1/federation/links/"+alink, nil, 204)
	waitFor(t, "B to hear the link is undone", 20*time.Second, func() bool {
		var l struct {
			State string `json:"state"`
		}
		b.get("/api/v1/federation/links/"+blink.ID, &l)
		return l.State == "revoked_by_peer"
	})
	b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": bRefuse, "capabilities": caps}, 0)
	b.get("/api/v1/items?library_id="+recv[0].LibraryID, &bpage)
	if len(bpage.Items) != 0 {
		t.Fatalf("B still lists %d films of an undone link", len(bpage.Items))
	}
}
