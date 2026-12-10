package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/federation/meet"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/sqlitedb"

	_ "modernc.org/sqlite"
)

// Two servers neither can reach (ADR 0052): with the meeting point on, both
// are introduced, open a way through their "boxes", and share over QUIC.
func TestMeetingPoint(t *testing.T) {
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
	// The meeting point, on this machine.
	uc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	ms := meet.NewServer()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = ms.Serve(ctx, uc) }()
	meetAddr := uc.LocalAddr().String()

	a, restartA := startRestartable(t, "alice")
	b, restartB := startRestartable(t, "bruno")
	films := filepath.Join(t.TempDir(), "films")
	clip := filepath.Join(films, "Le Film Fermé (2021)", "Le Film Fermé (2021).mp4")
	makeClip(t, ffmpeg, clip, 3)
	var lib struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/libraries", map[string]any{"name": "Films", "kind": "movies", "paths": []string{films}}, 201), &lib)
	waitFor(t, "the film of A identified", 60*time.Second, func() bool {
		var page itemsPage
		a.get("/api/v1/items?limit=5", &page)
		return len(page.Items) == 1
	})

	// Linked while they still reach each other.
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno"}, 201), &inv)
	var blink struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201), &blink)
	var alinks []struct {
		ID string `json:"id"`
	}
	a.get("/api/v1/federation/links", &alinks)

	// Then neither can: no address leads anywhere, no reverse connection opens.
	for _, s := range []*e2eServer{a, b} {
		db, err := sql.Open(sqlitedb.DriverName, sqlitedb.DSN(filepath.Join(s.dir, "protoflix.db"), false, 5*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(context.Background(), `UPDATE federation_links SET peer_addresses = '["http://127.0.0.1:9"]'`); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	// Started again: the reverse connections opened before are gone, and
	// none opens to an address that leads nowhere.
	restartA()
	restartB()
	// The meeting point turned on, on both.
	for _, s := range []*e2eServer{a, b} {
		s.do("PATCH", "/api/v1/federation/meet", map[string]any{"enabled": true, "settings": map[string]any{"address": meetAddr}}, 200)
	}
	a.do("PUT", "/api/v1/federation/links/"+alinks[0].ID+"/grants", []map[string]string{{"scope": "library", "target_id": lib.ID, "level": "copy"}}, 200)
	var recv []struct {
		ItemCount int `json:"item_count"`
	}
	waitFor(t, "B to read A's shares through the boxes", 45*time.Second, func() bool {
		b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 0)
		b.get("/api/v1/federation/links/"+blink.ID+"/received", &recv)
		return len(recv) == 1 && recv[0].ItemCount == 1
	})
	var l struct {
		Route struct {
			Via string `json:"via"`
		} `json:"route"`
	}
	b.get("/api/v1/federation/links/"+blink.ID, &l)
	if l.Route.Via != "punched" {
		t.Fatalf("reached by %q", l.Route.Via)
	}
	// And the film plays, relayed over QUIC.
	var page itemsPage
	waitFor(t, "B to list the film", 30*time.Second, func() bool {
		b.get("/api/v1/items?origin=shared&limit=5", &page)
		return len(page.Items) == 1
	})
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
	_ = json.Unmarshal(b.do("POST", "/api/v1/playback/sessions", map[string]any{"item_id": page.Items[0].ID, "capabilities": caps}, 201), &sess)
	if sess.Mode != "direct_play" {
		t.Fatalf("session %+v", sess)
	}
	got := b.do("GET", sess.Delivery.URL, nil, 200)
	want, _ := os.ReadFile(clip)
	if len(got) != len(want) {
		t.Fatalf("relayed %d bytes, want %d", len(got), len(want))
	}
	b.do("DELETE", "/api/v1/playback/sessions/"+sess.ID, nil, 0)
}

// startRestartable is startLinkedServer, with a way to stop the server and
// start it again on the same data (its address changes).
func startRestartable(t *testing.T, name string) (*e2eServer, func()) {
	t.Helper()
	return startRestartableWith(t, name, nil)
}

// startRestartableWith is startRestartable with settings of its own.
func startRestartableWith(t *testing.T, name string, set func(*config.Config)) (*e2eServer, func()) {
	t.Helper()
	cfg := testConfig(t)
	cfg.SetupToken = "setup-" + name
	cfg.FederationLoopback = true
	if set != nil {
		set(&cfg)
	}
	base, stop := startRun(t, cfg)
	s := &e2eServer{t: t, base: base, dir: cfg.DataDir}
	t.Cleanup(func() { _ = stop() })
	var g struct {
		Token string `json:"token"`
	}
	b := s.do("POST", "/api/v1/setup", map[string]any{"email": name + "@example.test", "password": "correct horse battery " + name,
		"display_name": name, "setup_token": cfg.SetupToken, "session_mode": "token",
		"device": map[string]string{"name": "test", "client": "protoflix-web"}}, 201)
	_ = json.Unmarshal(b, &g)
	s.token = g.Token
	return s, func() {
		_ = stop()
		s.base, stop = startRun(t, cfg)
	}
}

// An invitation accepted through the meeting point: no address in the code
// leads to the inviter any more.
func TestMeetingPointInvitation(t *testing.T) {
	if testing.Short() {
		t.Skip("two whole servers")
	}
	uc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	ms := meet.NewServer()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = ms.Serve(ctx, uc) }()
	meetAddr := uc.LocalAddr().String()

	a, restartA := startRestartable(t, "alice")
	b := startLinkedServer(t, "bruno")
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno"}, 201), &inv)
	restartA() // the address in the code now leads nowhere
	// Turned off on B: the error says to turn it on.
	if got := b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 0); !bytes.Contains(got, []byte("peer_local_only")) && !bytes.Contains(got, []byte("peer_unreachable")) && !bytes.Contains(got, []byte("forbidden_address")) {
		t.Fatalf("without the meeting point: %s", got)
	}
	for _, s := range []*e2eServer{a, b} {
		s.do("PATCH", "/api/v1/federation/meet", map[string]any{"enabled": true, "settings": map[string]any{"address": meetAddr}}, 200)
	}
	var blink struct {
		ID    string `json:"id"`
		State string `json:"state"`
		Route struct {
			Via string `json:"via"`
		} `json:"route"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201), &blink)
	if blink.State != "active" {
		t.Fatalf("link %+v", blink)
	}
	var alinks []struct {
		State string `json:"state"`
	}
	a.get("/api/v1/federation/links", &alinks)
	if len(alinks) != 1 || alinks[0].State != "active" {
		t.Fatalf("A's links %+v", alinks)
	}

	// A second invitation between the same two servers, while the way of
	// the first link is open: that way serves it (essai N100, 2026-12-10,
	// where it waited for a dial the open way made busy, then failed).
	b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 0)
	var inv2 struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno, encore"}, 201), &inv2)
	restartA()
	for _, s := range []*e2eServer{a} {
		s.do("PATCH", "/api/v1/federation/meet", map[string]any{"enabled": true, "settings": map[string]any{"address": meetAddr}}, 200)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		var l struct {
			Route struct {
				Via string `json:"via"`
			} `json:"route"`
		}
		_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links/"+blink.ID+"/sync", nil, 0), &l)
		if l.Route.Via == "punched" || l.Route.Via == "reverse" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the first link's way did not open again: %+v", l)
		}
		time.Sleep(500 * time.Millisecond)
	}
	var blink2 struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv2.Code}, 201), &blink2)
	if blink2.State != "active" {
		t.Fatalf("second link %+v", blink2)
	}
}
