package away

import (
	"crypto/ed25519"
	"net"
	"net/netip"
	"testing"
	"time"

	"protoflix/server/internal/federation/meet"
)

// The app opened again comes from the same port within the hour: over IPv6, from the same address, so the
// meeting point replaces its end rather than keep the old one, which would push the server's out.
func TestSamePortWithinTheHour(t *testing.T) {
	hash := []byte("the hash of a device's secret...")
	pub, _, _ := ed25519.GenerateKey(nil)
	now := time.Date(2026, 12, 11, 20, 10, 0, 0, time.UTC)
	cfg := Config{Meet: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9")}, SecretHash: hash, ServerKey: pub,
		Now: func() time.Time { return now }}
	port := func(c *Client) int { return c.udp.LocalAddr().(*net.UDPAddr).Port }

	a, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := meet.AppPort(hash, meet.Hour(now))
	if port(a) != want {
		t.Skipf("the device's port %d is taken here", want)
	}
	// Taken: another port, and the client still starts.
	b, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if port(b) == want {
		t.Fatal("two clients on one port")
	}
	b.Close()
	a.Close()
	c, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if port(c) != want {
		t.Fatalf("opened again on port %d, not %d", port(c), want)
	}
}
