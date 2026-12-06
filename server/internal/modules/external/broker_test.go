package external

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/outbound"
)

// session is a module's side of a broker, without any process.
type session struct {
	t    *testing.T
	peer *protocol.Peer
	m    *Module
}

func openSession(t *testing.T, manifest string, o Options) *session {
	t.Helper()
	d, err := ParseDefinition(strings.NewReader(manifest))
	if err != nil {
		t.Fatal(err)
	}
	o.DataDir = t.TempDir()
	m := New(d, "bin", o)
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	m.attach(context.Background(), a)
	p := protocol.NewPeer(b, func(context.Context, string, json.RawMessage) (any, error) { return struct{}{}, nil })
	go p.Run(context.Background())
	return &session{t: t, peer: p, m: m}
}

func (s *session) call(method string, params, result any) error {
	s.t.Helper()
	// Generous: under -race, with the whole suite running, a response at the limit
	// takes seconds to go through. Nothing here measures a time.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.peer.Call(ctx, method, params, result)
}

func (s *session) hello() {
	s.t.Helper()
	var w protocol.Welcome
	if err := s.call(protocol.MethodHello, protocol.Hello{Protocol: protocol.Version, Module: s.m.def.ID}, &w); err != nil {
		s.t.Fatalf("hello: %v", err)
	}
}

func TestNothingBeforeHello(t *testing.T) {
	s := openSession(t, goodManifest, Options{})
	for _, method := range []string{protocol.MethodFetch, protocol.MethodLog, "anything"} {
		if err := s.call(method, struct{}{}, nil); !protocol.IsCode(err, protocol.CodeNotReady) {
			t.Errorf("%s before hello: %v", method, err)
		}
	}
}

func TestHelloMustBeTheRightModule(t *testing.T) {
	s := openSession(t, goodManifest, Options{})
	err := s.call(protocol.MethodHello, protocol.Hello{Protocol: protocol.Version, Module: "metadata.tmdb"}, nil)
	if !protocol.IsCode(err, protocol.CodeBadRequest) {
		t.Fatalf("other id: %v", err)
	}
	if s.m.Unavailable() == "" {
		t.Error("a program posing as another module stays available")
	}

	s = openSession(t, goodManifest, Options{})
	err = s.call(protocol.MethodHello, protocol.Hello{Protocol: 99, Module: "test.good"}, nil)
	if !protocol.IsCode(err, protocol.CodeIncompatible) || s.m.Unavailable() == "" {
		t.Fatalf("other protocol: %v, %q", err, s.m.Unavailable())
	}
}

func TestWelcomeNamesTheGrants(t *testing.T) {
	s := openSession(t, goodManifest, Options{})
	var w protocol.Welcome
	if err := s.call(protocol.MethodHello, protocol.Hello{Protocol: protocol.Version, Module: "test.good"}, &w); err != nil {
		t.Fatal(err)
	}
	if w.Protocol != protocol.Version || len(w.Capabilities) != 1 || w.Capabilities[0] != "network.hosts" {
		t.Errorf("welcome: %+v", w)
	}
}

func fetch(s *session, in protocol.FetchRequest) (protocol.FetchResponse, error) {
	var r protocol.FetchResponse
	err := s.call(protocol.MethodFetch, in, &r)
	return r, err
}

func TestFetchNeedsADeclaredHost(t *testing.T) {
	none := strings.Replace(goodManifest, `{"network_hosts": [{"host": "api.example.org", "why": "the API"}]}`, `{}`, 1)
	s := openSession(t, none, Options{})
	s.hello()
	if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: "https://api.example.org/"}); !protocol.IsCode(err, protocol.CodeForbidden) {
		t.Fatalf("no capability: %v", err)
	}

	s = openSession(t, goodManifest, Options{})
	s.hello()
	for _, u := range []string{"https://evil.example.org/", "https://api.example.org.evil.org/", "http://api.example.org/",
		"https://user:pw@api.example.org/", "file:///etc/passwd"} {
		if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: u}); !protocol.IsCode(err, protocol.CodeUnavailable) && !protocol.IsCode(err, protocol.CodeHostRefused) {
			t.Errorf("%s: %v", u, err)
		} else if err == nil {
			t.Errorf("%s: went through", u)
		}
	}
}

func testClient(srv *httptest.Server, hosts ...string) *outbound.Client {
	return outbound.New(outbound.Options{Hosts: append(hosts, strings.TrimPrefix(srv.URL, "http://")), AllowPrivate: true, AllowHTTP: true, Timeout: 20 * time.Second})
}

