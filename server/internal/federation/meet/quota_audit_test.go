package meet

import (
	"crypto/rand"
	"net/netip"
	"testing"
	"time"
)

// One machine cannot fill the meeting point's tables: its ports and its new tokens are counted
// (audit V1, 6.2); another machine still gets in.
func TestOneMachineCannotFillTheTables(t *testing.T) {
	s := NewServer()
	now := time.Unix(1_000_000, 0)
	s.now = func() time.Time { return now }
	fresh := func() []Token {
		ts := make([]Token, MaxTokens)
		for i := range ts {
			_, _ = rand.Read(ts[i][:])
		}
		return ts
	}
	for port := 1; port <= 200; port++ {
		a := netip.AddrPortFrom(netip.MustParseAddr("2001:db8:1:2::"+itoa(port)), uint16(10000+port))
		s.Handle(a, Register(fresh(), s.cookieFor(a, now), Nonce{}))
	}
	tokens, addresses := s.Size()
	if addresses > maxPortsPerIP || tokens > maxNewPerIP {
		t.Fatalf("one /64 holds %d addresses and %d tokens", addresses, tokens)
	}
	other := netip.MustParseAddrPort("198.51.100.7:40000")
	if r := s.Handle(other, Register(fresh(), s.cookieFor(other, now), Nonce{})); len(r) == 0 {
		t.Fatal("another machine was refused")
	}
	// Forgotten after a while: the machine gets in again.
	now = now.Add(Forget + time.Second)
	s.Sweep()
	a := netip.MustParseAddrPort("[2001:db8:1:2::1]:10001")
	if r := s.Handle(a, Register(fresh(), s.cookieFor(a, now), Nonce{})); len(r) == 0 {
		t.Fatal("still refused after Forget")
	}
}

func itoa(n int) string {
	const hex = "0123456789abcdef"
	out := ""
	for n > 0 {
		out = string(hex[n%16]) + out
		n /= 16
	}
	return out
}
