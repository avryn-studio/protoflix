package app

import (
	"net"
	"testing"
)

func TestOnlyAReachableServerIsAnnounced(t *testing.T) {
	for ip, want := range map[string]bool{"127.0.0.1": false, "::1": false, "0.0.0.0": true, "::": true, "192.168.1.20": true} {
		if got := announced(&net.TCPAddr{IP: net.ParseIP(ip), Port: 8096}); got != want {
			t.Errorf("announced(%s) = %v, want %v", ip, got, want)
		}
	}
}
