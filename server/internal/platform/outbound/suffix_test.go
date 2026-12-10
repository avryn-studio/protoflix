package outbound

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// toServer sends every request to srv, whatever its host: the names under test
// need no DNS. The checks on hosts and redirects still run (CheckRedirect).
type toServer struct{ srv *httptest.Server }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(t.srv.URL)
	r2 := r.Clone(r.Context())
	r2.URL.Scheme, r2.URL.Host = u.Scheme, u.Host
	r2.Header.Set("X-Asked-Host", r.URL.Host)
	return http.DefaultTransport.RoundTrip(r2)
}

func TestSuffixesCoverNamesUnderTheDomainOnly(t *testing.T) {
	c := New(Options{Hosts: []string{"api.example.org"}, Suffixes: []string{"googlevideo.com"}})
	for _, ok := range []string{
		"https://rr1---sn-ab5l6nr6.googlevideo.com/videoplayback?x=1",
		"https://a.b.googlevideo.com/",
		"https://RR1.GoogleVideo.com/",           // the URL's host is taken in lower case
		"https://xn--bcher-kva.googlevideo.com/", // an IDN in its ASCII form is a plain name
		"https://api.example.org/",
		"https://rr1.googlevideo.com:443/",
	} {
		u, _ := url.Parse(ok)
		if err := c.checkURL(u); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"https://googlevideo.com/",          // the domain itself was not declared
		"https://evilgooglevideo.com/",      // not under it
		"https://googlevideo.com.evil.org/", // its name inside another
		"https://rr1.googlevideo.com./",     // a final dot: another spelling of a name
		"https://rr1.googlevideo.co/",
		"https://rr1.googlevideo。com/",   // an ideographic full stop, which IDN maps to a dot
		"https://rr1.ｇｏｏｇｌｅvideo.com/",   // full-width letters, mapped by IDN
		"https://rr1.googlevideо.com/",   // a Cyrillic о
		"https://rr1%2egooglevideo.com/", // an escaped dot
		"https://a%2f.googlevideo.com/",  // an escaped slash
		"https://a_b.googlevideo.com/",   // not a hostname character
		"https://-a.googlevideo.com/",
		"https://.googlevideo.com/",
		"https://a..googlevideo.com/",
		"http://rr1.googlevideo.com/",       // https only
		"https://rr1.googlevideo.com:8443/", // another port of the machine
		"https://user@rr1.googlevideo.com/", // credentials
		"https://142.250.74.46/",            // addresses, never a name of the domain
		"https://[2a00:1450:4007::1]/",
		"https://2130706433/",
		"https://0x7f.0.0.1/",
	} {
		u, err := url.Parse(bad)
		if err != nil {
			continue // not even an address: refused before
		}
		if err := c.checkURL(u); err == nil {
			t.Errorf("%s allowed", bad)
		}
	}
}

func TestPlainName(t *testing.T) {
	for _, ok := range []string{"a.b", "rr1---sn-x.googlevideo.com", "1.2.3.4.nip.example", "xn--bcher-kva.ch"} {
		if !PlainName(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "a.", ".a", "a..b", "A.b", "a-.b", "a.-b", "1.2.3.4", "a.123", "é.com", "a b.com", "a\x00.com"} {
		if PlainName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSuffixRedirectsAreJudgedAgain(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-sibling":
			http.Redirect(w, r, "https://rr2.googlevideo.com/ok", http.StatusFound)
		case "/to-elsewhere":
			http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)
		case "/to-apex":
			http.Redirect(w, r, "https://googlevideo.com/x", http.StatusFound)
		case "/to-address":
			http.Redirect(w, r, "https://127.0.0.1/x", http.StatusFound)
		case "/to-http":
			http.Redirect(w, r, "http://rr2.googlevideo.com/x", http.StatusFound)
		default:
			_, _ = w.Write([]byte(r.Header.Get("X-Asked-Host")))
		}
	}))
	defer srv.Close()
	c := New(Options{Suffixes: []string{"googlevideo.com"}, RoundTripper: toServer{srv}})
	ctx := context.Background()
	r, err := c.Get(ctx, "https://rr1.googlevideo.com/to-sibling", nil)
	if err != nil || string(r.Body) != "rr2.googlevideo.com" {
		t.Fatalf("redirect to a sibling: %q, %v", r.Body, err)
	}
	for _, p := range []string{"/to-elsewhere", "/to-apex", "/to-address", "/to-http"} {
		if _, err := c.Get(ctx, "https://rr1.googlevideo.com"+p, nil); err == nil {
			t.Errorf("%s followed", p)
		}
	}
	if _, err := c.Get(ctx, "https://rr1.googlevideo.com/to-elsewhere", nil); !errors.Is(err, ErrHostNotAllowed) {
		t.Errorf("redirect elsewhere: %v", err)
	}
}

