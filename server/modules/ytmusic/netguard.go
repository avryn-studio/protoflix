package main

// What the module may reach: YouTube and Google, over https, never this
// machine nor the local network (audit V1, zone 4). The sandbox leaves TCP
// open, and the addresses of the sound come from YouTube's answers: the
// module checks them itself, before each request, at each redirect, and once
// the name is resolved.

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var errForeign = errors.New("adresse refusée : ni YouTube ni Google")

// allowedHosts are the domains the module calls, and their subdomains.
var allowedHosts = []string{
	"youtube.com", "googlevideo.com", "ytimg.com", "ggpht.com",
	"googleusercontent.com", "google.com", "googleapis.com",
}

// allowedURL says whether the module may fetch u.
func allowedURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	for _, d := range allowedHosts {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// checkURL parses and judges an address taken from YouTube's answers.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !allowedURL(u) {
		return errForeign
	}
	return nil
}

// checkRedirect follows only to YouTube and Google, over https.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("trop de redirections")
	}
	if !allowedURL(req.URL) {
		return errForeign
	}
	return nil
}

// refuseLocal stops a connection once the name is resolved: a name of
// YouTube's cannot lead here or to the local network either.
func refuseLocal(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("adresse %s refusée", address)
	}
	if refusedAddress(ap.Addr()) {
		return fmt.Errorf("adresse %s refusée : réseau local ou réservé", ap.Addr())
	}
	return nil
}

// The same ranges as the server's outbound.refusedAddress
// (server/internal/platform/outbound): the module has its own go.mod and
// cannot import it. Keep the two lists alike.
var refusedRanges = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "168.63.129.16/32", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "fec0::/10",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

var (
	nat64  = netip.MustParsePrefix("64:ff9b::/96")
	sixTo4 = netip.MustParsePrefix("2002::/16")
)

// refusedAddress judges an address after DNS. An IPv6 address that only
// carries an IPv4 one (NAT64, 6to4) is judged by the address it reaches.
func refusedAddress(a netip.Addr) bool {
	a = a.Unmap()
	if a.Is6() {
		b := a.As16()
		switch {
		case nat64.Contains(a):
			return refusedAddress(netip.AddrFrom4([4]byte(b[12:16])))
		case sixTo4.Contains(a):
			return refusedAddress(netip.AddrFrom4([4]byte(b[2:6])))
		}
	}
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsMulticast() ||
		a.IsUnspecified() || a.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range refusedRanges {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// quiet takes the query off the address an HTTP error names: those of the
// sound carry this server's public address and YouTube's signatures, and
// errors reach the module's log and the failure shown to the user.
func quiet(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if i := strings.IndexByte(ue.URL, '?'); i >= 0 {
			ue.URL = ue.URL[:i]
		}
	}
	return err
}

// guardedTransport is the module's only way out: proxies ignored (one on the
// local network would be reached), every connection judged.
func guardedTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: refuseLocal}
	t.DialContext = d.DialContext
	return t
}
