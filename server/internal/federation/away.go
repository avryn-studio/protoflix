package federation

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/net/quic"

	"protoflix/server/internal/federation/meet"
)

// The apps' way home through the boxes (ADR 0067). The server announces, with
// its links' tokens, one token per device of the apps (TV, phone), made of
// the hash of the device's secret it already keeps; the device announces the
// same, is introduced, probes, and opens a QUIC connection here itself, with
// the key it draws from that secret. Each stream carries an HTTP/1.1
// connection to the API, as if the app had come over TLS from outside.

type viaAwayKey struct{}

// ViaAway tells whether a request came over an app's way through the boxes: from a device proven by its own key
// (mutual TLS), never from a browser, so the checks against cross-site requests do not apply to it.
func ViaAway(ctx context.Context) bool { v, _ := ctx.Value(viaAwayKey{}).(bool); return v }

// AppDevices lists the SHA-256 of the secrets of the apps' devices to announce.
type AppDevices func(ctx context.Context) ([][]byte, error)

type away struct {
	mu      sync.Mutex
	handler http.Handler
	keys    map[string]bool       // the devices announced, by their QUIC key
	conns   map[string]*quic.Conn // one way per device
}

// AwayState is what an app needs to come home through the boxes: whether the
// meeting point is on here, and where it is.
type AwayState struct {
	On   bool   `json:"on"`
	Meet string `json:"meet,omitempty"`
}

// Away says whether the apps can come home through the boxes, and by which
// meeting point.
func (s *Service) Away() AwayState {
	p := s.punch
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.on {
		return AwayState{}
	}
	return AwayState{On: true, Meet: p.addr}
}

// SetAppHandler gives the API's handler, which serves the apps' ways through
// the boxes. Until then, none is taken.
func (s *Service) SetAppHandler(h http.Handler) {
	s.punch.apps.mu.Lock()
	s.punch.apps.handler = h
	s.punch.apps.mu.Unlock()
}

// appTokens adds the devices' tokens to those announced, and says the keys
// they may connect with.
func (p *puncher) appTokens(ctx context.Context, hours []int64, tokens map[meet.Token]tokenInfo) map[string]bool {
	keys := map[string]bool{}
	p.apps.mu.Lock()
	ready := p.apps.handler != nil
	p.apps.mu.Unlock()
	if p.s.o.AppDevices == nil || !ready {
		return keys
	}
	hashes, err := p.s.o.AppDevices(ctx)
	if err != nil {
		p.s.log.WarnContext(ctx, "federation: devices of the apps not listed", slog.Any("error", err))
		return keys
	}
	for _, h := range hashes {
		for _, hr := range hours {
			tokens[meet.AppToken(h, hr)] = tokenInfo{app: true}
		}
		keys[string(meet.AppKey(h).Public().(ed25519.PublicKey))] = true
	}
	return keys
}

// acceptApp takes the way a device opened, if its key is one announced.
func (p *puncher) acceptApp(qc *quic.Conn, key []byte) {
	p.mu.Lock()
	known := p.apps.keys[string(key)]
	p.mu.Unlock()
	p.apps.mu.Lock()
	h := p.apps.handler
	if !known || h == nil {
		p.apps.mu.Unlock()
		qc.Abort(errors.New("not introduced"))
		return
	}
	if p.apps.conns == nil {
		p.apps.conns = map[string]*quic.Conn{}
	}
	old := p.apps.conns[string(key)]
	p.apps.conns[string(key)] = qc
	p.apps.mu.Unlock()
	if old != nil {
		old.Abort(nil) // the device came again: another network, or the app restarted
	}
	cs := qc.ConnectionState()
	ln := newChanListener()
	srv := &http.Server{
		// The request came over TLS 1.3, to the key the app pinned: it counts as HTTPS. Its address is
		// the one QUIC sees, from outside: the rules of remote access apply.
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.TLS = &cs
			h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), viaAwayKey{}, true)))
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	go func() { _ = srv.Serve(ln) }()
	go func() {
		ctx := context.Background()
		for {
			st, err := qc.AcceptStream(ctx)
			if err != nil {
				return
			}
			if !ln.push(newStreamConn(st, qc)) {
				st.Reset(0)
				return
			}
		}
	}()
	p.s.log.Info("federation: an app came through the boxes", slog.String("address", qc.RemoteAddr().String()))
	go func() {
		werr := qc.Wait(context.Background())
		p.s.log.Info("federation: an app's way through the boxes closed", slog.Any("reason", werr))
		p.apps.mu.Lock()
		if p.apps.conns[string(key)] == qc {
			delete(p.apps.conns, string(key))
		}
		p.apps.mu.Unlock()
		srv.Close()
		ln.Close()
	}()
}

// dropApps closes the ways of the devices no longer announced (revoked, or
// the meeting point turned off).
func (p *puncher) dropApps(keep map[string]bool) {
	p.apps.mu.Lock()
	var gone []*quic.Conn
	for k, qc := range p.apps.conns {
		if !keep[k] {
			gone = append(gone, qc)
			delete(p.apps.conns, k)
		}
	}
	p.apps.mu.Unlock()
	for _, qc := range gone {
		qc.Abort(nil)
	}
}
