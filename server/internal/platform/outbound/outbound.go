// Package outbound is the only way the server calls other services on the
// Internet (ADR 0016): an HTTP client restricted to declared hosts, that
// refuses private and local addresses (SSRF), bounds time and response
// size, spaces its requests and honours 429 Retry-After once.
package outbound

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Options configure a Client.
type Options struct {
	// Hosts the client may call (exact names). Redirects elsewhere fail.
	Hosts []string
	// Suffixes extend Hosts to every name under these domains ("googlevideo.com"
	// for rr1---sn-x.googlevideo.com), never to the domain itself. Such a name is
	// taken only in plain lower-case ASCII letters, digits and hyphens: no other
	// spelling (IDN, escapes, a final dot) can be judged one way and reached
	// another.
	Suffixes []string
	// AnyHost lets the client call any public host (user-given URLs, such
	// as downloads). Private and local addresses stay refused.
	AnyHost bool
	// Stream removes the overall request deadline, for long bodies read
	// with Do: the header still has Timeout, and ctx bounds the rest.
	Stream bool
	// AllowPrivate lets the client reach loopback and private addresses:
	// tests only (httptest servers listen on 127.0.0.1).
	AllowPrivate bool
	// AllowHTTP permits plain http:// URLs (tests only).
	AllowHTTP bool
	// LocalNetwork lets the client reach the machines of the local network the
	// administrator chose (a box, a NAS, a client running on this server):
	// private and loopback addresses. Never link-local ones (cloud metadata), and
	// never the server's own ports (AddOwnPort).
	LocalNetwork bool
	// OnlyLocal, with LocalNetwork, refuses the rest of the Internet: what is said
	// to stay in the house does, whatever a name resolves to.
	OnlyLocal bool
	Timeout   time.Duration // per request; default 15 s
	MaxBody   int64         // response bytes; default 4 MiB
	// MinInterval spaces requests (politeness and provider limits).
	MinInterval time.Duration
	UserAgent   string
	// KeepUserAgent leaves a User-Agent the request already has (a module that
	// speaks as a service's own client); UserAgent fills it in otherwise.
	KeepUserAgent bool
	// NoRedirects hands a redirect back to the caller instead of following it.
	NoRedirects bool
	// RoundTripper replaces the network behind the checks on hosts (tests only).
	RoundTripper http.RoundTripper
	// Resolver replaces the system's DNS (tests only: a hostile record).
	Resolver *net.Resolver
	// MaxHeaderBytes bounds a response's headers; default the standard 10 MiB.
	MaxHeaderBytes int64
}

// Client is a restricted HTTP client. It is safe for concurrent use.
type Client struct {
	o        Options
	hosts    map[string]bool
	suffixes []string // each with its leading dot
	http     *http.Client

	mu   sync.Mutex
	next time.Time
}

// Errors.
var (
	ErrHostNotAllowed = errors.New("outbound: host not allowed")
	ErrPrivateAddress = errors.New("outbound: private or local address refused")
	ErrPublicAddress  = errors.New("outbound: address outside the local network refused")
	ErrTooLarge       = errors.New("outbound: response too large")
)

// New returns a client.
func New(o Options) *Client {
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	if o.MaxBody <= 0 {
		o.MaxBody = 4 << 20
	}
	if o.UserAgent == "" {
		o.UserAgent = "ProtoFlix"
	}
	c := &Client{o: o, hosts: map[string]bool{}}
	for _, h := range o.Hosts {
		c.hosts[strings.ToLower(h)] = true
	}
	for _, d := range o.Suffixes {
		c.suffixes = append(c.suffixes, "."+strings.ToLower(d))
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: c.control, Resolver: o.Resolver}
	tr := &http.Transport{
		Proxy:                 nil, // an environment proxy would bypass the address check
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: o.Timeout,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
		// A long body is read as sent: decompressing behind the caller's back
		// would turn a few kilobytes into any size its limits never see.
		DisableCompression:     o.Stream,
		MaxResponseHeaderBytes: o.MaxHeaderBytes,
	}
	total := o.Timeout
	if o.Stream {
		total = 0
	}
	var rt http.RoundTripper = tr
	if o.RoundTripper != nil {
		rt = o.RoundTripper
	}
	c.http = &http.Client{Transport: rt, Timeout: total, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if o.NoRedirects {
			return http.ErrUseLastResponse
		}
		if len(via) >= 5 {
			return errors.New("outbound: too many redirects")
		}
		// The previous URL may carry a token: the next host has no need of it.
		r.Header.Del("Referer")
		return c.checkURL(r.URL)
	}}
	return c
}

