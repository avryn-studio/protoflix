package federation

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/id"
)

// The reverse connection (ADR 0050, §7): a server nobody can reach from
// outside (a box without an open port) opens connections itself to the
// servers it is linked to, and keeps a few waiting. The other server sends
// its requests through them, signed as ever: the tunnel only carries them.
// Both servers do it on every link, so whichever side can be reached, the
// link works; neither side needs a relay.
//
//	A ──GET /peer/tunnel, Upgrade: protoflix-tunnel/1, signed──▶ B
//	A ◀── 101, then the connection turns round: B writes requests, A answers
const (
	tunnelProtocol = "protoflix-tunnel/1"
	// tunnelSpare: connections kept waiting per link; one more is opened as
	// soon as one carries a request.
	tunnelSpare = 2
	// tunnelMax bounds the connections per link, either side.
	tunnelMax = 16
	// tunnelWait: how long a request waits for a connection of the tunnel
	// before the direct addresses are tried.
	tunnelWait = 3 * time.Second
)

// ---------- Receiving side: the connections another server opened ----------

type tunnelIn struct {
	conns  chan net.Conn
	client *http.Client
	// taken: connections the transport holds (carrying a request, or idle
	// between two): with those waiting, never more than tunnelMax.
	taken atomic.Int32
}

// full: no room for one more connection of the other server.
func (ti *tunnelIn) full() bool { return len(ti.conns)+int(ti.taken.Load()) >= tunnelMax }

// takenConn counts a connection out of the waiting ones until it closes.
type takenConn struct {
	net.Conn
	ti   *tunnelIn
	once sync.Once
}

func (c *takenConn) Close() error {
	c.once.Do(func() { c.ti.taken.Add(-1) })
	return c.Conn.Close()
}

type tunnels struct {
	mu sync.Mutex
	in map[id.ID]*tunnelIn
}

func (t *tunnels) get(linkID id.ID) *tunnelIn {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.in[linkID]
}

func (t *tunnels) ensure(linkID id.ID) *tunnelIn {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ti := t.in[linkID]; ti != nil {
		return ti
	}
	ti := &tunnelIn{conns: make(chan net.Conn, tunnelMax)}
	ti.client = &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			wait, cancel := context.WithTimeout(ctx, tunnelWait)
			defer cancel()
			select {
			case c := <-ti.conns:
				ti.taken.Add(1)
				return &takenConn{Conn: c, ti: ti}, nil
			case <-wait.Done():
				return nil, ErrUnreachable
			}
		},
		MaxIdleConnsPerHost: tunnelMax,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  true,
		// Never HTTP/2: the tunnel is one plain connection.
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{},
	}}
	if t.in == nil {
		t.in = map[id.ID]*tunnelIn{}
	}
	t.in[linkID] = ti
	return ti
}

// drop forgets a link's connections (the link is undone, or they failed).
func (t *tunnels) drop(linkID id.ID) {
	t.mu.Lock()
	ti := t.in[linkID]
	delete(t.in, linkID)
	t.mu.Unlock()
	if ti == nil {
		return
	}
	for {
		select {
		case c := <-ti.conns:
			c.Close()
		default:
			ti.client.CloseIdleConnections()
			return
		}
	}
}

// handleTunnel takes a connection the other server opened, and keeps it for
// the requests this server sends to it.
func (s *Service) handleTunnel(w http.ResponseWriter, r *http.Request, c *peerCall) {
	if r.Header.Get("Upgrade") != tunnelProtocol {
		writePeerError(w, ErrInvalid("expected an upgrade to "+tunnelProtocol))
		return
	}
	ti := s.tunnels.ensure(c.link.ID)
	if ti.full() {
		writePeerError(w, ErrRateLimited)
		return
	}
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		writePeerError(w, err)
		return
	}
	_ = conn.SetDeadline(time.Time{}) // the server's read timeout no longer applies
	// Signed, for the request's nonce: the server opening it knows it is
	// this one that takes the connection, not whoever answers at an address.
	sig := http.Header{}
	SignAnswer(sig, s.key, c.nonce, nil)
	if _, err := brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + tunnelProtocol + "\r\n" +
		HeaderSignature + ": " + sig.Get(HeaderSignature) + "\r\n\r\n"); err != nil || brw.Flush() != nil {
		conn.Close()
		return
	}
	var nc net.Conn = conn
	if brw.Reader.Buffered() > 0 {
		nc = &bufferedConn{Conn: conn, r: brw.Reader}
	}
	select {
	case ti.conns <- nc:
	default:
		nc.Close()
	}
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// ---------- Opening side: connections to the other server, served here ----------

