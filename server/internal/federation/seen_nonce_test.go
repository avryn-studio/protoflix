package federation

import (
	"net/netip"
	"testing"

	"protoflix/server/internal/federation/meet"
)

// A seen is taken only with the nonce of one of this server's registers
// (audit V1, 6.2): one forged under the meeting point's address, by someone
// who did not read the register, changes neither the address seen nor the
// cookie.
func TestSeenNeedsTheNonce(t *testing.T) {
	p, _ := guardedPuncher(t, "203.0.113.9:7845")
	p.reregAt = p.s.now() // no register again from here: no store behind
	lie := netip.MustParseAddrPort("198.51.100.66:4000")
	truth := netip.MustParseAddrPort("192.0.2.10:5000")
	var forged meet.Nonce
	forged[0] = 1
	for _, n := range []meet.Nonce{{}, forged} {
		p.handle(p.meetAP, meet.Seen(lie, meet.Cookie{9}, n))
		if p.seen.IsValid() || p.cookie != (meet.Cookie{}) {
			t.Fatalf("a seen without a nonce sent taken (%x)", n[:2])
		}
	}
	p.mu.Lock()
	n := p.newNonce()
	p.mu.Unlock()
	p.handle(p.meetAP, meet.Seen(truth, meet.Cookie{7}, n))
	if p.seen != truth || p.cookie != (meet.Cookie{7}) {
		t.Fatalf("the answer to a register not taken: %v", p.seen)
	}
}
