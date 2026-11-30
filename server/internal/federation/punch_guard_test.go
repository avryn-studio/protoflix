package federation

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"net/netip"
	"testing"

	"protoflix/server/internal/federation/meet"
)

func guardedPuncher(t *testing.T, meetAt string) (*puncher, meet.Token) {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	s := New(nil, Options{Key: key})
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	p := s.punch
	var tok meet.Token
	_, _ = rand.Read(tok[:])
	p.conn, p.meetAP = c, netip.MustParseAddrPort(meetAt)
	p.tokens[tok] = tokenInfo{invite: true} // never dials: probes only
	return p, tok
}

// Where a meeting point introduces another server: never this machine, its
// network or link-local, unless the meeting point is itself on a private
// network (security review, 2026-11-29, P2).
func TestIntroAddressesFiltered(t *testing.T) {
	p, _ := guardedPuncher(t, "57.128.95.107:7845")
	for a, want := range map[string]bool{
		"8.8.8.8": true, "2001:4860:4860::8888": true,
		"192.168.1.1": false, "10.0.0.1": false, "100.64.1.2": false, "127.0.0.1": false,
		"169.254.169.254": false, "0.0.0.0": false, "224.0.0.1": false, "fe80::1": false, "fd7a:115c:a1e0::1": false,
	} {
		if got := p.introAllowed(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s through a public meeting point: %v, want %v", a, got, want)
		}
	}
	local, _ := guardedPuncher(t, "192.168.1.5:7845")
	if !local.introAllowed(netip.MustParseAddr("192.168.1.20")) {
		t.Error("a private address through a meeting point on the same network is refused")
	}
	if local.introAllowed(netip.MustParseAddr("169.254.169.254")) {
		t.Error("link-local through a private meeting point")
	}
}

// A probe counts only from the IP the meeting point introduced (another port
// is a box changing ports per destination); new addresses of a token are
// bounded (P1).
func TestProbesOnlyFromTheIntroducedIP(t *testing.T) {
	p, tok := guardedPuncher(t, "57.128.95.107:7845")
	other := netip.MustParseAddrPort("198.51.100.7:40000")
	p.mu.Lock()
	p.introduced(tok, other)
	p.mu.Unlock()

	p.handle(netip.MustParseAddrPort("203.0.113.9:5353"), meet.Probe(tok)) // spoofed: another IP
	p.handle(netip.MustParseAddrPort("198.51.100.7:40123"), meet.Probe(tok))
	p.mu.Lock()
	_, spoofed := p.intros[netip.MustParseAddrPort("203.0.113.9:5353")]
	_, port := p.intros[netip.MustParseAddrPort("198.51.100.7:40123")]
	p.mu.Unlock()
	if spoofed {
		t.Fatal("a probe from an IP never introduced was taken")
	}
	if !port {
		t.Fatal("a probe from the introduced IP, on another port, was refused")
	}

	// Two addresses so far; two more, then no more for a while.
	for i, a := range []string{"198.51.100.7:40200", "198.51.100.7:40201", "198.51.100.7:40202"} {
		p.handle(netip.MustParseAddrPort(a), meet.Probe(tok))
		p.mu.Lock()
		_, ok := p.intros[netip.MustParseAddrPort(a)]
		p.mu.Unlock()
		if want := i < 2; ok != want {
			t.Fatalf("address %d of the token: taken %v, want %v", i+3, ok, want)
		}
	}
}

// The side accepting an invitation takes only the inviter's key, the one its code's hash names: a key
// that read the token on the way would be handed the invitation's secret (audit V1, 6.1).
func TestAnAcceptedInvitationTakesOnlyTheInvitersKey(t *testing.T) {
	inviter, _, _ := ed25519.GenerateKey(nil)
	stranger, _, _ := ed25519.GenerateKey(nil)
	accepting := tokenInfo{invite: true, dial: true, pinHash: KeyHash(inviter)}
	if !keyFits(accepting, inviter) {
		t.Fatal("the inviter was refused")
	}
	if keyFits(accepting, stranger) {
		t.Fatal("a stranger's key took the invitation being accepted")
	}
	// The inviter's own side does not know the acceptor's key yet.
	if !keyFits(tokenInfo{invite: true}, stranger) {
		t.Fatal("the inviter refused a new acceptor")
	}
	if keyFits(tokenInfo{key: inviter}, stranger) {
		t.Fatal("a link took another key")
	}
}
