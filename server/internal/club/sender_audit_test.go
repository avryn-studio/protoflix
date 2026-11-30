package club

import "testing"

// Error reports are counted per network, not per address (audit V1, 7.4).
func TestReportSendersAreCountedByNetwork(t *testing.T) {
	if senderOf("2001:db8:1:2::1") != senderOf("2001:db8:1:2:ffff::9") {
		t.Fatal("two addresses of one /64 counted apart")
	}
	if senderOf("203.0.113.7") != senderOf("203.0.113.200") || senderOf("203.0.113.7") == senderOf("203.0.114.7") {
		t.Fatal("IPv4 not counted by /24")
	}
}
