package federation

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"
)

func ips(s ...string) []netip.Addr {
	var out []netip.Addr
	for _, a := range s {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

// A server on Tailscale or WireGuard gives those addresses; Docker's bridge
// and the home network are not VPNs.
func TestVPNAddresses(t *testing.T) {
	got := vpnAddresses([]Interface{
		{Name: "eth0", Addrs: ips("192.168.1.10", "fe80::1")},
		{Name: "docker0", Addrs: ips("172.17.0.1")},
		{Name: "tailscale0", Addrs: ips("fd7a:115c:a1e0::12", "100.101.102.103")},
		{Name: "wg0", Addrs: ips("10.8.0.2")},
		{Name: "Ethernet 3", Addrs: ips("100.90.1.2")}, // Tailscale on Windows names it so
	}, 8097)
	want := []string{"http://100.101.102.103:8097", "http://10.8.0.2:8097", "http://100.90.1.2:8097", "http://[fd7a:115c:a1e0::12]:8097"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOwnAddresses(t *testing.T) {
	s := &Service{o: Options{
		Addresses:  func(context.Context) []string { return []string{"https://films.example.org"} },
		Interfaces: func() []Interface { return []Interface{{Name: "tailscale0", Addrs: ips("100.101.102.103")}} },
		Port:       8097,
	}}
	got := s.ownAddresses(context.Background(), "http://localhost:8097", []string{"http://192.168.1.10:18097"})
	want := []string{"https://films.example.org", "http://192.168.1.10:18097", "http://100.101.102.103:8097"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// localhost only when there is nothing else: a server on the same machine.
	alone := &Service{}
	if got := alone.ownAddresses(context.Background(), "http://127.0.0.1:8097", nil); !slices.Equal(got, []string{"http://127.0.0.1:8097"}) {
		t.Fatalf("alone: %v", got)
	}
	if _, err := cleanExtra([]string{"100.101.102.103:8097"}); err != nil {
		t.Fatalf("written without http://: %v", err)
	}
	if _, err := cleanExtra([]string{"http://u:p@host"}); err == nil {
		t.Fatal("an address with a password")
	}
}

func TestScopeVPN(t *testing.T) {
	for addr, want := range map[string]string{
		"http://100.101.102.103:8097":  ScopeVPN,
		"http://[fd7a:115c:a1e0::1]:1": ScopeVPN,
		"https://box.tail1234.ts.net":  ScopeVPN,
		"http://192.168.1.10:8097":     ScopeLocal,
		"http://8.8.8.8":               ScopePublic,
	} {
		if got := addressScope(context.Background(), addr, nil); got != want {
			t.Errorf("%s: %s, want %s", addr, got, want)
		}
	}
}

func TestFromThisMachine(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:51000":          true,
		"[::1]:51000":              true,
		"[::ffff:127.0.0.1]:51000": true,
		"192.168.1.77:51000":       false,
		"172.18.0.1:51000":         false,
		"garbage":                  false,
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = addr
		if got := fromThisMachine(r); got != want {
			t.Errorf("fromThisMachine(%q) = %v", addr, got)
		}
	}
}
