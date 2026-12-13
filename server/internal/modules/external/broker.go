package external

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/dns"
	"protoflix/server/internal/platform/outbound"
)

const (
	fetchTimeout    = 30 * time.Second
	maxHeaderBytes  = 64 << 10
	maxLogPerSecond = 20
	// maxLogBytesPerMinute: about 90 MB a day at worst, for a module that means
	// to fill the disk through its log.
	maxLogBytesPerMinute = 64 << 10
	// maxFetches at once: each can hold about 20 MB of response in memory.
	maxFetches = protocol.MaxFetches
)

// refusedHeaders are the server's to set. Those naming a client address go too (audit V1,
// 4.6): behind a proxy that trusts them, a module would pass for a device of the home, or for
// anyone. Cookie stays allowed: a module signs in to its own service with one (qBittorrent).
var refusedHeaders = []string{"Host", "Connection", "Content-Length", "Transfer-Encoding", "Upgrade", "Te", "Trailer",
	"Proxy-Authorization", "Proxy-Connection",
	"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port", "X-Real-Ip",
	"X-Client-Ip", "True-Client-Ip", "Cf-Connecting-Ip", "X-Original-Forwarded-For"}

var fetchMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// broker answers one running process of a module. It holds no account, session
// or database: a module asks for capabilities, never for anything of a person.
type broker struct {
	m       *Module
	onHello func() // once, when the program has introduced itself
	binary  func() // the program reads raw frames after an answer

	mu      sync.Mutex
	greeted bool
	logAt   time.Time
	logs    int
	byteAt  time.Time
	bytes   int
	fetches int
}

func (b *broker) handle(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method == protocol.MethodHello {
		return b.hello(params)
	}
	b.mu.Lock()
	greeted := b.greeted
	b.mu.Unlock()
	if !greeted {
		return nil, protocol.Errorf(protocol.CodeNotReady, "say hello first")
	}
	switch method {
	case protocol.MethodLog:
		return struct{}{}, b.log(params)
	case protocol.MethodFetch:
		return b.fetch(ctx, params)
	case protocol.MethodSeal, protocol.MethodOpen:
		return b.seal(method, params)
	}
	if h := b.m.handler(method); h != nil {
		return h(ctx, method, params)
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", protocol.Text(method))
}

func (b *broker) hello(params json.RawMessage) (any, error) {
	var h protocol.Hello
	if err := json.Unmarshal(params, &h); err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "hello")
	}
	d := b.m.def
	if h.Protocol != protocol.Version {
		b.m.refuse("ce module parle une autre version du protocole")
		return nil, protocol.Errorf(protocol.CodeIncompatible, "this server speaks protocol %d", protocol.Version)
	}
	switch {
	case d.IsDescribed() && (h.Engine != d.Engine.ID || (h.Module != "" && h.Module != d.ID)):
		b.m.refuse("ce programme ne se présente pas comme le moteur attendu")
		return nil, protocol.Errorf(protocol.CodeBadRequest, "this is engine %s", d.Engine.ID)
	case !d.IsDescribed() && (h.Module != d.ID || h.Engine != ""):
		b.m.refuse("ce programme ne se présente pas comme le module attendu")
		return nil, protocol.Errorf(protocol.CodeBadRequest, "this is module %s", d.ID)
	}
	b.mu.Lock()
	first := !b.greeted
	b.greeted = true
	b.mu.Unlock()
	if h.Binary && b.binary != nil {
		b.binary()
	}
	if first && b.onHello != nil {
		b.onHello()
	}
	w := protocol.Welcome{Protocol: protocol.Version, Capabilities: d.granted(), Binary: true}
	if d.IsDescribed() {
		w.Described = d.described()
	}
	return w, nil
}

// seal seals or opens a secret the module keeps, bound to the module.
func (b *broker) seal(method string, params json.RawMessage) (any, error) {
	var s protocol.Sealed
	if err := json.Unmarshal(params, &s); err != nil || len(s.Data) == 0 || len(s.Data) > protocol.MaxSealed+64 {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "a secret of 1 to %d bytes", protocol.MaxSealed)
	}
	if b.m.o.Sealer == nil {
		return nil, protocol.Errorf(protocol.CodeUnavailable, "this server keeps no secret for modules")
	}
	ad := []byte("modules/kept_secret/" + b.m.def.ID)
	var out []byte
	var err error
	if method == protocol.MethodSeal {
		if len(s.Data) > protocol.MaxSealed {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "a secret of %d bytes at most", protocol.MaxSealed)
		}
		out, err = b.m.o.Sealer.Seal(s.Data, ad)
	} else {
		out, err = b.m.o.Sealer.Open(s.Data, ad)
	}
	if err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "this secret cannot be opened")
	}
	return protocol.Sealed{Data: out}, nil
}

