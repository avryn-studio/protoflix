package federation

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// The links' own HTTPS (links v2, study §8: "a TLS of the server's own,
// pinned by the installation key, without an authority").
//
// A server may open a second port, for linked servers only, whose certificate
// is made of its installation key. The other server checks that key itself:
// the one pinned for the link, or, at the handshake, the one whose hash the
// code carries. No domain, no authority, no proxy: a port open in the box, or
// a global IPv6 address the box lets through, is enough for a direct link in
// HTTPS. An address of a proxy with a certificate of an authority still works
// as before: a certificate that is not the pinned key is checked the usual way,
// but only at a name that is not marked as the server's own HTTPS.
//
// The addresses of a server's own HTTPS are written https+pin://: for them,
// and for any address that is an IP, only the pinned key is taken. A name
// taken over (a DynDNS name, an IPv6 address given to someone else) with a
// certificate of an authority must not stand for the server (security review
// of links v2, M2).

// pinned is what a connection must show: the link's key, or the hash of it
// an invitation code carries.
type pinned struct {
	key  ed25519.PublicKey
	hash []byte
	only bool // an address of the server's own HTTPS: no authority stands for it
}

// pinScheme marks an address of a server's own HTTPS.
const pinScheme = "https+pin://"

// target is what a request to addr is sent to: the https URL, and a context
// that says when only the pinned key may answer.
func target(ctx context.Context, addr string) (context.Context, string) {
	rest, ok := strings.CutPrefix(addr, pinScheme)
	if !ok {
		return ctx, addr
	}
	p, _ := ctx.Value(pinCtx{}).(pinned)
	p.only = true
	return context.WithValue(ctx, pinCtx{}, p), "https://" + rest
}

type pinCtx struct{}

// withPin: the key the other server must show on its own HTTPS.
func withPin(ctx context.Context, key ed25519.PublicKey, hash []byte) context.Context {
	if len(key) == 0 && len(hash) == 0 {
		return ctx
	}
	return context.WithValue(ctx, pinCtx{}, pinned{key: key, hash: hash})
}

func (p pinned) fits(k ed25519.PublicKey) bool {
	if len(p.key) == ed25519.PublicKeySize {
		return bytes.Equal(p.key, k)
	}
	return len(p.hash) > 0 && bytes.Equal(KeyHash(k), p.hash)
}

// ownCertificate is this server's certificate, made of its installation key.
func ownCertificate(key ed25519.PrivateKey) (tls.Certificate, error) {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// errNotPinned: neither the pinned key nor a certificate of an authority.
var errNotPinned = errors.New("federation: the other server's certificate is neither its key nor one of an authority")

// checkPeer: the certificate a connection to host shows is the pinned key,
// or, at a name that is not the server's own HTTPS, one of an authority.
func checkPeer(host string, pin pinned, cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return errNotPinned
	}
	leaf := cs.PeerCertificates[0]
	if k, ok := leaf.PublicKey.(ed25519.PublicKey); ok && pin.fits(k) {
		return nil
	}
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); pin.only || (err == nil && ip.IsValid()) {
		return errNotPinned
	}
	opts := x509.VerifyOptions{DNSName: host, Intermediates: x509.NewCertPool(), Roots: authorities}
	for _, c := range cs.PeerCertificates[1:] {
		opts.Intermediates.AddCert(c)
	}
	if _, err := leaf.Verify(opts); err != nil {
		return errNotPinned
	}
	return nil
}

// authorities: those of the system (nil); a test sets its own.
var authorities *x509.CertPool

// pinCheck checks every answer, not only each new connection: the pool of
// a transport would hand a connection opened for one link's key to a request
// for another link to the same address (security review of links v2, B1).
type pinCheck struct{ next http.RoundTripper }

func (c pinCheck) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := c.next.RoundTrip(req)
	if err != nil || resp.TLS == nil {
		return resp, err
	}
	pin, _ := req.Context().Value(pinCtx{}).(pinned)
	if err := checkPeer(req.URL.Hostname(), pin, *resp.TLS); err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

