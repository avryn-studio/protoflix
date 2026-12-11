// Package away is the apps' side of their way home through the boxes (ADR
// 0067): built into the TV and the phone (cmd/libpfaway), it announces the
// device's token to the meeting point, is introduced to its server, probes,
// and opens a QUIC connection to it, the server's pinned key only. The app's
// HTTP client then connects to a port on 127.0.0.1: each connection there,
// once it gave the secret of this launch, is carried in a QUIC stream to the
// server's API.
package away

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"math/big"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/net/quic"

	"protoflix/server/internal/federation/meet"
)

// PrefaceSize: the secret each local connection starts with.
const PrefaceSize = 32

const (
	registerEvery = 2 * time.Second  // while a way is looked for
	beat          = 5 * time.Second  // QUIC's keep-alive: holds the boxes' way open
	idle          = 20 * time.Second // a way silent this long is dead (ADR 0052)
	dialFor       = 8 * time.Second
	idleClose     = 2 * time.Minute // a way unused this long is closed
	introValid    = 2 * time.Minute
)

// Errors, as the app shows them.
var (
	ErrNoIntro = errors.New("away: the server did not answer at the meeting point") // off there, or not announcing this device
	ErrPunch   = errors.New("away: introduced, but no way through the boxes")
	ErrBadKey  = errors.New("away: the server showed another key than the pinned one")
	ErrClosed  = errors.New("away: closed")
)

// Config says where to meet, as whom, and whom to trust.
type Config struct {
	// Meet: the meeting point's addresses, IPv4 and IPv6 (the app resolves its name).
	Meet []netip.AddrPort
	// SecretHash: the SHA-256 of the device's secret.
	SecretHash []byte
	// ServerKey: the server's key, as the app pinned it. No other is accepted.
	ServerKey ed25519.PublicKey
	// AllowPrivate: introductions to private and loopback addresses (tests).
	AllowPrivate bool
	Now          func() time.Time
}

// State is where the way stands, for the line on screen.
type State struct {
	Open bool   `json:"open"`
	Via  string `json:"via,omitempty"` // "ipv6" or "ipv4"
	// Remote: the server's address, as the way reaches it.
	Remote string `json:"remote,omitempty"`
	// ConnectMillis: how long the last way took to open, from the first register.
	ConnectMillis int64  `json:"connect_ms,omitempty"`
	Error         string `json:"error,omitempty"` // no_intro, punch_failed, bad_key
}

// Client keeps the way home of one device.
type Client struct {
	cfg     Config
	key     ed25519.PrivateKey
	tlsBase *tls.Config
	preface [PrefaceSize]byte
	udp     *net.UDPConn
	ep      *quic.Endpoint
	ln      net.Listener
	ctx     context.Context
	cancel  context.CancelFunc

	mu       sync.Mutex
	qc       *quic.Conn
	opening  chan struct{} // closed when the attempt under way ends
	inUse    int           // local connections carried now
	lastUse  time.Time
	cookie   map[netip.AddrPort]meet.Cookie // per meeting point address
	nonces   []meet.Nonce
	intros   map[netip.AddrPort]time.Time // introduced addresses of the server
	dialing  map[netip.AddrPort]bool
	won      chan *quic.Conn
	handed   bool // a way was handed to open: any other that opens is closed at once
	badKey   bool
	sawIntro bool
	state    State
}

