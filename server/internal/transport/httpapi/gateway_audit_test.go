package httpapi

import (
	"log/slog"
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

// The gateway is told apart, so that the first administrator can be created
// through it with the setup code; a forwarded request never is the gateway.
func TestContainerGatewayIsMarked(t *testing.T) {
	a := &authAPI{log: slog.New(slog.DiscardHandler), localNets: config.DefaultLocalNetworks, notLocal: []netip.Addr{netip.MustParseAddr("172.17.0.1")}}
	for _, c := range []struct {
		addr, fwd string
		want      bool
	}{
		{"172.17.0.1:5000", "", true},
		{"[::ffff:172.17.0.1]:5000", "", true},
		{"192.168.1.20:5000", "", false},
		{"172.17.0.1:5000", "203.0.113.9", false},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.addr
		if c.fwd != "" {
			r.Header.Set("X-Forwarded-For", c.fwd)
		}
		if got := a.meta(r).ContainerGateway; got != c.want {
			t.Errorf("%s (forwarded %q): %v, want %v", c.addr, c.fwd, got, c.want)
		}
	}
}