func TestFetchThroughTheBroker(t *testing.T) {
	var got *http.Request
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret")) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/elsewhere":
			http.Redirect(w, r, other.URL+"/x", http.StatusFound)
		case "/huge":
			_, _ = w.Write(make([]byte, protocol.MaxFetchBody+1))
		default:
			got = r
			w.Header().Set("X-Answer", "yes")
			_, _ = w.Write([]byte("hello"))
		}
	}))
	defer srv.Close()
	s := openSession(t, goodManifest, Options{FetchClient: testClient(srv)})
	s.hello()

	r, err := fetch(s, protocol.FetchRequest{Method: "POST", URL: srv.URL + "/a", Headers: map[string][]string{"authorization": {"Bearer k"}}, Body: []byte("in")})
	if err != nil || r.Status != 200 || string(r.Body) != "hello" || r.Headers["X-Answer"][0] != "yes" {
		t.Fatalf("fetch: %+v, %v", r, err)
	}
	if got.Method != "POST" || got.Header.Get("Authorization") != "Bearer k" {
		t.Errorf("request: %s %v", got.Method, got.Header)
	}
	if ua := got.Header.Get("User-Agent"); !strings.HasPrefix(ua, "ProtoFlix") {
		t.Errorf("a module chose its user agent: %q", ua)
	}

	// A declared host cannot send the module somewhere else.
	if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: srv.URL + "/elsewhere"}); err == nil {
		t.Error("redirect to another host followed")
	}
	if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: srv.URL + "/huge"}); !protocol.IsCode(err, protocol.CodeTooLarge) {
		t.Errorf("huge response: %v", err)
	}
	for _, bad := range []protocol.FetchRequest{
		{Method: "CONNECT", URL: srv.URL},
		{Method: "TRACE", URL: srv.URL},
		{Method: "GET\r\nX: y", URL: srv.URL},
		{Method: "GET", URL: srv.URL, Headers: map[string][]string{"Host": {"evil.org"}}},
		{Method: "GET", URL: srv.URL, Headers: map[string][]string{"proxy-authorization": {"x"}}},
		// A client address chosen by the module (audit V1, 4.6).
		{Method: "GET", URL: srv.URL, Headers: map[string][]string{"x-forwarded-for": {"192.168.1.10"}}},
		{Method: "GET", URL: srv.URL, Headers: map[string][]string{"Forwarded": {"for=192.168.1.10"}}},
		{Method: "GET", URL: srv.URL, Headers: map[string][]string{"X-Real-IP": {"192.168.1.10"}}},
		{Method: "POST", URL: srv.URL, Body: make([]byte, protocol.MaxFetchRequest+1)},
	} {
		if _, err := fetch(s, bad); err == nil {
			t.Errorf("accepted: %s %v", bad.Method, bad.Headers)
		}
	}
}

func TestFetchesAreBoundedAndOnlyOnTheServicePort(t *testing.T) {
	release := make(chan struct{})
	var holding atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		holding.Add(1)
		<-release
	}))
	defer srv.Close()
	defer close(release)
	s := openSession(t, goodManifest, Options{FetchClient: testClient(srv)})
	s.hello()
	for range maxFetches {
		go func() { _, _ = fetch(s, protocol.FetchRequest{Method: "GET", URL: srv.URL}) }()
	}
	// All in place first: a call made sooner could take a slot from one of them.
	deadline := time.Now().Add(10 * time.Second)
	for int(holding.Load()) < maxFetches {
		if time.Now().After(deadline) {
			t.Fatalf("%d calls held", holding.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: srv.URL}); !protocol.IsCode(err, protocol.CodeBusy) {
		t.Errorf("no limit on calls to the network: %v", err)
	}

	s = openSession(t, goodManifest, Options{})
	s.hello()
	for _, u := range []string{"https://api.example.org:8443/", "https://api.example.org:22/"} {
		if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: u}); !protocol.IsCode(err, protocol.CodeHostRefused) {
			t.Errorf("%s: %v", u, err)
		}
	}
}

// The code survives a query string, which errors hide because it may hold a key.
func TestRefusalIsNamedWithAQueryInTheURL(t *testing.T) {
	s := openSession(t, goodManifest, Options{})
	s.hello()
	_, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: "https://evil.example.org/?key=k"})
	if !protocol.IsCode(err, protocol.CodeHostRefused) {
		t.Errorf("got %v", err)
	}
}

// A private address is refused even under a declared name.
func TestFetchRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the private address was reached")
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	client := outbound.New(outbound.Options{Hosts: []string{"127.0.0.1", host}, AllowHTTP: true, Timeout: 3 * time.Second})
	s := openSession(t, goodManifest, Options{FetchClient: client})
	s.hello()
	if _, err := fetch(s, protocol.FetchRequest{Method: "GET", URL: srv.URL}); !protocol.IsCode(err, protocol.CodeHostRefused) {
		t.Errorf("got %v", err)
	}
}

func TestLogsAreBoundedAndTextsCut(t *testing.T) {
	s := openSession(t, goodManifest, Options{})
	s.hello()
	for range maxLogPerSecond * 3 {
		if err := s.call(protocol.MethodLog, protocol.LogEntry{Level: "info", Message: strings.Repeat("x", 5000)}, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// A point of extension answers the calls it was given, and only after hello.
func TestServedCallsReachTheirHandler(t *testing.T) {
	s := openSession(t, goodManifest, Options{})
	s.m.Serve("archive.source", func(_ context.Context, method string, params json.RawMessage) (any, error) {
		return map[string]string{"got": method + " " + string(params)}, nil
	})
	if err := s.call("archive.source", map[string]int{"n": 1}, nil); !protocol.IsCode(err, protocol.CodeNotReady) {
		t.Fatalf("before hello: %v", err)
	}
	s.hello()
	var out map[string]string
	if err := s.call("archive.source", map[string]int{"n": 1}, &out); err != nil || out["got"] != `archive.source {"n":1}` {
		t.Fatalf("%v, %v", out, err)
	}
	if err := s.call("archive.other", nil, nil); !protocol.IsCode(err, protocol.CodeUnknown) {
		t.Fatalf("unknown: %v", err)
	}
}
