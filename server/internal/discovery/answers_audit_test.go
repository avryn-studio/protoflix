package discovery

import (
	"net"
	"testing"
)

// Only a question from the interface's own network is answered (audit V1, 6.6).
func TestOnlyTheLocalNetworkIsAnswered(t *testing.T) {
	local := &net.IPNet{IP: net.IPv4(192, 168, 1, 10).To4(), Mask: net.CIDRMask(24, 32)}
	for _, c := range []struct {
		from string
		want bool
	}{
		{"192.168.1.42", true},
		{"192.168.2.42", false},
		{"203.0.113.7", false},
		{"172.17.0.2", false},
		{"2001:db8::1", false},
	} {
		if got := answers(local, &net.UDPAddr{IP: net.ParseIP(c.from), Port: 5353}); got != c.want {
			t.Errorf("%s: %v, want %v", c.from, got, c.want)
		}
	}
}
