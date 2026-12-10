package external

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/outbound"
)

func suffixManifest(host string) string {
	return strings.Replace(goodManifest, `"api.example.org"`, `"`+host+`"`, 1)
}

func TestSuffixHostsInTheManifest(t *testing.T) {
	for _, ok := range []string{"*.googlevideo.com", "*.example.org", "*.b.example.org", "*.xn--bcher-kva.ch", "*.foo.github.io", "*.example.co.uk"} {
		if _, err := ParseDefinition(strings.NewReader(suffixManifest(ok))); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"*.com", "*.co.uk", "*.github.io", "*.blogspot.com", // public suffixes: anyone may hold a name there
		"*", "*.", "*.*.example.org", "a.*.example.org", "*example.org", "**.example.org",
		"*.Example.org", "*.exämple.org", "*.example.org.", "*.-a.example.org", "*.example.org:443",
		"*.1.2.3.4", "*.localhost", "*.lan", "*.192.168.1.1",
	} {
		if _, err := ParseDefinition(strings.NewReader(suffixManifest(bad))); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	d, err := ParseDefinition(strings.NewReader(strings.Replace(goodManifest, `{"host": "api.example.org", "why": "the API"}`,
		`{"host": "api.example.org", "why": "the API"}, {"host": "*.googlevideo.com", "why": "the sound"}`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if h := d.hosts(); len(h) != 1 || h[0] != "api.example.org" {
		t.Errorf("hosts %v", h)
	}
	if s := d.suffixes(); len(s) != 1 || s[0] != "googlevideo.com" {
		t.Errorf("suffixes %v", s)
	}
	for h, want := range map[string]bool{"api.example.org": true, "API.example.org": true, "rr1.googlevideo.com": true,
		"googlevideo.com": false, "x.api.example.org": false, "rr1.googlevideo.com.": false, "evilgooglevideo.com": false} {
		if d.declares(h) != want {
			t.Errorf("declares(%s) = %t", h, !want)
		}
	}
	// Shown to the administrator as written, with its reason.
	man := d.Manifest(t.TempDir())
	if len(man.Network) != 2 || man.Network[1].Host != "*.googlevideo.com" || man.Network[1].Why != "the sound" {
		t.Errorf("shown as %+v", man.Network)
	}
}

// The client a module gets is built with its suffixes: no test client here.
func TestModuleClientChecksSuffixes(t *testing.T) {
	d, err := ParseDefinition(strings.NewReader(suffixManifest("*.example.org")))
	if err != nil {
		t.Fatal(err)
	}
	m := New(d, t.TempDir(), Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // a name allowed goes no further than the dial
	for raw, refused := range map[string]bool{"https://a.example.org/": false, "https://example.org/": true,
		"https://a.example.org.evil.net/": true, "https://127.0.0.1/": true, "https://a.exаmple.org/": true} {
		u, _ := url.Parse(raw)
		client, _ := m.fetchClient(u)
		req, _ := http.NewRequest("GET", raw, nil)
		_, err := client.Do(ctx, req)
		if got := errors.Is(err, outbound.ErrHostNotAllowed); got != refused {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

// Through the broker: names under the suffix, on port 443 only, redirects
// judged again, and the module's own User-Agent kept.
func TestFetchUnderASuffix(t *testing.T) {
	var ua, asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, "https://example.org.evil.net/", http.StatusFound)
		case "/sibling":
			http.Redirect(w, r, "https://b.example.org/end", http.StatusFound)
		default:
			ua, asked = r.Header.Get("User-Agent"), r.Header.Get("X-Asked-Host")
			_, _ = w.Write([]byte("sound"))
		}
	}))
	defer srv.Close()
	c := outbound.New(outbound.Options{Suffixes: []string{"example.org"}, RoundTripper: toTestServer{srv}, KeepUserAgent: true, UserAgent: "ProtoFlix-module/test.good"})
	s := openSession(t, suffixManifest("*.example.org"), Options{FetchClient: c})
	s.hello()
	r, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: "https://rr1---sn-x.example.org/a", Headers: map[string][]string{"User-Agent": {"Mozilla/5.0 (TV)"}}})
	if err != nil || string(r.Body) != "sound" || ua != "Mozilla/5.0 (TV)" || asked != "rr1---sn-x.example.org" {
		t.Fatalf("fetch: %q %v, ua %q, host %q", r.Body, err, ua, asked)
	}
	if r, err = fetch(s, protocol.FetchRequest{Method: "GET", URL: "https://a.example.org/sibling"}); err != nil || asked != "b.example.org" {
		t.Errorf("redirect to a sibling: %v, %q", err, asked)
	}
	for _, u := range []string{"https://a.example.org/away", "https://example.org/", "https://a.example.org.evil.net/",
		"http://a.example.org/", "https://a.example.org:8443/", "https://93.184.215.14/", "https://a.exаmple.org/"} {
		if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: u}); err == nil {
			t.Errorf("%s went through", u)
		}
	}
}

type toTestServer struct{ srv *httptest.Server }

func (t toTestServer) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(t.srv.URL)
	r2 := r.Clone(r.Context())
	r2.URL.Scheme, r2.URL.Host = u.Scheme, u.Host
	r2.Header.Set("X-Asked-Host", r.URL.Host)
	return http.DefaultTransport.RoundTrip(r2)
}
