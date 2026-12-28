package app

import (
	"net"
	"strings"
	"unicode/utf8"

	"protoflix/server/internal/discovery"
)

// discoveryRecords says who this server is on the local network: by its name,
// and by the machine's name for the host to resolve.
func discoveryRecords(instance string, port int) discovery.Records {
	name := machineName()
	host := "protoflix"
	if name != "" {
		host += "-" + strings.ToLower(name)
	}
	return discovery.Records{Instance: dnsLabel(instance), Host: host, Port: uint16(port)}
}

// announced tells whether other devices can reach the server at addr. One that
// listens to its own machine only (behind a proxy) stays silent: the apps would
// list it, and then find no answer.
func announced(addr *net.TCPAddr) bool { return !addr.IP.IsLoopback() }

// dnsLabel cuts a name to the 63 bytes of a DNS label, between two characters:
// a server's name may be 60 characters of several bytes each.
func dnsLabel(s string) string {
	for len(s) > 63 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}