// dialTLS connects to an https address of a linked server: its own HTTPS,
// pinned by its key, or a proxy's, checked against the system's authorities.
func (s *Service) dialTLS(protos []string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second, Control: s.dialControl}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		raw, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		host, _, _ := net.SplitHostPort(addr)
		pin, _ := ctx.Value(pinCtx{}).(pinned)
		cfg := &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
			NextProtos: protos,
			// Checked below: the pinned key first, an authority otherwise.
			InsecureSkipVerify: true,
			VerifyConnection: func(cs tls.ConnectionState) error {
				return checkPeer(host, pin, cs)
			},
		}
		if ip, err := netip.ParseAddr(host); err == nil && ip.IsValid() {
			cfg.ServerName = "" // no SNI for an address
		}
		c := tls.Client(raw, cfg)
		hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := c.HandshakeContext(hctx); err != nil {
			raw.Close()
			return nil, err
		}
		return c, nil
	}
}

// ServeTLS serves the routes between servers, and only them, on this
// server's own HTTPS at addr (PROTOFLIX_FEDERATION_TLS_ADDR), until ctx ends.
func (s *Service) ServeTLS(ctx context.Context, addr string) error {
	cert, err := ownCertificate(s.key)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if ap, err := netip.ParseAddrPort(ln.Addr().String()); err == nil {
		s.tlsPort.Store(int32(ap.Port()))
	}
	h := PerAddressLimit(s.PeerHandler(), func(r *http.Request) string {
		if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
			return "tls:" + ap.Addr().Unmap().String()
		}
		return "tls:" + r.RemoteAddr
	})
	srv := &http.Server{
		Handler:           h,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13, NextProtos: []string{"h2", "http/1.1"}},
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          nil,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	s.log.Info("federation: own HTTPS for linked servers", slog.String("address", ln.Addr().String()), slog.String("key", s.Fingerprint()))
	err = srv.ServeTLS(ln, "", "")
	s.tlsPort.Store(0)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// TLSPort is the port of this server's own HTTPS, 0 when it has none.
func (s *Service) TLSPort() int { return int(s.tlsPort.Load()) }

// tlsAddresses: where this server's own HTTPS is reached from elsewhere.
// The public name given in the settings, then the global IPv6 addresses of
// its interfaces that are not temporary ones (those change every day).
func (s *Service) tlsAddresses() []string {
	port := s.TLSPort()
	if port == 0 {
		return nil
	}
	var out []string
	if s.o.TLSPublic != "" {
		h, p, err := net.SplitHostPort(s.o.TLSPublic)
		if err != nil {
			h, p = s.o.TLSPublic, strconv.Itoa(port)
		}
		out = append(out, pinScheme+net.JoinHostPort(h, p))
	}
	if s.o.Interfaces != nil {
		temp := temporaryIPv6()
		for _, it := range s.o.Interfaces() {
			for _, a := range it.Addrs {
				if publicIPv6(a) && !temp[a] && !strings.HasPrefix(it.Name, "docker") {
					out = append(out, pinScheme+net.JoinHostPort(a.String(), strconv.Itoa(port)))
				}
			}
		}
	}
	return out
}

// publicIPv6: a global unicast IPv6 address, reached from the Internet when
// the box lets it in (no NAT in IPv6): not a unique local address (fc00::/7,
// Tailscale's among them), nor link-local.
func publicIPv6(a netip.Addr) bool {
	return a.Is6() && !a.Is4In6() && a.IsGlobalUnicast() && !a.IsPrivate()
}

var tempIPv6Cache atomic.Pointer[tempIPv6Entry]

type tempIPv6Entry struct {
	at  time.Time
	set map[netip.Addr]bool
}

// temporaryIPv6 lists the privacy addresses of this machine (RFC 8981), which
// change every day: an invitation does not carry them. Linux only
// (/proc/net/if_inet6, flag IFA_F_TEMPORARY); elsewhere, none is known.
func temporaryIPv6() map[netip.Addr]bool {
	if e := tempIPv6Cache.Load(); e != nil && time.Since(e.at) < time.Minute {
		return e.set
	}
	set := map[netip.Addr]bool{}
	f, err := os.Open("/proc/net/if_inet6")
	if err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) < 6 || len(fs[0]) != 32 {
				continue
			}
			flags, err := strconv.ParseUint(fs[4], 16, 32)
			b, herr := hex.DecodeString(fs[0])
			if err != nil || herr != nil || flags&0x01 == 0 {
				continue
			}
			set[netip.AddrFrom16([16]byte(b))] = true
		}
		f.Close()
	}
	tempIPv6Cache.Store(&tempIPv6Entry{at: time.Now(), set: set})
	return set
}
