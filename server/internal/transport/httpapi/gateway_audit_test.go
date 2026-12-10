package httpapi

import (
	"net/http/httptest"
	"net/netip"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/config"
)

// Inside a container, a visitor that arrives from the gateway is remote, even though the
// gateway's address is private: every visitor may come that way (audit V1, 10.3).
func TestContainerGatewayIsNotHome(t *testing.T) {
	a := &authAPI{localNets: config.DefaultLocalNetworks, notLocal: []netip.Addr{netip.MustParseAddr("172.17.0.1")}}
	for addr, want := range map[string]identity.Network{
		"172.17.0.1:5000":          identity.NetworkRemote,
		"192.168.1.20:5000":        identity.NetworkLocal,
		"[::ffff:172.17.0.1]:5000": identity.NetworkRemote,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		if got := a.meta(r).Network; got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}
