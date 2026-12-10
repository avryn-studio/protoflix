package federation

import (
	"net/netip"
	"testing"
)

// The meeting point introduces both families of a server at each round: a
// way open over one family must not be replaced by the other (essai N100,
// 2026-12-10: the way flapped every 25 s). Another address of the same
// family is a move, and is dialed.
func TestWayCoversOtherFamily(t *testing.T) {
	v4 := netip.MustParseAddrPort("203.0.113.7:47442")
	v4moved := netip.MustParseAddrPort("203.0.113.7:50001")
	v6 := netip.MustParseAddrPort("[2001:db8::7]:47442")
	mapped := netip.MustParseAddrPort("[::ffff:203.0.113.7]:47442")
	for _, c := range []struct {
		open, addr netip.AddrPort
		want       bool
	}{
		{v4, v4, true},
		{mapped, v4, true},
		{v4, v6, true},
		{v6, v4, true},
		{mapped, v6, true},
		{v4, v4moved, false},
		{v6, netip.MustParseAddrPort("[2001:db8::8]:47442"), false},
	} {
		if got := covers(c.open, c.addr); got != c.want {
			t.Errorf("covers(%v, %v) = %v, want %v", c.open, c.addr, got, c.want)
		}
	}
}
