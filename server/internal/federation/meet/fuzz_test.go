package meet

import (
	"net/netip"
	"testing"
)

// FuzzHandle: any UDP packet at the meeting point. Never a panic, and the
// answers to the sender are never bigger than its packet (no amplification).
func FuzzHandle(f *testing.F) {
	from := netip.MustParseAddrPort("203.0.113.7:4500")
	var tk Token
	f.Add(Register([]Token{tk}, Cookie{}, Nonce{}))
	f.Add(Seen(from, Cookie{}, Nonce{}))
	f.Add(Intro(tk, netip.MustParseAddrPort("[2001:db8::1]:7845")))
	f.Add(Probe(tk))
	s := NewServer()
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = Parse(b)
		size := 0
		for _, r := range s.Handle(from, b) {
			if r.To == from {
				size += len(r.Data)
			}
		}
		if size > len(b) {
			t.Fatalf("%d bytes back for %d", size, len(b))
		}
	})
}
