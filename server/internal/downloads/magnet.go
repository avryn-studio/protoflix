package downloads

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"protoflix/server/internal/platform/outbound"
)

// maxMagnetTrackers bounds what one link may name.
const maxMagnetTrackers = 30

// cleanMagnet rebuilds a magnet link with what a download needs and nothing an account could aim
// elsewhere: the info hash, the name, and trackers on the public Internet. Web seeds (ws), exact and
// acceptable sources (xs, as) and peer addresses (x.pe) go: given as they were to qBittorrent or
// Transmission, they made the daemon fetch any address of the home network an account chose
// (audit V1, 4.4). A tracker named by a host is kept only when its name does not lead to such an
// address now; the daemon resolves it again, which narrows rather than closes the gap.
func cleanMagnet(ctx context.Context, u *url.URL) (string, error) {
	q := u.Query()
	var xt string
	for _, v := range q["xt"] {
		if strings.HasPrefix(strings.ToLower(v), "urn:btih:") {
			xt = v
			break
		}
	}
	if xt == "" {
		return "", invalid("source.uri: a magnet link (urn:btih) is expected")
	}
	out := url.Values{"xt": {xt}}
	if dn := strings.TrimSpace(q.Get("dn")); dn != "" {
		out.Set("dn", dn)
	}
	for _, tr := range q["tr"] {
		if len(out["tr"]) >= maxMagnetTrackers {
			break
		}
		if publicTracker(ctx, tr) {
			out.Add("tr", tr)
		}
	}
	// xt stays readable: the clients look for "xt=urn:btih:" as written.
	rest := out
	delete(rest, "xt")
	s := "magnet:?xt=" + xt
	if enc := rest.Encode(); enc != "" {
		s += "&" + enc
	}
	return s, nil
}

// publicTracker says a tracker address is http, https or udp on a public host.
func publicTracker(ctx context.Context, raw string) bool {
	t, err := url.Parse(raw)
	if err != nil || t.User != nil || t.Hostname() == "" {
		return false
	}
	switch t.Scheme {
	case "http", "https", "udp":
	default:
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(t.Hostname()), ".")
	if a, err := netip.ParseAddr(host); err == nil {
		return !outbound.RefusedAddress(a)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return false
	}
	for _, a := range addrs {
		if outbound.RefusedAddress(a) {
			return false
		}
	}
	return true
}
