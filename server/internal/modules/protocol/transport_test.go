package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An http.Client of a module, over net.fetch: what it sends, what comes back
// (as raw bytes), cookies kept by the module's jar, refusals as errors.
func TestFetchTransport(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	var busy atomic.Int32
	var got FetchRequest
	server := NewPeer(a, func(_ context.Context, method string, params json.RawMessage) (any, error) {
		var in FetchRequest
		_ = json.Unmarshal(params, &in)
		switch {
		case strings.HasSuffix(in.URL, "/busy") && busy.Add(1) < 3:
			return nil, Errorf(CodeBusy, "later")
		case strings.HasSuffix(in.URL, "/refused"):
			return nil, Errorf(CodeHostRefused, "host refused")
		}
		got = in
		return FetchResponse{Status: 200, Headers: map[string][]string{"Set-Cookie": {"k=v; Path=/"}, "x-thing": {"1"}},
			Body: bytes.Repeat([]byte{0xff, 0}, 3<<20)}, nil
	})
	module := NewPeer(b, func(context.Context, string, json.RawMessage) (any, error) { return nil, nil })
	server.AllowBinary() // the module reads raw frames, as Serve says
	go server.Run(context.Background())
	go module.Run(context.Background())

	tr := &FetchTransport{}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Transport: tr, Jar: jar, Timeout: 5 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, _ := http.NewRequest("POST", "https://music.example.org/a", strings.NewReader("in"))
		req.Header.Set("User-Agent", "Mozilla/5.0 (TV)")
		res, err := c.Do(req) // waits for Use
		if err != nil {
			t.Error(err)
			return
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || len(body) != 6<<20 || res.Header.Get("X-Thing") != "1" {
			t.Errorf("response %d, %d bytes, %v", res.StatusCode, len(body), res.Header)
		}
	}()
	time.Sleep(50 * time.Millisecond)
	tr.Use(module)
	<-done
	if got.Method != "POST" || string(got.Body) != "in" || got.Headers["User-Agent"][0] != "Mozilla/5.0 (TV)" {
		t.Errorf("sent %+v", got)
	}
	// The cookie set by the first answer goes with the next request.
	if _, err := c.Get("https://music.example.org/b"); err != nil || got.Headers["Cookie"][0] != "k=v" {
		t.Errorf("cookie: %v %v", err, got.Headers)
	}
	if _, err := c.Get("https://music.example.org/busy"); err != nil {
		t.Errorf("busy not retried: %v", err)
	}
	if _, err := c.Get("https://evil.example.org/refused"); err == nil || !strings.Contains(err.Error(), CodeHostRefused) {
		t.Errorf("refusal: %v", err)
	}
	big, _ := http.NewRequest("POST", "https://music.example.org/a", bytes.NewReader(make([]byte, MaxFetchRequest+1)))
	if _, err := c.Do(big); err == nil {
		t.Error("body over the limit sent")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	late, _ := http.NewRequestWithContext(ctx, "GET", "https://music.example.org/a", nil)
	if _, err := (&FetchTransport{}).RoundTrip(late); err == nil {
		t.Error("a transport without conversation answered")
	}
}
