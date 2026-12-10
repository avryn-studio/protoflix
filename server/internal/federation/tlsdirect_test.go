package federation

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

// A server's own HTTPS (links v2): its certificate is its installation key.
// Another server reaches it when it pins that key, or the hash of it a code
// carries; with any other key pinned, or none, the certificate, of no
// authority, is refused.
func TestOwnHTTPSIsPinned(t *testing.T) {
	_, aKey, _ := ed25519.GenerateKey(rand.Reader)
	a := New(nil, Options{Key: aKey})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	go func() { _ = a.ServeTLS(ctx, addr) }()
	for i := 0; i < 100 && a.TLSPort() == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if a.TLSPort() == 0 {
		t.Fatal("not listening")
	}

	_, bKey, _ := ed25519.GenerateKey(rand.Reader)
	b := New(nil, Options{Key: bKey, AllowLoopback: true})
	hello := func(ctx context.Context) error {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/api/v1/federation/peer/hello", nil)
		resp, err := b.o.HTTP.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var h hello
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&h)
		if h.Fingerprint != a.Fingerprint() {
			t.Fatalf("hello from %q", h.Fingerprint)
		}
		if resp.ProtoMajor != 2 {
			t.Errorf("HTTP/%d.%d, expected HTTP/2", resp.ProtoMajor, resp.ProtoMinor)
		}
		return nil
	}
	aPub := aKey.Public().(ed25519.PublicKey)
	if err := hello(withPin(ctx, aPub, nil)); err != nil {
		t.Fatalf("pinned by its key: %v", err)
	}
	b.o.HTTP.CloseIdleConnections()
	if err := hello(withPin(ctx, nil, KeyHash(aPub))); err != nil {
		t.Fatalf("pinned by the code's hash: %v", err)
	}
	// No CloseIdleConnections here: the connection just opened, pinned by
	// the hash, waits in the pool, and must not serve another link's key
	// (security review of links v2, B1).
	if err := hello(withPin(ctx, bKey.Public().(ed25519.PublicKey), nil)); err == nil {
		t.Fatal("another key pinned: reached anyway, by a connection of the pool")
	}
	b.o.HTTP.CloseIdleConnections()
	if err := hello(withPin(ctx, bKey.Public().(ed25519.PublicKey), nil)); err == nil {
		t.Fatal("another key pinned: reached anyway")
	}
	b.o.HTTP.CloseIdleConnections()
	if err := hello(ctx); err == nil {
		t.Fatal("nothing pinned: a certificate of no authority taken")
	}
}

// The addresses of its own HTTPS: the public name set, then the global IPv6
// addresses; no unique local (Tailscale's), link-local, IPv4 or container
// address.
func TestOwnHTTPSAddresses(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	s := New(nil, Options{Key: key, TLSPublic: "maison.example:8443", Interfaces: func() []Interface {
		return []Interface{
			{Name: "eth0", Addrs: []netip.Addr{netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("2a01:e0a:1:2::20"), netip.MustParseAddr("fe80::1")}},
			{Name: "tailscale0", Addrs: []netip.Addr{netip.MustParseAddr("fd7a:115c:a1e0::5")}},
			{Name: "docker0", Addrs: []netip.Addr{netip.MustParseAddr("2001:db8:1::1")}},
		}
	}})
	if got := s.tlsAddresses(); len(got) != 0 {
		t.Fatalf("off: %v", got)
	}
	s.tlsPort.Store(8443)
	got := s.tlsAddresses()
	want := []string{"https+pin://maison.example:8443", "https+pin://[2a01:e0a:1:2::20]:8443"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A certificate of an authority stands for a server only at a name that is
// not marked as its own HTTPS, and never at an IP: a DynDNS name or an IPv6
// address taken over, with a certificate for it, is not the server (security
// review of links v2, M2).
func TestAuthorityOnlyAtAName(t *testing.T) {
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "essai CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	old := authorities
	authorities = pool
	defer func() { authorities = old }()

	leafKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"maison.example"}, IPAddresses: []net.IP{net.ParseIP("2001:db8::20")}}
	leafDER, _ := x509.CreateCertificate(rand.Reader, leaf, caCert, &leafKey.PublicKey, caKey)
	leafCert, _ := x509.ParseCertificate(leafDER)
	cs := tls.ConnectionState{PeerCertificates: []*x509.Certificate{leafCert}}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)

	if err := checkPeer("maison.example", pinned{key: pub}, cs); err != nil {
		t.Fatalf("a proxy's name, with an authority's certificate: %v", err)
	}
	if err := checkPeer("maison.example", pinned{key: pub, only: true}, cs); err == nil {
		t.Fatal("the own HTTPS of a name: an authority stood for the pinned key")
	}
	if err := checkPeer("2001:db8::20", pinned{key: pub}, cs); err == nil {
		t.Fatal("an IP: an authority stood for the pinned key")
	}
	ctx, u := target(withPin(context.Background(), pub, nil), "https+pin://maison.example:8443")
	if p, _ := ctx.Value(pinCtx{}).(pinned); !p.only || u != "https://maison.example:8443" || !p.fits(pub) {
		t.Fatalf("target: %q %+v", u, p)
	}
}
