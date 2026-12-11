package app

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/federation/away"
	"protoflix/server/internal/federation/meet"
)

// An app away from home (ADR 0067): its server is reached by no address, and
// both announce the device's token to the meeting point. The app is
// introduced, opens QUIC to the pinned key, and talks to the API through it.
func TestAppComesHomeThroughTheBoxes(t *testing.T) {
	if testing.Short() {
		t.Skip("a whole server")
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

	s, _ := startRestartable(t, "alice")
	// The phone signs in, and keeps its device's secret.
	var g struct {
		Token        string `json:"token"`
		DeviceSecret string `json:"device_secret"`
	}
	_ = json.Unmarshal(s.do("POST", "/api/v1/auth/login", map[string]any{"email": "alice@example.test", "password": "correct horse battery alice",
		"session_mode": "token", "device": map[string]string{"name": "Pixel", "client": "android-mobile"}}, 201), &g)
	if g.Token == "" || g.DeviceSecret == "" {
		t.Fatalf("sign-in gave %+v", g)
	}
	var g2 struct {
		DeviceSecret string `json:"device_secret"`
	}
	_ = json.Unmarshal(s.do("POST", "/api/v1/auth/login", map[string]any{"email": "alice@example.test", "password": "correct horse battery alice",
		"session_mode": "token", "device": map[string]string{"name": "Pixel 2", "client": "android-mobile"}}, 201), &g2)
	var info struct {
		Key string `json:"key"`
	}
	s.get("/api/v1/server/info", &info)
	pub, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(info.Key, "ed25519:"))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		t.Fatalf("server key %q", info.Key)
	}

	var st struct {
		On   bool   `json:"on"`
		Meet string `json:"meet"`
	}
	s.get("/api/v1/away", &st)
	if st.On {
		t.Fatal("away on before the meeting point is")
	}
	s.do("PATCH", "/api/v1/federation/meet", map[string]any{"enabled": true, "settings": map[string]any{"address": meetAddr}}, 200)
	s.get("/api/v1/away", &st)
	if !st.On || st.Meet != meetAddr {
		t.Fatalf("away %+v", st)
	}

	hash := sha256.Sum256([]byte(g.DeviceSecret))
	start := func(key ed25519.PublicKey) *away.Client {
		c, err := away.Start(away.Config{Meet: []netip.AddrPort{netip.MustParseAddrPort(meetAddr)}, SecretHash: hash[:], ServerKey: key, AllowPrivate: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}

	c := start(pub)
	began := time.Now()
	cctx, ccancel := context.WithTimeout(ctx, 30*time.Second)
	defer ccancel()
	if _, err := c.Connect(cctx); err != nil {
		t.Fatalf("no way home: %v (%+v)", err, c.State())
	}
	t.Logf("way open in %v: %+v", time.Since(began), c.State())

	// The app's HTTP client, as the phone's: each connection to the server goes to the local port, after the preface.
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", c.Port()))
		if err != nil {
			return nil, err
		}
		_, err = conn.Write(c.Preface())
		return conn, err
	}}}
	req, _ := http.NewRequest("GET", s.base+"/api/v1/away", nil)
	req.Header.Set("Authorization", "Bearer "+g.Token)
	res, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("through the way: %d", res.StatusCode)
	}
	// Requests with a body, whose answers have one too, read to their end: a sign-in, as the app sends it (with the
	// server's address as its origin, though that address is the device's own way here), and a playback session.
	for i := 0; i < 3; i++ {
		req, _ = http.NewRequest("POST", s.base+"/api/v1/auth/login", strings.NewReader(`{"email":"alice@example.test","password":"correct horse battery alice","session_mode":"token","device":{"name":"Pixel 3","client":"android-mobile"}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", s.base)
		res, err = hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 201 || !strings.Contains(string(body), "device_secret") {
			t.Fatalf("a sign-in through the way: %d %v %q", res.StatusCode, err, body)
		}
		req, _ = http.NewRequest("POST", s.base+"/api/v1/playback/sessions", strings.NewReader(`{"item_id":"itm_none","capabilities":{"profile":"android-mobile"}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+g.Token)
		res, err = hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err = io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || !json.Valid(body) {
			t.Fatalf("a playback session through the way: %d %v %q", res.StatusCode, err, body)
		}
	}
	// A player drops what it no longer wants mid-answer (a range, a test of the bandwidth): the data the server had
	// sent for it must not stay counted against the connection's window, or the way freezes after a few.
	for i := 0; i < 20; i++ { // 20 answers of 32 MB left unread: more than the connection's window
		conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", c.Port()))
		if err != nil {
			t.Fatal(err)
		}
		conn.Write(c.Preface())
		fmt.Fprintf(conn, "GET /api/v1/playback/bandwidth-test?bytes=33554432 HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\n\r\n", g.Token)
		buf := make([]byte, 16<<10)
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.ReadFull(conn, buf); err != nil {
			t.Fatalf("answer %d: %v", i, err)
		}
		conn.Close()
		time.Sleep(150 * time.Millisecond) // the server keeps sending meanwhile
	}
	quick := &http.Client{Timeout: 10 * time.Second, Transport: hc.Transport}
	res, err = quick.Get(s.base + "/api/v1/server/info")
	if err != nil {
		t.Fatalf("the way froze after answers dropped: %v", err)
	}
	res.Body.Close()
	// Several requests on one connection, and several connections at once.
	for i := 0; i < 5; i++ {
		res, err := hc.Get(s.base + "/api/v1/server/info")
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("again: %v", err)
		}
		res.Body.Close()
	}

	// Without the preface, nothing goes out.
	raw, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", c.Port()))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(raw, "GET /api/v1/server/info HTTP/1.1\r\nHost: x\r\n\r\n%s", strings.Repeat("x", 32))
	_ = raw.SetReadDeadline(time.Now().Add(3 * time.Second))
	if line, err := bufio.NewReader(raw).ReadString('\n'); err == nil {
		t.Fatalf("answered without the preface: %q", line)
	}
	raw.Close()

	// The app closed and opened again at once: its way opens again.
	c.Close()
	again := start(pub)
	began = time.Now()
	cctx, ccancel = context.WithTimeout(ctx, 30*time.Second)
	if _, err := again.Connect(cctx); err != nil {
		t.Fatalf("no way home again: %v (%+v)", err, again.State())
	}
	ccancel()
	t.Logf("way open again in %v", time.Since(began))
	again.Close()

	// A server showing another key is refused before anything is sent (the second phone).
	hash = sha256.Sum256([]byte(g2.DeviceSecret))
	other, _, _ := ed25519.GenerateKey(nil)
	bad := start(other)
	cctx, ccancel = context.WithTimeout(ctx, 20*time.Second)
	if _, err := bad.Connect(cctx); err != away.ErrBadKey {
		t.Fatalf("another key: %v", err)
	}
	ccancel()
	bad.Close()
}
