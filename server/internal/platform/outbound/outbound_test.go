package outbound

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefusesHostsAndPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	ctx := context.Background()

	// Allowed name, but it resolves to loopback: refused after DNS.
	c := New(Options{Hosts: []string{"localhost"}, AllowHTTP: true})
	if _, err := c.Get(ctx, "http://localhost:"+u.Port()+"/", nil); !errors.Is(err, ErrPrivateAddress) {
		t.Fatalf("loopback reached: %v", err)
	}
	if _, err := c.Get(ctx, "http://example.org/", nil); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("other host: %v", err)
	}
	if _, err := New(Options{Hosts: []string{"localhost"}}).Get(ctx, "http://localhost/", nil); err == nil {
		t.Fatal("plain http accepted")
	}
	for _, a := range []string{"10.1.2.3:443", "192.168.1.1:443", "169.254.169.254:80", "[::1]:443", "100.64.0.1:443", "[fd00::1]:443"} {
		if err := c.control("tcp", a, nil); !errors.Is(err, ErrPrivateAddress) {
			t.Errorf("%s allowed", a)
		}
	}
	if err := c.control("tcp", "93.184.215.14:443", nil); err != nil {
		t.Errorf("public address refused: %v", err)
	}
}

func TestRedirectOutsideAllowListFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://evil.example/steal", http.StatusFound)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := New(Options{Hosts: []string{u.Host}, AllowHTTP: true, AllowPrivate: true})
	if _, err := c.Get(context.Background(), srv.URL, nil); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("redirect followed: %v", err)
	}
}

func TestBodyLimitRetryAndKeyScrubbing(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			w.Write([]byte(strings.Repeat("x", 2048)))
		case "/limited":
			if hits.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.Write([]byte("ok"))
		}
	}))
	u, _ := url.Parse(srv.URL)
	c := New(Options{Hosts: []string{u.Host}, AllowHTTP: true, AllowPrivate: true, MaxBody: 1024})
	ctx := context.Background()
	if _, err := c.Get(ctx, srv.URL+"/big", nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("big: %v", err)
	}
	r, err := c.Get(ctx, srv.URL+"/limited", nil)
	if err != nil || r.Status != 200 || hits.Load() != 2 {
		t.Fatalf("429 not retried: %+v %v", r, err)
	}
	srv.Close()
	_, err = c.Get(ctx, srv.URL+"/x?api_key=SECRET123", nil)
	if err == nil || strings.Contains(err.Error(), "SECRET123") {
		t.Fatalf("key leaked in error: %v", err)
	}
}

func TestRefusedAddresses(t *testing.T) {
	c := New(Options{AnyHost: true})
	for _, a := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.200", "0.1.2.3", "192.0.0.192",
		"192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255", "168.63.129.16",
		"[::]", "[::1]", "[fd00:ec2::254]", "[fe80::1]", "[fec0::1]", "[ff02::1]", "[::ffff:127.0.0.1]", "[::127.0.0.1]", "[100::1]", "[2001:db8::1]", "[2001::1]",
		"[64:ff9b::7f00:1]", "[64:ff9b::a9fe:a9fe]", "[64:ff9b::a00:1]", "[64:ff9b:1::1]", "[2002:7f00:1::]", "[2002:a9fe:a9fe::]"} {
		if err := c.control("tcp", a+":443", nil); !errors.Is(err, ErrPrivateAddress) {
			t.Errorf("%s reached: %v", a, err)
		}
	}
	for _, a := range []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "[2606:4700:4700::1111]", "[::ffff:8.8.8.8]", "[64:ff9b::808:808]", "[2002:808:808::]"} {
		if err := c.control("tcp", a+":443", nil); err != nil {
			t.Errorf("%s refused: %v", a, err)
		}
	}
}

func TestLocalNetworkButNeverMetadataNorTheServerItself(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	AddOwnPort(ln.Addr())
	own := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	c := New(Options{AnyHost: true, LocalNetwork: true})
	for _, a := range []string{"192.168.1.10:9091", "10.0.0.5:8080", "127.0.0.1:9091", "[::1]:8080", "[fd00::1]:80", "1.1.1.1:443"} {
		if err := c.control("tcp", a, nil); err != nil {
			t.Errorf("%s refused on the local network: %v", a, err)
		}
	}
	for _, a := range []string{"169.254.169.254:80", "168.63.129.16:80", "100.100.100.200:80", "[fd00:ec2::254]:80", "[fe80::1]:80",
		"[64:ff9b::a9fe:a9fe]:80", "[2002:a9fe:a9fe::]:80", "224.0.0.1:80", "0.0.0.0:80", "127.0.0.1:" + own, "[::1]:" + own} {
		if err := c.control("tcp", a, nil); !errors.Is(err, ErrPrivateAddress) {
			t.Errorf("%s reached: %v", a, err)
		}
	}
	// Without the administrator's word, the local network stays out.
	if err := New(Options{AnyHost: true}).control("tcp", "192.168.1.10:9091", nil); !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("local network reached without consent: %v", err)
	}
}

func TestStreamClientReadsBodiesAsSentAndHidesItsOrigin(t *testing.T) {
	var referer, accept atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/from" {
			http.Redirect(w, r, "/to", http.StatusFound)
			return
		}
		referer.Store(r.Referer())
		accept.Store(r.Header.Get("Accept-Encoding"))
		w.Header().Set("Content-Encoding", "gzip")
		w.Write([]byte("not really gzip"))
	}))
	defer srv.Close()
	c := New(Options{AnyHost: true, AllowHTTP: true, AllowPrivate: true, Stream: true})
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/from?token=SECRET", nil)
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "not really gzip" || resp.Header.Get("Content-Encoding") != "gzip" || resp.Uncompressed {
		t.Fatalf("body changed: %q", body)
	}
	if referer.Load() != "" || accept.Load() != "" {
		t.Fatalf("Referer %q, Accept-Encoding %q", referer.Load(), accept.Load())
	}
}

func TestMinInterval(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := New(Options{Hosts: []string{u.Host}, AllowHTTP: true, AllowPrivate: true, MinInterval: 50 * time.Millisecond})
	start := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := c.Get(context.Background(), srv.URL, nil); err != nil {
			t.Fatal(err)
		}
	}
	if time.Since(start) < 100*time.Millisecond {
		t.Fatal("requests not spaced")
	}
}
