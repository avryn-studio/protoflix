package outbound

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Over HTTP/2 one client's requests share a TCP connection; clients apart
// each have theirs, under the same rules.
func TestApartHasItsOwnConnection(t *testing.T) {
	var mu sync.Mutex
	from := map[string]bool{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("%s, want HTTP/2", r.Proto)
		}
		mu.Lock()
		from[r.RemoteAddr] = true
		mu.Unlock()
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	trust := func(c *Client) *Client {
		c.http.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		return c
	}
	get := func(c *Client) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		resp, err := c.Do(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	c := trust(New(Options{AnyHost: true, AllowPrivate: true, Stream: true}))
	get(c)
	get(c)
	if len(from) != 1 {
		t.Fatalf("%d connections for one client", len(from))
	}
	a, b := trust(c.Apart()), trust(c.Apart())
	get(a)
	get(b)
	if len(from) != 3 {
		t.Fatalf("%d connections, want 3", len(from))
	}
	a.CloseIdle()
	get(a)
	if len(from) != 4 {
		t.Fatalf("%d connections, want a fourth once closed", len(from))
	}
	strict := New(Options{Hosts: []string{"example.org"}}).Apart()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	if resp, err := strict.Do(context.Background(), req); err == nil {
		resp.Body.Close()
		t.Fatal("a client apart forgot its rules")
	}
}
