package app

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/config"
)

// Links v2: a server's own HTTPS for linked servers, its certificate made of
// its installation key. The code carries the https address; the other server
// pins the key whose hash the code carries, with no authority and no domain,
// and the link is made over it alone: the plain address of the code leads
// nowhere once the inviter restarted elsewhere.
func TestOwnHTTPSLink(t *testing.T) {
	if testing.Short() {
		t.Skip("two whole servers")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsAddr := ln.Addr().String()
	ln.Close()

	a, restartA := startRestartableWith(t, "alice", func(c *config.Config) { c.FederationTLSAddr = tlsAddr })
	b := startLinkedServer(t, "bruno")
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno", "addresses": []string{"https://" + tlsAddr}}, 201), &inv)
	restartA() // its plain address changes; its own HTTPS keeps its port

	var blink struct {
		State string   `json:"state"`
		Addrs []string `json:"addresses"`
	}
	waitFor(t, "the own HTTPS to listen again", 10*time.Second, func() bool {
		c, err := net.Dial("tcp", tlsAddr)
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links", map[string]any{"code": inv.Code}, 201), &blink)
	if blink.State != "active" {
		t.Fatalf("link %+v", blink)
	}
	var shares []json.RawMessage
	b.get("/api/v1/federation/links", &shares)
	if len(shares) != 1 || !strings.Contains(string(shares[0]), "https://"+tlsAddr) {
		t.Fatalf("B's link: %s", shares)
	}
}