// Start opens the device's UDP socket and the local port. It does not meet
// the server yet: the first local connection, or Connect, does.
func Start(cfg Config) (*Client, error) {
	if len(cfg.ServerKey) != ed25519.PublicKeySize || len(cfg.SecretHash) == 0 || len(cfg.Meet) == 0 {
		return nil, errors.New("away: incomplete configuration")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	c := &Client{cfg: cfg, key: meet.AppKey(cfg.SecretHash), cookie: map[netip.AddrPort]meet.Cookie{},
		intros: map[netip.AddrPort]time.Time{}, dialing: map[netip.AddrPort]bool{}}
	if _, err := rand.Read(c.preface[:]); err != nil {
		return nil, err
	}
	base, err := c.tlsConfig()
	if err != nil {
		return nil, err
	}
	c.tlsBase = base
	// The device's port for the hour first (meet.AppPort), any other when it is taken.
	udp, err := net.ListenUDP("udp", &net.UDPAddr{Port: meet.AppPort(cfg.SecretHash, meet.Hour(cfg.Now()))})
	if err != nil {
		udp, err = net.ListenUDP("udp", &net.UDPAddr{})
	}
	if err != nil {
		return nil, err
	}
	ep, err := quic.NewEndpoint(&demux{UDPConn: udp, c: c}, c.quicConfig())
	if err != nil {
		udp.Close()
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		udp.Close()
		return nil, err
	}
	c.udp, c.ep, c.ln = udp, ep, ln
	c.ctx, c.cancel = context.WithCancel(context.Background())
	go c.serveLocal()
	go c.closeIdle()
	return c, nil
}

// Port is the local port the app's HTTP client connects to.
func (c *Client) Port() int { return c.ln.Addr().(*net.TCPAddr).Port }

// Preface is the secret each local connection must start with.
func (c *Client) Preface() []byte { return c.preface[:] }

// State says where the way stands.
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Close ends the way and the local port.
func (c *Client) Close() {
	c.cancel()
	c.ln.Close()
	c.mu.Lock()
	qc := c.qc
	c.qc = nil
	c.mu.Unlock()
	if qc != nil {
		qc.Abort(nil)
	}
	ctx, done := context.WithTimeout(context.Background(), time.Second)
	defer done()
	_ = c.ep.Close(ctx)
	c.udp.Close()
}

func (c *Client) tlsConfig() (*tls.Config, error) {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, c.key.Public(), c.key)
	if err != nil {
		return nil, err
	}
	want := c.cfg.ServerKey
	return &tls.Config{
		Certificates:       []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: c.key}},
		MinVersion:         tls.VersionTLS13,
		NextProtos:         []string{meet.AppALPN},
		InsecureSkipVerify: true, // no authority: the pinned key is checked by hand
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) != 1 {
				return ErrBadKey
			}
			cert, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			k, ok := cert.PublicKey.(ed25519.PublicKey)
			if !ok || !bytes.Equal(k, want) {
				c.mu.Lock()
				c.badKey = true
				c.mu.Unlock()
				return ErrBadKey
			}
			return cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature)
		},
	}, nil
}

func (c *Client) quicConfig() *quic.Config {
	return &quic.Config{TLSConfig: c.tlsBase, MaxIdleTimeout: idle, KeepAlivePeriod: beat,
		MaxBidiRemoteStreams: -1, MaxUniRemoteStreams: -1,
		MaxStreamReadBufferSize: 4 << 20, MaxStreamWriteBufferSize: 1 << 20,
		// Far more than one stream's: a player that pauses its loading holds a stream's worth unread, and the
		// others (the API, the progress it reports) must go on meanwhile.
		MaxConnReadBufferSize: 64 << 20}
}

// Connect opens the way, or waits for the attempt under way, until ctx ends.
func (c *Client) Connect(ctx context.Context) (*quic.Conn, error) {
	for {
		c.mu.Lock()
		if c.qc != nil {
			qc := c.qc
			c.mu.Unlock()
			return qc, nil
		}
		wait := c.opening
		if wait == nil {
			wait = make(chan struct{})
			c.opening = wait
			go c.open(wait)
		}
		c.mu.Unlock()
		select {
		case <-wait:
			c.mu.Lock()
			qc, st := c.qc, c.state
			c.mu.Unlock()
			if qc != nil {
				return qc, nil
			}
			return nil, errorOf(st.Error)
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.ctx.Done():
			return nil, ErrClosed
		}
	}
}

func errorOf(code string) error {
	switch code {
	case "bad_key":
		return ErrBadKey
	case "punch_failed":
		return ErrPunch
	default:
		return ErrNoIntro
	}
}

// open looks for the way: registers at the meeting point until introduced,
// probes and dials each address it is given, and keeps the first that opens.
func (c *Client) open(done chan struct{}) {
	start := c.cfg.Now()
	won := make(chan *quic.Conn, 4)
	c.mu.Lock()
	c.won, c.handed, c.badKey, c.sawIntro = won, false, false, false
	c.intros = map[netip.AddrPort]time.Time{}
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	t := time.NewTicker(registerEvery)
	defer t.Stop()
	c.register()
	var qc *quic.Conn
loop:
	for {
		select {
		case qc = <-won:
			break loop
		case <-t.C:
			c.register()
		case <-ctx.Done():
			break loop
		}
	}
	c.mu.Lock()
	c.won = nil
	if qc == nil {
		// A way handed just as the time ran out: closed, as no one takes it.
		select {
		case late := <-won:
			if late != nil {
				late.Abort(nil)
			}
		default:
		}
	}
	if qc != nil {
		via := "ipv4"
		if qc.RemoteAddr().Addr().Unmap().Is6() {
			via = "ipv6"
		}
		c.qc, c.lastUse = qc, c.cfg.Now()
		c.state = State{Open: true, Via: via, Remote: qc.RemoteAddr().String(), ConnectMillis: c.cfg.Now().Sub(start).Milliseconds()}
		go c.watch(qc)
	} else {
		code := "no_intro"
		switch {
		case c.badKey:
			code = "bad_key"
		case c.sawIntro:
			code = "punch_failed"
		}
		c.state = State{Error: code}
	}
	c.opening = nil
	c.mu.Unlock()
	close(done)
	// Another dial that opened too is not needed.
	for {
		select {
		case other := <-won:
			if other != nil && other != qc {
				other.Abort(nil)
			}
		default:
			return
		}
	}
}

