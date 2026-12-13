// Package dns lets the administrator choose the DNS servers this program asks,
// without touching the machine's (PROTOFLIX_DNS). A home router's own answers
// sometimes send a public name to the machine itself.
package dns

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
)

// Parse reads addresses separated by commas or spaces; the port is 53 when left out.
func Parse(text string) ([]netip.AddrPort, error) {
	var out []netip.AddrPort
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' }) {
		if a, err := netip.ParseAddr(f); err == nil {
			out = append(out, netip.AddrPortFrom(a, 53))
			continue
		}
		ap, err := netip.ParseAddrPort(f)
		if err != nil {
			return nil, fmt.Errorf("%q: the IP address of a DNS server is expected", f)
		}
		out = append(out, ap)
	}
	return out, nil
}

// Resolver asks these servers, one after the other when one does not answer. The
// hosts file still comes first.
func Resolver(servers []netip.AddrPort) *net.Resolver {
	var turn atomic.Uint32
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, servers[int(turn.Add(1)-1)%len(servers)].String())
	}}
}

// Use makes the whole program ask these servers; none leaves the machine's.
func Use(servers []netip.AddrPort) {
	if len(servers) > 0 {
		net.DefaultResolver = Resolver(servers)
	}
}

// LoopsBack says whether a public name leads to this machine: the answer of a
// DNS server that blocks or diverts it.
func LoopsBack(ctx context.Context, host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") {
		return false
	}
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(found) == 0 {
		return false
	}
	for _, a := range found {
		if a = a.Unmap(); !a.IsLoopback() && !a.IsUnspecified() {
			return false
		}
	}
	return true
}