// log passes lines on, within a limit: a module cannot fill the server's disk
// through its log. Lines over the limit are dropped.
func (b *broker) log(params json.RawMessage) error {
	var e protocol.LogEntry
	if err := json.Unmarshal(params, &e); err != nil {
		return protocol.Errorf(protocol.CodeBadRequest, "log entry")
	}
	now := time.Now()
	b.mu.Lock()
	if now.Sub(b.logAt) >= time.Second {
		b.logAt, b.logs = now, 0
	}
	if now.Sub(b.byteAt) >= time.Minute {
		b.byteAt, b.bytes = now, 0
	}
	text := protocol.Text(e.Message)
	b.logs++
	b.bytes += len(text)
	over := b.logs > maxLogPerSecond || b.bytes > maxLogBytesPerMinute
	b.mu.Unlock()
	if over {
		return nil
	}
	level := slog.LevelInfo
	switch e.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	b.m.log.Log(context.Background(), level, "module: "+text)
	return nil
}

func (b *broker) fetch(ctx context.Context, params json.RawMessage) (any, error) {
	if b.m.def.Capabilities.NetworkConfigured == nil && b.m.client == nil && b.m.o.FetchClient == nil {
		return nil, protocol.Errorf(protocol.CodeForbidden, "this module has not declared any host")
	}
	b.mu.Lock()
	if b.fetches >= maxFetches {
		b.mu.Unlock()
		return nil, protocol.Errorf(protocol.CodeBusy, "%d calls to the network at once at most", maxFetches)
	}
	b.fetches++
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.fetches--
		b.mu.Unlock()
	}()
	var in protocol.FetchRequest
	if err := json.Unmarshal(params, &in); err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "fetch request")
	}
	if !slices.Contains(fetchMethods, in.Method) {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "method refused")
	}
	if len(in.Body) > protocol.MaxFetchRequest {
		return nil, protocol.Errorf(protocol.CodeTooLarge, "request body over %d bytes", protocol.MaxFetchRequest)
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, in.Method, in.URL, bytes.NewReader(in.Body))
	if err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "bad url")
	}
	client, restricted := b.m.fetchClient(req.URL)
	if client == nil {
		return nil, protocol.Errorf(protocol.CodeHostRefused, "host refused")
	}
	// A declared name is a service, not every port of the machine.
	if restricted {
		if p := req.URL.Port(); p != "" && p != "443" {
			return nil, protocol.Errorf(protocol.CodeHostRefused, "port refused")
		}
	}
	size := 0
	for k, vs := range in.Headers {
		canon := http.CanonicalHeaderKey(k)
		if slices.Contains(refusedHeaders, canon) || strings.HasPrefix(canon, "Proxy-") {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "header %s refused", protocol.Text(canon))
		}
		for _, v := range vs {
			size += len(k) + len(v)
			req.Header.Add(canon, v)
		}
	}
	if size > maxHeaderBytes {
		return nil, protocol.Errorf(protocol.CodeTooLarge, "headers too large")
	}
	resp, err := client.Do(ctx, req)
	if err != nil {
		if dns.LoopsBack(ctx, req.URL.Hostname()) {
			return nil, protocol.Errorf(protocol.CodeUnavailable, "le DNS de ce serveur bloque ou détourne ce site, choisissez-en un autre avec PROTOFLIX_DNS")
		}
		if errors.Is(err, outbound.ErrHostNotAllowed) || errors.Is(err, outbound.ErrPrivateAddress) {
			return nil, protocol.Errorf(protocol.CodeHostRefused, "host refused")
		}
		// Not the text: it may name an internal address the module has no business learning.
		return nil, protocol.Errorf(protocol.CodeUnavailable, "the host could not be reached")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxFetchBody+1))
	if err != nil {
		return nil, protocol.Errorf(protocol.CodeUnavailable, "the response could not be read")
	}
	if len(body) > protocol.MaxFetchBody {
		return nil, protocol.Errorf(protocol.CodeTooLarge, "response over %d bytes", protocol.MaxFetchBody)
	}
	return protocol.FetchResponse{Status: resp.StatusCode, Headers: resp.Header, Body: body}, nil
}
