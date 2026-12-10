// Package gateway finds, inside a container, the addresses through which visitors may all
// arrive: the container's default gateways (audit V1, 10.3).
//
// Docker over IPv6 without its firewall rules, rootless Docker or Podman, and port forwarding
// through a userland proxy all hand the server connections whose source is the gateway of the
// container's network, a private address. Counted as "home", every visitor from the Internet
// would get the rights of the home network. Inside a container, the server therefore counts
// these addresses as remote, unless the administrator sets PROTOFLIX_LOCAL_NETWORKS.
package gateway

import (
	"bufio"
	"encoding/hex"
	"io"
	"net/netip"
	"os"
	"strings"
)

// InContainer reports whether the server runs in a Docker or Podman container.
func InContainer() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return false
}

// Defaults returns the default gateways of this machine's routing tables (Linux), IPv4 and
// IPv6, without duplicates. Elsewhere, or when the tables cannot be read: none.
func Defaults() []netip.Addr {
	var out []netip.Addr
	if f, err := os.Open("/proc/net/route"); err == nil {
		out = append(out, parseIPv4(f)...)
		f.Close()
	}
	if f, err := os.Open("/proc/net/ipv6_route"); err == nil {
		out = append(out, parseIPv6(f)...)
		f.Close()
	}
	return dedupe(out)
}

// parseIPv4 reads /proc/net/route: Iface Destination Gateway Flags …, addresses in
// little-endian hexadecimal; a default route has destination 00000000.
func parseIPv4(r io.Reader) []netip.Addr {
	var out []netip.Addr
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 || f[1] != "00000000" || f[2] == "00000000" {
			continue
		}
		b, err := hex.DecodeString(f[2])
		if err != nil || len(b) != 4 {
			continue
		}
		out = append(out, netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]}))
	}
	return out
}

// parseIPv6 reads /proc/net/ipv6_route: destination, prefix length, source, source length,
// next hop, … in hexadecimal; a default route is ::/0 with a next hop.
func parseIPv6(r io.Reader) []netip.Addr {
	var out []netip.Addr
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || f[0] != strings.Repeat("0", 32) || f[1] != "00" || f[4] == strings.Repeat("0", 32) {
			continue
		}
		b, err := hex.DecodeString(f[4])
		if err != nil || len(b) != 16 {
			continue
		}
		out = append(out, netip.AddrFrom16([16]byte(b)))
	}
	return out
}

func dedupe(in []netip.Addr) []netip.Addr {
	seen := map[netip.Addr]bool{}
	var out []netip.Addr
	for _, a := range in {
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}