func (c *Client) watch(qc *quic.Conn) {
	_ = qc.Wait(context.Background())
	c.mu.Lock()
	if c.qc == qc {
		c.qc = nil
		c.state = State{}
	}
	c.mu.Unlock()
}

// closeIdle ends a way no local connection used for a while: the phone stops
// keeping it alive, and the next request opens another.
func (c *Client) closeIdle() {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
		}
		c.mu.Lock()
		qc := c.qc
		if qc != nil && c.inUse == 0 && c.cfg.Now().Sub(c.lastUse) > idleClose {
			c.qc, c.state = nil, State{}
		} else {
			qc = nil
		}
		c.mu.Unlock()
		if qc != nil {
			qc.Close()
		}
	}
}

func (c *Client) register() {
	h := meet.Hour(c.cfg.Now())
	tokens := []meet.Token{meet.AppToken(c.cfg.SecretHash, h), meet.AppToken(c.cfg.SecretHash, h-1)}
	for _, m := range c.cfg.Meet {
		c.mu.Lock()
		var n meet.Nonce
		_, _ = rand.Read(n[:])
		c.nonces = append(c.nonces, n)
		if len(c.nonces) > 16 {
			c.nonces = c.nonces[len(c.nonces)-16:]
		}
		ck := c.cookie[m]
		c.mu.Unlock()
		// Fails at once on a network without that family: nothing to do then.
		_, _ = c.udp.WriteToUDPAddrPort(meet.Register(tokens, ck, n), m)
	}
}

func (c *Client) isMeet(a netip.AddrPort) bool {
	for _, m := range c.cfg.Meet {
		if m.Addr().Unmap() == a.Addr().Unmap() && m.Port() == a.Port() {
			return true
		}
	}
	return false
}

func (c *Client) mine(t meet.Token) bool {
	h := meet.Hour(c.cfg.Now())
	for _, hr := range []int64{h, h - 1, h + 1} {
		if meet.AppToken(c.cfg.SecretHash, hr) == t {
			return true
		}
	}
	return false
}

// allowed: an address the server can be at. Never link-local, multicast or
// unspecified; private ones only in tests (a meeting point that lies would
// otherwise have the phone probe its own network).
func (c *Client) allowed(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() {
		return false
	}
	if a.IsLoopback() || a.IsPrivate() {
		return c.cfg.AllowPrivate
	}
	return a.IsGlobalUnicast()
}

// handle takes a packet of the meeting protocol.
func (c *Client) handle(from netip.AddrPort, b []byte) {
	from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
	p, err := meet.Parse(b)
	if err != nil {
		return
	}
	switch {
	case p.Kind == meet.KindSeen && c.isMeet(from):
		c.mu.Lock()
		sent := false
		for _, n := range c.nonces {
			if n == p.Nonce && n != (meet.Nonce{}) {
				sent = true
			}
		}
		fresh := false
		if sent {
			for _, m := range c.cfg.Meet {
				if m.Addr().Unmap() == from.Addr() && m.Port() == from.Port() {
					fresh = c.cookie[m] != p.Cookie
					c.cookie[m] = p.Cookie
				}
			}
		}
		looking := c.won != nil
		c.mu.Unlock()
		if fresh && looking {
			// The service takes one register a second from an address.
			time.AfterFunc(1100*time.Millisecond, c.register)
		}
	case p.Kind == meet.KindIntro && c.isMeet(from) && c.mine(p.Token):
		c.introduced(p.Token, netip.AddrPortFrom(p.Addr.Addr().Unmap(), p.Addr.Port()))
	case p.Kind == meet.KindProbe && c.mine(p.Token):
		// From another port of an IP introduced: the server's box gives a port per destination.
		c.mu.Lock()
		ok := false
		for a, at := range c.intros {
			if a.Addr() == from.Addr() && c.cfg.Now().Sub(at) <= introValid {
				ok = true
			}
		}
		c.mu.Unlock()
		if ok {
			c.introduced(p.Token, from)
		}
	}
}