// Apart returns a client under the same rules whose connections are its own:
// over HTTP/2, every request of one client to a host goes through a single TCP
// connection, which then bounds them together. CloseIdle ends them.
func (c *Client) Apart() *Client { return New(c.o) }

// CloseIdle closes the connections no request is using.
func (c *Client) CloseIdle() { c.http.CloseIdleConnections() }

// control runs on the resolved address, after DNS: a name that resolves
// to a private address is refused even if the name is allowed.
func (c *Client) control(_, address string, _ syscall.RawConn) error {
	if c.o.AllowPrivate {
		return nil
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return ErrPrivateAddress
	}
	if c.o.LocalNetwork {
		if localRefused(ap) {
			return fmt.Errorf("%w: %s", ErrPrivateAddress, ap)
		}
		if c.o.OnlyLocal && !HomeAddress(ap.Addr()) {
			return fmt.Errorf("%w: %s", ErrPublicAddress, ap)
		}
		return nil
	}
	if a := ap.Addr(); refusedAddress(a) {
		return fmt.Errorf("%w: %s", ErrPrivateAddress, a)
	}
	// A public address can still be this machine's (its global IPv6, a VPS's address): never its own
	// server ports, in this mode either (audit V1, 4.6).
	if isOwnPort(ap.Port()) && ownAddress(ap.Addr().Unmap()) {
		return fmt.Errorf("%w: %s", ErrPrivateAddress, ap)
	}
	return nil
}

// refusedRanges are not the public Internet, beyond what netip names: special
// and reserved ranges, documentation, and cloud metadata endpoints outside
// them. fd00:ec2::254 and 169.254.169.254 are covered by private and
// link-local.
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
// RefusedAddress reports an address no public fetch may reach.
func RefusedAddress(a netip.Addr) bool { return refusedAddress(a) }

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

// The ports this server listens on: no module may call them, on any of the
// machine's addresses, even on the local network.
var (
	ownMu    sync.RWMutex
	ownPorts []uint16
)

// AddOwnPort records a port this server listens on (its API, its admin
// endpoints), from the address it listens on.
func AddOwnPort(addr net.Addr) {
	if a, ok := addr.(*net.TCPAddr); ok && a.Port > 0 {
		ownMu.Lock()
		if !slices.Contains(ownPorts, uint16(a.Port)) {
			ownPorts = append(ownPorts, uint16(a.Port))
		}
		ownMu.Unlock()
	}
}

func isOwnPort(p uint16) bool {
	ownMu.RLock()
	defer ownMu.RUnlock()
	return slices.Contains(ownPorts, p)
}

// metadataAddrs are the cloud metadata endpoints outside link-local ranges.
var metadataAddrs = []netip.Addr{netip.MustParseAddr("168.63.129.16"), netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("fd00:ec2::254")}

// localRefused judges an address the local network may not give: link-local
// (cloud metadata, 169.254.169.254), multicast, unspecified, metadata
// endpoints, and this machine's own server ports.
func localRefused(ap netip.AddrPort) bool {
	return LocalRefused(ap)
}

// LocalRefused is localRefused, for the streams the server opens itself on the
// local network at a module's word (Live TV): never this machine's server, nor
// the cloud's metadata.
func LocalRefused(ap netip.AddrPort) bool {
	a := ap.Addr().Unmap()
	if a.Is6() {
		b := a.As16()
		switch {
		case nat64.Contains(a):
			a = netip.AddrFrom4([4]byte(b[12:16]))
		case sixTo4.Contains(a):
			a = netip.AddrFrom4([4]byte(b[2:6]))
		}
	}
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsMulticast() || a.IsUnspecified() || a.IsInterfaceLocalMulticast() {
		return true
	}
	if slices.Contains(metadataAddrs, a) {
		return true
	}
	if !isOwnPort(ap.Port()) {
		return false
	}
	return a.IsLoopback() || ownAddress(a)
}

// sharedRange holds the addresses of private overlays (Tailscale).
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// HomeAddress says an address is this machine's, the local network's or a
// private overlay's.
func HomeAddress(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || sharedRange.Contains(a)
}

// ownAddress says an address is one of this machine's interfaces; true when they cannot be read.
func ownAddress(a netip.Addr) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, x := range addrs {
		if p, ok := x.(*net.IPNet); ok {
			if m, ok := netip.AddrFromSlice(p.IP); ok && m.Unmap() == a {
				return true
			}
		}
	}
	return false
}

