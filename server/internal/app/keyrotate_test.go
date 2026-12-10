package app

import (
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"protoflix/server/internal/installkey"
)

// A server that rotates its installation key keeps its link (ADR 0066): its
// next requests carry the act of succession, the other server follows it and
// pins the new key. /server/info serves the chain for the TV and the phone.
func TestKeyRotationKeepsTheLink(t *testing.T) {
	if testing.Short() {
		t.Skip("two whole servers")
	}
	cfg := testConfig(t)
	cfg.SetupToken = "setup-alice"
	cfg.FederationLoopback = true
	base, stop := startRun(t, cfg)
	a := &e2eServer{t: t, base: base, dir: cfg.DataDir}
	t.Cleanup(func() { _ = stop() })
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/setup", map[string]any{"email": "alice@example.test", "password": "correct horse battery alice",
		"display_name": "alice", "setup_token": cfg.SetupToken, "session_mode": "token",
		"device": map[string]string{"name": "test", "client": "protoflix-web"}}, 201), &g)
	a.token = g.Token
	b := startLinkedServer(t, "bruno")

	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno"}, 201), &inv)
	b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201)
	var fed struct {
		Fingerprint string `json:"fingerprint"`
	}
	a.get("/api/v1/federation", &fed)
	before := fed.Fingerprint

	// The rotation, server stopped; an invitation not used yet goes with the old key.
	_ = stop()
	rep, err := installkey.Rotate(cfg.DataDir, true, time.Now(), func() ([]byte, error) {
		s := make([]byte, 32)
		_, err := rand.Read(s)
		return s, err
	})
	if err != nil {
		t.Fatal(err)
	}
	a.base, stop = startRun(t, cfg)
	a.get("/api/v1/federation", &fed)
	if fed.Fingerprint == before {
		t.Fatal("the key did not change")
	}
	var info struct {
		Key        string           `json:"key"`
		KeyHistory []installkey.Act `json:"key_history"`
	}
	a.get("/api/v1/server/info", &info)
	if info.Key != installkey.KeyString(rep.New) || !installkey.Follow(rep.Old, rep.New, info.KeyHistory) {
		t.Fatalf("/server/info: %s, %d acts", info.Key, len(info.KeyHistory))
	}

	// A's next call to B carries the act: B pins the new key.
	var alinks []struct {
		ID string `json:"id"`
	}
	a.get("/api/v1/federation/links", &alinks)
	if len(alinks) != 1 {
		t.Fatalf("A's links: %+v", alinks)
	}
	a.do("POST", "/api/v1/federation/links/"+alinks[0].ID+"/sync", nil, 200)
	waitFor(t, "B to pin A's new key", 20*time.Second, func() bool {
		var blinks []struct {
			PeerFingerprint string `json:"peer_fingerprint"`
		}
		b.get("/api/v1/federation/links", &blinks)
		return len(blinks) == 1 && blinks[0].PeerFingerprint == fed.Fingerprint
	})
	// And A's calls keep working, answered and checked with the keys as they are now.
	a.do("POST", "/api/v1/federation/links/"+alinks[0].ID+"/sync", nil, 200)
}