func (c *Client) introduced(t meet.Token, addr netip.AddrPort) {
	if !c.allowed(addr.Addr()) {
		return
	}
	c.mu.Lock()
	if c.won == nil || c.dialing[addr] || len(c.intros) >= 8 {
		c.mu.Unlock()
		return
	}
	c.sawIntro = true
	c.intros[addr] = c.cfg.Now()
	c.dialing[addr] = true
	won := c.won
	c.mu.Unlock()
	go func() {
		for _, d := range []time.Duration{0, 100, 200, 300, 400, 1000} {
			time.Sleep(d * time.Millisecond)
			_, _ = c.udp.WriteToUDPAddrPort(meet.Probe(t), addr)
		}
	}()
	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.dialing, addr)
			c.mu.Unlock()
		}()
		// IPv4 waits a little: a way over IPv6 needs no box's port, and is kept when both open.
		wait := 150 * time.Millisecond
		if addr.Addr().Is4() {
			wait = 400 * time.Millisecond
		}
		time.Sleep(wait)
		c.mu.Lock()
		over := c.won != won || c.handed
		c.mu.Unlock()
		if over {
			return // the other family opened meanwhile
		}
		ctx, cancel := context.WithTimeout(c.ctx, dialFor)
		defer cancel()
		qc, err := c.ep.Dial(ctx, "udp", addr.String(), c.quicConfig())
		if err != nil {
			c.mu.Lock()
			bad := c.badKey
			c.mu.Unlock()
			if bad {
				select {
				case won <- nil: // another server answers there: stop looking
				default:
				}
			}
			return
		}
		// Only the first way is kept. Another, left open, would reach the server too, which keeps one way per
		// device and would close the first for it, in the middle of what it carries.
		c.mu.Lock()
		first := c.won == won && !c.handed
		if first {
			c.handed = true
		}
		c.mu.Unlock()
		if !first {
			qc.Abort(nil)
			return
		}
		won <- qc // buffered: open reads it, or has gone and the channel is dropped
	}()
}

// serveLocal carries each local connection that gives the preface in a stream.
func (c *Client) serveLocal() {
	for {
		conn, err := c.ln.Accept()
		if err != nil {
			return
		}
		go c.carry(conn)
	}
}

func (c *Client) carry(conn net.Conn) {
	defer conn.Close()
	var got [PrefaceSize]byte
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(conn, got[:]); err != nil || subtle.ConstantTimeCompare(got[:], c.preface[:]) != 1 {
		return // another app of the phone, or a mistake: nothing goes out for it
	}
	_ = conn.SetReadDeadline(time.Time{})
	c.mu.Lock()
	c.inUse++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.inUse--
		c.lastUse = c.cfg.Now()
		c.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	qc, err := c.Connect(ctx)
	if err != nil {
		cancel()
		return
	}
	st, err := qc.NewStream(ctx)
	cancel()
	if err != nil {
		return
	}
	st.SetReadContext(c.ctx)
	st.SetWriteContext(c.ctx)
	done := make(chan struct{})
	go func() {
		// Server to app.
		_, _ = io.Copy(conn, st)
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		close(done)
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			if _, werr := st.Write(buf[:n]); werr != nil {
				break
			}
			if werr := st.Flush(); werr != nil {
				break
			}
		}
		if err != nil {
			_ = st.CloseWrite()
			break
		}
	}
	<-done
	// Reads closed too: what the server had sent and the app never read (a range dropped by the player) would
	// otherwise stay counted against the connection's window, and a few such would freeze the way.
	st.CloseRead()
	st.Reset(0)
}

// demux passes QUIC its packets, and the meeting protocol's to the client.
type demux struct {
	*net.UDPConn
	c *Client
}

func (d *demux) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, ap, err := d.UDPConn.ReadFromUDPAddrPort(b)
		if err != nil {
			return n, nil, err
		}
		if meet.Is(b[:n]) {
			d.c.handle(ap, append([]byte(nil), b[:n]...))
			continue
		}
		return n, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())), nil
	}
}
