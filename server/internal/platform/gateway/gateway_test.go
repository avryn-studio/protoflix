package gateway

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestDefaultGatewaysAreRead(t *testing.T) {
	v4 := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	00000000	010011AC	0003	0	0	0	00000000	0	0	0
eth0	000011AC	00000000	0001	0	0	0	0000FFFF	0	0	0
`
	got := parseIPv4(strings.NewReader(v4))
	if !slices.Equal(got, []netip.Addr{netip.MustParseAddr("172.17.0.1")}) {
		t.Fatalf("IPv4: %v", got)
	}
	v6 := `00000000000000000000000000000000 00 00000000000000000000000000000000 00 fd000000000000000000000000000001 00000400 00000001 00000000 00000003 eth0
fd000000000000000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth0
`
	got = parseIPv6(strings.NewReader(v6))
	if !slices.Equal(got, []netip.Addr{netip.MustParseAddr("fd00::1")}) {
		t.Fatalf("IPv6: %v", got)
	}
}