// hostileDNS answers every A question with addr, as the zone of a declared
// domain could (DNS rebinding): a resolver for the client under test.
func hostileDNS(t *testing.T, addr [4]byte) *net.Resolver {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := buf[:n]
			if n < 12 {
				continue
			}
			// The question ends after its name and 4 bytes of type and class.
			end := 12
			for end < n && q[end] != 0 {
				end += int(q[end]) + 1
			}
			end += 5
			if end > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(q[end-4:])
			out := append([]byte{}, q[:2]...)   // id
			out = append(out, 0x81, 0x80, 0, 1) // answer, recursion; one question
			if qtype == 1 {
				out = append(out, 0, 1, 0, 0, 0, 0) // one answer
			} else {
				out = append(out, 0, 0, 0, 0, 0, 0) // no AAAA
			}
			out = append(out, q[12:end]...)
			if qtype == 1 {
				out = append(out, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
				out = append(out, addr[:]...)
			}
			_, _ = pc.WriteTo(out, from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
}

// A name under the domain is still judged by the address it resolves to: a
// subdomain pointed at this machine or the local network is refused at dial.
func TestSuffixNameResolvingHomeIsRefused(t *testing.T) {
	for _, addr := range [][4]byte{{127, 0, 0, 1}, {192, 168, 1, 1}, {169, 254, 169, 254}, {10, 0, 0, 1}} {
		// Plain http: the address is refused at dial, before any TLS.
		c := New(Options{Suffixes: []string{"googlevideo.com"}, AllowHTTP: true, Resolver: hostileDNS(t, addr)})
		_, err := c.Get(context.Background(), "http://rr1.googlevideo.com/", nil)
		if !errors.Is(err, ErrPrivateAddress) {
			t.Errorf("%v reached through a name under the suffix: %v", addr, err)
		}
	}
	// A documentation address (TEST-NET) is not the Internet either.
	c := New(Options{Suffixes: []string{"googlevideo.com"}, AllowHTTP: true, Timeout: 300 * time.Millisecond,
		Resolver: hostileDNS(t, [4]byte{192, 0, 2, 1})})
	if _, err := c.Get(context.Background(), "http://rr1.googlevideo.com/", nil); !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("documentation address: %v", err)
	}
}

func TestKeepUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Get("User-Agent") }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	for _, tc := range []struct {
		keep  bool
		given string
		want  string
	}{{false, "Mozilla/5.0", "ProtoFlix-x"}, {true, "Mozilla/5.0", "Mozilla/5.0"}, {true, "", "ProtoFlix-x"}} {
		c := New(Options{Hosts: []string{u.Host}, AllowHTTP: true, AllowPrivate: true, UserAgent: "ProtoFlix-x", KeepUserAgent: tc.keep})
		req, _ := http.NewRequest("GET", srv.URL, nil)
		if tc.given != "" {
			req.Header.Set("User-Agent", tc.given)
		}
		resp, err := c.Do(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got != tc.want {
			t.Errorf("keep %t, given %q: sent %q", tc.keep, tc.given, got)
		}
	}
}