type tunnelOut struct {
	link   id.ID
	ln     *chanListener
	srv    *http.Server
	mu     sync.Mutex
	spare  int // opened, not used yet
	total  int
	wake   chan struct{}
	cancel context.CancelFunc
}

// RunTunnels keeps connections open to every linked server, until ctx ends.
func (s *Service) RunTunnels(ctx context.Context) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		s.syncTunnels(ctx)
		select {
		case <-ctx.Done():
			s.mu.Lock()
			for _, o := range s.out {
				o.stop()
			}
			s.mu.Unlock()
			return
		case <-t.C:
		case <-s.tunnelsChanged:
		}
	}
}

// syncTunnels starts the tunnels of the active links, stops the others.
func (s *Service) syncTunnels(ctx context.Context) {
	links, err := s.store.Links(ctx, nil)
	if err != nil {
		return
	}
	want := map[id.ID]bool{}
	for _, l := range links {
		if l.State == StateActive && l.PeerLinkID != (id.ID{}) && len(l.Addresses) > 0 {
			want[l.ID] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for linkID, o := range s.out {
		if !want[linkID] {
			o.stop()
			delete(s.out, linkID)
		}
	}
	for linkID := range want {
		if _, ok := s.out[linkID]; ok {
			continue
		}
		o := &tunnelOut{link: linkID, ln: newChanListener(), wake: make(chan struct{}, 1)}
		o.srv = &http.Server{Handler: s.PeerHandler(), ReadHeaderTimeout: 0, ErrorLog: nil}
		octx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		o.cancel = cancel
		s.out[linkID] = o
		go func() { _ = o.srv.Serve(o.ln) }()
		go s.keepTunnel(octx, o)
	}
}

// tunnelsNow re-reads the links at once (one made, undone, suspended).
func (s *Service) tunnelsNow() {
	select {
	case s.tunnelsChanged <- struct{}{}:
	default:
	}
}

func (o *tunnelOut) stop() {
	o.cancel()
	o.srv.Close()
	o.ln.Close()
}

// keepTunnel opens connections until tunnelSpare wait, again each time one
// is used or closes. Failures are retried with a growing pause.
func (s *Service) keepTunnel(ctx context.Context, o *tunnelOut) {
	pause := time.Second
	for {
		o.mu.Lock()
		need := o.spare < tunnelSpare && o.total < tunnelMax
		o.mu.Unlock()
		if need {
			if err := s.openTunnel(ctx, o); err != nil {
				if ctx.Err() != nil {
					return
				}
				if !errors.Is(err, errTunnelRefused) {
					s.log.DebugContext(ctx, "federation: tunnel not opened", slog.Any("error", err))
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(pause):
				}
				pause = min(pause*2, 2*time.Minute)
				continue
			}
			pause = time.Second
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-o.wake:
		}
	}
}

var errTunnelRefused = errors.New("federation: the other server refused the tunnel")

// tunnelClient speaks HTTP/1.1 only (an upgrade does not exist in HTTP/2),
// to the addresses a linked server may have, without redirects.
func (s *Service) tunnelClient() *http.Client {
	s.tunnelOnce.Do(func() {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.ForceAttemptHTTP2 = false
		t.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
		t.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second, Control: s.dialControl}).DialContext
		t.Proxy = nil // dialControl must see the address dialled (audit V1, 6.1)
		t.DialTLSContext = s.dialTLS([]string{"http/1.1"})
		s.tunnelHTTP = &http.Client{Transport: pinCheck{t}, CheckRedirect: noRedirect}
	})
	return s.tunnelHTTP
}

