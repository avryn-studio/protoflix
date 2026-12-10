package protocol

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// MaxFetches is how many net.fetch calls of one module the server runs at once:
// beyond it, it answers busy.
const MaxFetches = 4

// FetchTransport is an http.RoundTripper over net.fetch, for a module written
// in Go that keeps its own http.Client (a cookie jar, its headers, its retries)
// and has no socket: the server makes each request, under its checks
// (declared hosts or suffixes, https, no local address, redirects judged and
// followed by the server). Its limits hold: a request body of MaxFetchRequest,
// a response of MaxFetchBody, read whole (ask by ranges for more), 30 s.
//
// Requests made before Use wait for it, or for their context.
type FetchTransport struct {
	once  sync.Once
	ready chan struct{}
	slots chan struct{}
	mu    sync.Mutex
	peer  *Peer
}

func (t *FetchTransport) init() {
	t.once.Do(func() {
		t.ready = make(chan struct{})
		t.slots = make(chan struct{}, MaxFetches)
	})
}

// Use gives the transport the conversation with the server, once Serve has it.
func (t *FetchTransport) Use(p *Peer) {
	t.init()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.peer == nil {
		t.peer = p
		close(t.ready)
	}
}

// fetchRefused are the headers the server sets or refuses: an http.Client may
// add some of them by itself.
var fetchRefused = []string{"Host", "Connection", "Content-Length", "Transfer-Encoding", "Upgrade", "Te", "Trailer", "Proxy-Connection"}

// RoundTrip sends req through net.fetch.
func (t *FetchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.init()
	ctx := req.Context()
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(io.LimitReader(req.Body, MaxFetchRequest+1))
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		if len(b) > MaxFetchRequest {
			return nil, fmt.Errorf("net.fetch: request body over %d bytes", MaxFetchRequest)
		}
		body = b
	}
	headers := map[string][]string{}
	for k, vs := range req.Header {
		if !slices.Contains(fetchRefused, http.CanonicalHeaderKey(k)) && !strings.HasPrefix(http.CanonicalHeaderKey(k), "Proxy-") {
			headers[k] = vs
		}
	}
	select {
	case <-t.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	t.mu.Lock()
	p := t.peer
	t.mu.Unlock()
	select {
	case t.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-t.slots }()
	in := FetchRequest{Method: req.Method, URL: req.URL.String(), Headers: headers, Body: body}
	var r FetchResponse
	for wait := 100 * time.Millisecond; ; wait *= 2 {
		err := p.Call(ctx, MethodFetch, in, &r)
		if err == nil {
			break
		}
		// Busy: another part of the module holds the server's slots for a moment.
		if !IsCode(err, CodeBusy) || wait > 3*time.Second {
			var e *Error
			if errors.As(err, &e) {
				return nil, fmt.Errorf("net.fetch: %s: %s", e.Code, e.Message)
			}
			return nil, fmt.Errorf("net.fetch: %w", err)
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	h := http.Header{}
	for k, vs := range r.Headers {
		h[http.CanonicalHeaderKey(k)] = vs
	}
	return &http.Response{Status: fmt.Sprintf("%d %s", r.Status, http.StatusText(r.Status)), StatusCode: r.Status,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: h, Body: io.NopCloser(bytes.NewReader(r.Body)),
		ContentLength: int64(len(r.Body)), Request: req}, nil
}
