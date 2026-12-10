package federation

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The addresses an invitation carries, and the ones a server gives when it
// accepts one (ADR 0050, §10): its public address, the ones the account
// added, those of its VPNs, then the one the account reaches it at.

// maxAddresses an invitation carries.
const maxAddresses = 8

// dialTimeout: how long an address is tried before the next.
const dialTimeout = 5 * time.Second

// ScopeVPN: an address of a VPN (Tailscale, WireGuard, ZeroTier): reached by
// the machines of that VPN only, plain HTTP allowed as on a home network.
const ScopeVPN = "vpn"

// tailscaleULA holds the IPv6 addresses Tailscale gives.
var tailscaleULA = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

// cgnat holds Tailscale's IPv4 addresses (and those of carrier-grade NAT).
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Interface is a network interface of this machine and its addresses.
type Interface struct {
	Name  string
	Addrs []netip.Addr
}

// SystemInterfaces lists this machine's interfaces that are up.
func SystemInterfaces() []Interface {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Interface
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		it := Interface{Name: i.Name}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				it.Addrs = append(it.Addrs, p.Addr())
			}
		}
		out = append(out, it)
	}
	return out
}

// vpnInterface: an interface a VPN made, by its name.
func vpnInterface(name string) bool {
	n := strings.ToLower(name)
	for _, p := range []string{"tailscale", "wg", "zt", "tun", "utun", "nebula", "netbird", "wt0"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// isVPNIP: an address only a VPN gives.
func isVPNIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return cgnat.Contains(ip) || tailscaleULA.Contains(ip)
}

// vpnAddresses are this server's addresses on its VPNs, at its port. In a
// container on Docker's own network, the host's VPN is not seen: the account
// adds it to the invitation (Reach.InContainer says so).
func vpnAddresses(ifs []Interface, port int) []string {
	if port <= 0 {
		return nil
	}
	var out []string
	for _, i := range ifs {
		named := vpnInterface(i.Name)
		for _, ip := range i.Addrs {
			ip = ip.Unmap()
			if !ip.IsValid() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
				continue
			}
			if !isVPNIP(ip) && !named {
				continue
			}
			out = append(out, "http://"+net.JoinHostPort(ip.String(), strconv.Itoa(port)))
		}
	}
	// IPv4 first: some VPN clients route only it.
	slices.SortStableFunc(out, func(a, b string) int {
		return boolInt(strings.Contains(a, "[")) - boolInt(strings.Contains(b, "["))
	})
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// inContainer: this server runs in a container (Docker, Podman).
func inContainer() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return false
}

// loopback: an address only this machine reaches.
func loopback(addr string) bool {
	h := hostOf(addr)
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.Unmap().IsLoopback()
}

func hostOf(addr string) string {
	rest, ok := strings.CutPrefix(addr, "http://")
	if !ok {
		rest, ok = strings.CutPrefix(addr, "https://")
	}
	if !ok {
		rest, _ = strings.CutPrefix(addr, pinScheme)
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[:i]
	}
	if h, _, err := net.SplitHostPort(rest); err == nil {
		return strings.ToLower(h)
	}
	return strings.ToLower(strings.Trim(rest, "[]"))
}

// ownAddresses: public ones first, then those the account added, the VPNs',
// and the one the account reaches this server at. An address of this machine
// only (localhost) is given only when there is nothing else: it serves a
// server on the same machine, no one else.
func (s *Service) ownAddresses(ctx context.Context, origin string, extra []string) []string {
	var out, loop []string
	add := func(a string) {
		c, err := CleanAddress(a)
		if err != nil || slices.Contains(out, c) || slices.Contains(loop, c) {
			return
		}
		if loopback(c) {
			loop = append(loop, c)
			return
		}
		out = append(out, c)
	}
	for _, a := range s.addresses(ctx) {
		add(a)
	}
	for _, a := range s.tlsAddresses() {
		add(a)
	}
	for _, a := range extra {
		add(a)
	}
	if s.o.Interfaces != nil {
		for _, a := range vpnAddresses(s.o.Interfaces(), s.o.Port) {
			add(a)
		}
	}
	add(origin)
	if len(out) == 0 {
		out = loop
	}
	if len(out) > maxAddresses {
		out = out[:maxAddresses]
	}
	return out
}

// forbiddenIP: where a linked server never is. Link-local (169.254.169.254 is
// a cloud's metadata), unspecified and multicast always; this machine itself
// unless allowed (two servers on one machine: tests, a trial).
func forbiddenIP(ip netip.Addr, loopbackOK bool) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() {
		return !loopbackOK
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast()
}

// dialControl refuses, at the moment of connecting, an address a linked
// server never has: a name that resolved elsewhere when checked does not
// get past it (DNS rebinding).
func (s *Service) dialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if forbiddenIP(ap.Addr(), s.o.AllowLoopback) {
		return ErrForbiddenAddress
	}
	return nil
}

// noRedirect: a linked server answers, it never sends elsewhere. Following
// would carry a signed request, its method and body, to any address.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// cleanExtra checks the addresses an account adds to an invitation.
func cleanExtra(extra []string) ([]string, error) {
	if len(extra) > 4 {
		return nil, ErrInvalid("addresses: at most 4")
	}
	var out []string
	for _, a := range extra {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if !strings.Contains(a, "://") {
			a = "http://" + a // as people write it: 100.101.102.103:8097
		}
		c, err := CleanAddress(a)
		if err != nil {
			return nil, ErrInvalid("addresses: " + clip(a, 60, "") + " is not an address such as http://100.101.102.103:8097")
		}
		out = append(out, c)
	}
	return out, nil
}

// fromThisMachine: the request comes from this machine itself. Behind a
// proxy on the same machine every request does, and nothing is dropped.
func fromThisMachine(r *http.Request) bool {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && ap.Addr().Unmap().IsLoopback()
}
