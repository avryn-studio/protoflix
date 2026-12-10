package federation

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Whether another server can reach this one is the first thing that fails
// between two homes: it is said before a code is made (ADR 0050, §7).

// Address scopes.
const (
	ScopeLocal  = "local"  // a private, loopback or link-local address: this network, or a VPN
	ScopePublic = "public" // a name or address the Internet routes
)

// AddressReach is one address of this server and what is known of it.
type AddressReach struct {
	Address string `json:"address"`
	Scope   string `json:"scope"`
	// Verified: this server reached itself there (a public address only; a
	// box that does not loop back may make it false although others can).
	Verified bool `json:"verified"`
	// PublicSet: the address set as public in the Welcome module.
	PublicSet bool `json:"public_set"`
}

// Reach is what this server can tell of its addresses.
type Reach struct {
	// From: internet (a public address that answered), internet_unverified
	// (a public address that did not answer here), local (only addresses of
	// this network).
	From      string         `json:"from"`
	Addresses []AddressReach `json:"addresses"`
	// InContainer: this server runs in a container, where the VPN of the
	// machine around it is not seen: its address is to be added by hand.
	InContainer bool `json:"in_container"`
}

// hello is the unsigned answer of GET /peer/hello: public, it only says which
// key answers.
type hello struct {
	Fingerprint string `json:"fingerprint"`
	Version     int    `json:"version"`
}

func (s *Service) handleHello(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(hello{Fingerprint: s.Fingerprint(), Version: ProtocolVersion})
}

type reachCache struct {
	mu    sync.Mutex
	at    time.Time
	key   string
	value Reach
}

// Reach checks the addresses an invitation would carry. origin is the address
// the account reaches this server at.
func (s *Service) Reach(ctx context.Context, origin string) Reach {
	public := s.addresses(ctx)
	addrs := s.ownAddresses(ctx, origin, nil)
	key := ""
	for _, a := range addrs {
		key += a + "\n"
	}
	c := &s.reach
	c.mu.Lock()
	if c.key == key && time.Since(c.at) < time.Minute {
		v := c.value
		c.mu.Unlock()
		return v
	}
	c.mu.Unlock()
	r := Reach{From: "local", Addresses: []AddressReach{}, InContainer: inContainer()}
	for _, a := range addrs {
		ar := AddressReach{Address: a, Scope: addressScope(ctx, a, s.o.LocalNetworks), PublicSet: slices.Contains(public, a)}
		if ar.Scope == ScopePublic {
			ar.Verified = s.answersHere(ctx, a)
			switch {
			case ar.Verified:
				r.From = "internet"
			case r.From == "local":
				r.From = "internet_unverified"
			}
		}
		r.Addresses = append(r.Addresses, ar)
	}
	c.mu.Lock()
	c.at, c.key, c.value = time.Now(), key, r
	c.mu.Unlock()
	return r
}

// answersHere: this server's hello comes back from the address.
func (s *Service) answersHere(ctx context.Context, addr string) bool {
	cctx, cancel := context.WithTimeout(withPin(ctx, s.pub, nil), 4*time.Second)
	defer cancel()
	tctx, u := target(cctx, addr)
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, u+"/api/v1/federation/peer/hello", nil)
	if err != nil {
		return false
	}
	resp, err := s.o.HTTP.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var h hello
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&h) != nil {
		return false
	}
	return h.Fingerprint == s.Fingerprint()
}

// addressScope says whether an address is of this network only.
func addressScope(ctx context.Context, addr string, localNets []netip.Prefix) string {
	u, err := url.Parse(addr)
	if err != nil {
		return ScopeLocal
	}
	host := u.Hostname()
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		found, err := net.DefaultResolver.LookupNetIP(rctx, "ip", host)
		if err != nil || len(found) == 0 {
			// A name not resolved here: a .local or a VPN name.
			if strings.HasSuffix(strings.ToLower(host), ".ts.net") {
				return ScopeVPN
			}
			return ScopeLocal
		}
		ips = found
	}
	vpn := strings.HasSuffix(strings.ToLower(host), ".ts.net") // Tailscale's names
	for _, ip := range ips {
		if !isLocalIP(ip.Unmap(), localNets) {
			return ScopePublic
		}
		if isVPNIP(ip) {
			vpn = true
		}
	}
	if vpn {
		return ScopeVPN
	}
	return ScopeLocal
}

func isLocalIP(ip netip.Addr, localNets []netip.Prefix) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// Carrier-grade NAT (Tailscale among others): not routed from the Internet.
	if netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
		return true
	}
	for _, n := range localNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// onlyLocal: every address of a code is of its own network.
func onlyLocal(addrs []string) bool {
	for _, a := range addrs {
		if addressScope(context.Background(), a, nil) == ScopePublic {
			return false
		}
	}
	return true
}
