package livetv

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"protoflix/server/internal/livetv/m3u"
	"strconv"
	"syscall"
	"time"

	"protoflix/server/internal/platform/outbound"
)

// The playlist itself is read by package m3u, which the modules made without
// code share.
type (
	PlaylistEntry = m3u.Entry
	Playlist      = m3u.Playlist
)

// MaxPlaylistEntries bounds a playlist.
const MaxPlaylistEntries = m3u.MaxEntries

// ParseM3U reads an extended M3U playlist.
func ParseM3U(r io.Reader) (Playlist, error) { return m3u.Parse(r) }

func httpURL(s string) bool { return m3u.HTTPURL(s) }

// ---------- outbound requests on behalf of a playlist ----------

// errPrivateAddress: a playlist (or its logos, streams) pointed at the
// server's own network.
var errPrivateAddress = errors.New("livetv: address on the local network refused")

// publicOnly reports whether ip is reachable on the Internet (not loopback,
// private, link-local, multicast or unspecified).
func publicOnly(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	return ok && !outbound.RefusedAddress(a.Unmap())
}

// recordingClient opens a recording a module names: its body may last, and no
// redirect is followed.
func recordingClient(allowLocal bool) *http.Client {
	c := PublicHTTPClient(0, allowLocal)
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c
}

// PublicHTTPClient fetches only from public addresses (unless allowLocal):
// a playlist and what it lists cannot make the server reach machines of the
// home. The check runs on the address actually dialled, after DNS, like
// platform/outbound; plain http is allowed because IPTV lists use it.
func PublicHTTPClient(timeout time.Duration, allowLocal bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return errPrivateAddress
		}
		// Even on the local network: never this server's ports, nor the cloud's
		// metadata.
		if allowLocal {
			if outbound.LocalRefused(ap) {
				return errPrivateAddress
			}
			return nil
		}
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return errPrivateAddress
		}
		if ip := net.ParseIP(host); ip == nil || !publicOnly(ip) {
			return errPrivateAddress
		}
		return nil
	}}
	tr := &http.Transport{
		Proxy:                 nil, // an environment proxy would bypass the address check
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          8,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.User != nil {
				return errors.New("livetv: redirect refused")
			}
			return nil
		},
	}
}

// streamAllowed checks a playlist stream before ffmpeg opens it: public
// addresses only, unless the admin allowed the local network for this list.
func streamAllowed(ctx context.Context, src Source, streamURL string) error {
	module := moduleOf(src) != ""
	if src.AllowLocal && !module {
		return nil
	}
	u, err := url.Parse(streamURL)
	if err != nil {
		return errPrivateAddress
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", u.Hostname())
	if err != nil || len(ips) == 0 {
		return errPrivateAddress
	}
	port := map[string]uint16{"http": 80, "https": 443, "rtsp": 554}[u.Scheme]
	if p, err := strconv.ParseUint(u.Port(), 10, 16); err == nil {
		port = uint16(p)
	}
	for _, ip := range ips {
		a, _ := netip.AddrFromSlice(ip)
		switch {
		// A module's streams, even on the local network: never this server's
		// ports, nor the cloud's metadata.
		case module && outbound.LocalRefused(netip.AddrPortFrom(a.Unmap(), port)):
			return errPrivateAddress
		case !src.AllowLocal && !publicOnly(ip):
			return errPrivateAddress
		}
	}
	return nil
}