func (c *Client) checkURL(u *url.URL) error {
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && c.o.AllowHTTP:
	default:
		return fmt.Errorf("outbound: scheme %q refused", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if !c.o.AnyHost && !c.hosts[host] && !c.hosts[strings.ToLower(u.Host)] && !c.underSuffix(host, u.Port()) {
		return fmt.Errorf("%w: %s", ErrHostNotAllowed, host)
	}
	if u.User != nil {
		return errors.New("outbound: credentials in URL refused")
	}
	return nil
}

// underSuffix says host is a name under one of the declared domains, on the
// scheme's own port: a suffix names a service's machines, not their other
// ports. Only plain labels pass: the name checked is the name dialled and
// sent, byte for byte (no IDN mapping, no escape, no final dot, no address).
func (c *Client) underSuffix(host, port string) bool {
	if len(c.suffixes) == 0 || !PlainName(host) || port != "" && port != "443" {
		return false
	}
	for _, s := range c.suffixes {
		if len(host) > len(s) && strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

// PlainName says h is a DNS name in lower-case ASCII letters, digits and hyphens,
// in labels of 1 to 63 characters that neither start nor end with a hyphen, and
// not an IPv4 address written as a name.
func PlainName(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	labels := strings.Split(h, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for i := 0; i < len(l); i++ {
			b := l[i]
			if (b < 'a' || b > 'z') && (b < '0' || b > '9') && b != '-' {
				return false
			}
		}
	}
	// 1.2.3.4, or a last label of digits only (no top-level domain is one).
	last := labels[len(labels)-1]
	return strings.Trim(last, "0123456789") != ""
}

// Response is a fully read response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Get fetches rawURL with extra headers.
func (c *Client) Get(ctx context.Context, rawURL string, header http.Header) (Response, error) {
	return c.send(ctx, http.MethodGet, rawURL, header, nil)
}

// Post sends body to rawURL with extra headers (a JSON call to a declared host,
// such as a Home Assistant service). Same checks and limits as Get.
func (c *Client) Post(ctx context.Context, rawURL string, header http.Header, body []byte) (Response, error) {
	return c.send(ctx, http.MethodPost, rawURL, header, body)
}

func (c *Client) send(ctx context.Context, method, rawURL string, header http.Header, payload []byte) (Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Response{}, fmt.Errorf("outbound: %w", err)
	}
	if err := c.checkURL(u); err != nil {
		return Response{}, err
	}
	for attempt := 0; ; attempt++ {
		if err := c.wait(ctx); err != nil {
			return Response{}, err
		}
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
		if err != nil {
			return Response{}, err
		}
		for k, v := range header {
			req.Header[k] = v
		}
		req.Header.Set("User-Agent", c.o.UserAgent)
		resp, err := c.http.Do(req)
		if err != nil {
			return Response{}, fmt.Errorf("outbound: %s: %w", u.Host, scrub(err, u))
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, c.o.MaxBody+1))
		resp.Body.Close()
		if err != nil {
			return Response{}, fmt.Errorf("outbound: %s: %w", u.Host, scrub(err, u))
		}
		if int64(len(body)) > c.o.MaxBody {
			return Response{}, ErrTooLarge
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt == 0 {
			d := retryAfter(resp.Header.Get("Retry-After"))
			if d <= 30*time.Second {
				select {
				case <-time.After(d):
					continue
				case <-ctx.Done():
					return Response{}, ctx.Err()
				}
			}
		}
		return Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
	}
}

// wait spaces requests by MinInterval.
func (c *Client) wait(ctx context.Context) error {
	if c.o.MinInterval <= 0 {
		return nil
	}
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(c.o.MinInterval)
	c.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func retryAfter(v string) time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	return 2 * time.Second
}

// scrub removes the query string (it may carry an API key) and the path (a debrid link carries its
// token there, with the file's name) from errors (audit V1, 7.3).
func scrub(err error, u *url.URL) error {
	text := err.Error()
	if u.RawQuery != "" {
		text = strings.ReplaceAll(text, u.RawQuery, "…")
	}
	for _, p := range []string{u.EscapedPath(), u.Path} {
		if len(p) > 1 {
			text = strings.ReplaceAll(text, p, "/…")
		}
	}
	if text == err.Error() {
		return err
	}
	return scrubbed{text: text, cause: err}
}

// scrubbed hides the cause's text and keeps its identity, for errors.Is.
type scrubbed struct {
	text  string
	cause error
}

func (s scrubbed) Error() string { return s.text }
func (s scrubbed) Unwrap() error { return s.cause }
