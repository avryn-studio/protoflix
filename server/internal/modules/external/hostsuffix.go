package external

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"

	"protoflix/server/internal/platform/outbound"
)

// A host of network_hosts written "*.example.com" stands for every name under
// example.com, at any depth, and not for example.com itself: a service whose
// machines are named in its answers (YouTube's sound comes from
// rr1---sn-….googlevideo.com, another at each track). net.fetch checks them
// as it checks a named host: https on port 443, redirects judged again, the
// address judged once the name is resolved.

// wildcard is how a host of network_hosts says it is a suffix.
const wildcard = "*."

// hostSuffix returns the domain of a suffix host, ok false for a plain name.
func hostSuffix(h string) (domain string, ok bool) {
	return strings.CutPrefix(h, wildcard)
}

// validSuffix takes a domain an organisation holds: in lower-case ASCII (an IDN
// in its xn-- form), of two labels at least, and never a public suffix (com,
// co.uk, github.io) where anyone may hold a name.
func validSuffix(h, domain string) error {
	if strings.Contains(domain, "*") || !outbound.PlainName(domain) || !strings.Contains(domain, ".") {
		return fmt.Errorf("manifest: bad host %q (\"*.\" then a domain, in lower case)", h)
	}
	if ps, _ := publicsuffix.PublicSuffix(domain); ps == domain {
		return fmt.Errorf("manifest: host %q covers a public suffix, where anyone may hold a name", h)
	}
	return nil
}

// suffixes are the domains of the suffix hosts.
func (d Definition) suffixes() []string {
	var out []string
	for _, u := range d.Capabilities.NetworkHosts {
		if s, ok := hostSuffix(u.Host); ok {
			out = append(out, s)
		}
	}
	return out
}

// declares says a host name is one of network_hosts, by name or under a suffix.
func (d Definition) declares(host string) bool {
	host = strings.ToLower(host)
	if slices.Contains(d.hosts(), host) {
		return true
	}
	if !outbound.PlainName(host) {
		return false
	}
	return slices.ContainsFunc(d.suffixes(), func(s string) bool { return strings.HasSuffix(host, "."+s) })
}

// Covers says a host of a module's network_hosts (a name or "*." and a domain) is
// within what the declared hosts already allow: the same, or under one of their
// suffixes. For an update, which asks again only for what is new.
func Covers(declared []string, h string) bool {
	if slices.Contains(declared, h) {
		return true
	}
	name, _ := hostSuffix(h)
	for _, x := range declared {
		if s, ok := hostSuffix(x); ok && strings.HasSuffix(name, "."+s) {
			return true
		}
	}
	return false
}