func (s *Service) openTunnel(ctx context.Context, o *tunnelOut) error {
	l, err := s.store.Link(ctx, o.link)
	if err != nil {
		return err
	}
	if l.State != StateActive {
		return errTunnelRefused
	}
	const path = "/api/v1/federation/peer/tunnel"
	var lastErr error = ErrUnreachable
	for _, addr := range l.Addresses {
		if err := s.checkAddress(ctx, addr); err != nil {
			lastErr = err
			continue
		}
		dctx, cancel := context.WithTimeout(withPin(ctx, l.PeerKey, nil), 15*time.Second)
		tctx, u := target(dctx, addr)
		req, err := http.NewRequestWithContext(tctx, http.MethodGet, u+path, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", tunnelProtocol)
		nonce := Sign(req.Header, s.key, http.MethodGet, path, id.Encode(id.Link, l.PeerLinkID), nil, s.o.Now())
		s.addSuccession(req.Header)
		resp, err := s.tunnelClient().Do(req)
		cancel()
		if err != nil {
			lastErr = ErrUnreachable
			continue
		}
		if resp.StatusCode >= 400 {
			// A refusal signed by the other server is believed, as for any
			// request: "this link is unknown here" means it was undone over
			// there. Without this, a server reached only through its tunnel
			// (one in Docker) never heard it: the other could not tell it,
			// and the tunnel was asked for again and again (2026-11-28).
			data, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
			resp.Body.Close()
			if len(data) <= maxAnswer && VerifyAnswer(resp.Header, l.PeerKey, nonce, data) == nil {
				if err := s.peerError(ctx, l, resp.StatusCode, data); errors.Is(err, ErrPeerUnknown) {
					s.tunnelsNow()
					return errTunnelRefused
				}
			}
			lastErr = errTunnelRefused
			continue
		}
		if resp.StatusCode != http.StatusSwitchingProtocols || VerifyAnswer(resp.Header, l.PeerKey, nonce, nil) != nil {
			resp.Body.Close()
			lastErr = errTunnelRefused
			continue
		}
		rwc, ok := resp.Body.(io.ReadWriteCloser)
		if !ok {
			resp.Body.Close()
			lastErr = errTunnelRefused
			continue
		}
		o.mu.Lock()
		o.spare++
		o.total++
		o.mu.Unlock()
		c := &tunnelConn{rwc: rwc, onFirstRead: func() {
			o.mu.Lock()
			o.spare--
			o.mu.Unlock()
			o.poke()
		}, onClose: func(used bool) {
			o.mu.Lock()
			if !used {
				o.spare--
			}
			o.total--
			o.mu.Unlock()
			o.poke()
		}}
		if !o.ln.push(c) {
			c.Close()
			return context.Canceled
		}
		return nil
	}
	return lastErr
}

func (o *tunnelOut) poke() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// tunnelConn is a connection of the tunnel, as the HTTP server here sees it.
type tunnelConn struct {
	rwc         io.ReadWriteCloser
	once, shut  sync.Once
	used        bool
	mu          sync.Mutex
	onFirstRead func()
	onClose     func(used bool)
}

func (c *tunnelConn) Read(p []byte) (int, error) {
	n, err := c.rwc.Read(p)
	if n > 0 {
		c.once.Do(func() {
			c.mu.Lock()
			c.used = true
			c.mu.Unlock()
			c.onFirstRead()
		})
	}
	return n, err
}

func (c *tunnelConn) Write(p []byte) (int, error) { return c.rwc.Write(p) }

func (c *tunnelConn) Close() error {
	err := c.rwc.Close()
	c.shut.Do(func() {
		c.mu.Lock()
		used := c.used
		c.mu.Unlock()
		c.onClose(used)
	})
	return err
}

func (c *tunnelConn) LocalAddr() net.Addr                { return tunnelAddr{} }
func (c *tunnelConn) RemoteAddr() net.Addr               { return tunnelAddr{} }
func (c *tunnelConn) SetDeadline(time.Time) error        { return nil }
func (c *tunnelConn) SetReadDeadline(time.Time) error    { return nil }
func (c *tunnelConn) SetWriteDeadline(t time.Time) error { return nil }

type tunnelAddr struct{}

func (tunnelAddr) Network() string { return "protoflix-tunnel" }
func (tunnelAddr) String() string  { return "linked-server" }

// chanListener hands the HTTP server the connections the tunnel opened.
type chanListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newChanListener() *chanListener {
	return &chanListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *chanListener) push(c net.Conn) bool {
	select {
	case l.conns <- c:
		return true
	case <-l.done:
		return false
	}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *chanListener) Addr() net.Addr { return tunnelAddr{} }
