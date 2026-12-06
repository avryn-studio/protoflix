package federation

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"time"

	"golang.org/x/net/quic"

	"protoflix/server/internal/federation/meet"
	"protoflix/server/internal/platform/id"
)

// The way through two boxes (ADR 0052): both servers announce their links'
// tokens to a meeting point over UDP, are told each other's address, send a
// few probes so that each box lets the other in, and the one with the
// smaller key opens a QUIC connection on that same socket. Each QUIC stream
// then carries one HTTP/1.1 connection, signed requests as on any way.

// ViaPunched: through a QUIC connection opened by way of the meeting point.
const ViaPunched = "punched"

// DefaultMeet is the project's meeting point.
const DefaultMeet = "meet.protoflix.club:7845"

const (
	meetEvery  = 25 * time.Second // keeps the box's way open, and the service's memory
	introValid = 2 * time.Minute
	punchALPN  = "protoflix-peer/1"
	punchIdle  = 2 * time.Minute
	punchBeat  = 15 * time.Second
	punchDial  = 10 * time.Second
	inviteWait = 20 * time.Second
	maxStreams = 64
)

// newLinkGrace: a link younger than this is not taken as undone by the other
// server when it says it does not know it yet.
const newLinkGrace = time.Minute

// ErrPunchFailed: the meeting point introduced the two servers, but no way
// through their boxes opened (both change ports per destination, say).
var ErrPunchFailed = newErr(http.StatusBadGateway, "punch_failed", "The two servers were introduced, but could not reach each other through their boxes")

// ErrMeetOff: the way through the meeting point is not turned on here.
var ErrMeetOff = newErr(http.StatusConflict, "meet_off", "The meeting point is not turned on on this server")

type tokenInfo struct {
	key     ed25519.PublicKey // a link's other server
	pinHash []byte            // an invitation being accepted: the hash its code carries
	invite  bool
	dial    bool // this side opens the connection
}

type intro struct {
	token meet.Token
	at    time.Time
}

type peerConn struct {
	qc     *quic.Conn
	at     time.Time // adopted
	key    ed25519.PublicKey
	client *http.Client
	srv    *http.Server
	ln     *chanListener
}

type puncher struct {
	s   *Service
	cfg *tls.Config
	// handler serves the streams of every way through: bounded by address before any signature is
	// checked, as the direct route is (audit V1, 6.1).
	handler http.Handler

	mu      sync.Mutex
	on      bool
	addr    string // the meeting point
	meetAP  netip.AddrPort
	conn    *net.UDPConn
	ep      *quic.Endpoint
	cancel  context.CancelFunc
	tokens  map[meet.Token]tokenInfo
	extra   map[meet.Token]tokenInfo // invitations being accepted here
	intros  map[netip.AddrPort]intro
	fresh   map[meet.Token][]time.Time // when new addresses were introduced, per token
	peers   map[string]*peerConn       // by the other server's key
	dialing map[string]bool
	waiters map[meet.Token][]chan *peerConn
	seen    netip.AddrPort
	seenAt  time.Time
	cookie  meet.Cookie // the meeting point's, for the address it sees here
	// reregAt: when a new cookie last called for a register. A "seen" is believed on its source address,
	// which anyone can write: one register at a time, every 5 s at most (audit V1, 6.2).
	reregAt time.Time
	// invited: the key of the connection taken on each invitation's token.
	invited map[meet.Token]string
	now     chan struct{}
}

// ConfigureMeet turns the way through the meeting point on or off (the
// system.meet function, off by default: ADR 0022).
func (s *Service) ConfigureMeet(on bool, addr string) {
	if addr == "" {
		addr = DefaultMeet
	}
	p := s.punch
	p.mu.Lock()
	changed := p.on != on || p.addr != addr
	p.on, p.addr = on, addr
	p.mu.Unlock()
	if changed {
		p.wake()
	}
}

// MeetState says whether the way is on, and the address the meeting point
// last saw this server at.
type MeetState struct {
	On     bool       `json:"on"`
	Seen   string     `json:"seen,omitempty"`
	SeenAt *time.Time `json:"seen_at,omitempty"`
}

// Meet reports the state of the way through the meeting point.
func (s *Service) Meet() MeetState {
	p := s.punch
	p.mu.Lock()
	defer p.mu.Unlock()
	st := MeetState{On: p.on && p.conn != nil}
	if st.On && p.seen.IsValid() {
		st.Seen = p.seen.String()
		at := p.seenAt
		st.SeenAt = &at
	}
	return st
}

func newPuncher(s *Service) *puncher {
	return &puncher{s: s, handler: PerAddressLimit(s.PeerHandler(), func(r *http.Request) string { return "punch:" + r.RemoteAddr }), tokens: map[meet.Token]tokenInfo{}, extra: map[meet.Token]tokenInfo{},
		intros: map[netip.AddrPort]intro{}, invited: map[meet.Token]string{}, fresh: map[meet.Token][]time.Time{}, peers: map[string]*peerConn{}, dialing: map[string]bool{},
		waiters: map[meet.Token][]chan *peerConn{}, now: make(chan struct{}, 1)}
}

func (p *puncher) wake() {
	select {
	case p.now <- struct{}{}:
	default:
	}
}

// RunMeet announces this server's tokens while the way is on, until ctx ends.
func (s *Service) RunMeet(ctx context.Context) {
	p := s.punch
	t := time.NewTicker(meetEvery)
	defer t.Stop()
	for {
		p.mu.Lock()
		on := p.on
		p.mu.Unlock()
		if on {
			if err := p.start(); err != nil {
				s.log.WarnContext(ctx, "federation: meeting point: no UDP socket", slog.Any("error", err))
			} else {
				p.register(ctx)
			}
		} else {
			p.stop()
		}
		select {
		case <-ctx.Done():
			p.stop()
			return
		case <-t.C:
		case <-p.now:
		}
	}
}

// start opens the socket and the QUIC endpoint, once.
func (p *puncher) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil {
		return nil
	}
	if p.cfg == nil {
		cfg, err := punchTLS(p.s.key)
		if err != nil {
			return err
		}
		p.cfg = cfg
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return err
	}
	ep, err := quic.NewEndpoint(&demuxConn{UDPConn: c, p: p}, p.quicConfig(p.cfg))
	if err != nil {
		c.Close()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.conn, p.ep, p.cancel = c, ep, cancel
	go p.acceptLoop(ctx, ep)
	return nil
}

func (p *puncher) stop() {
	p.mu.Lock()
	ep, cancel, peers := p.ep, p.cancel, p.peers
	p.conn, p.ep, p.cancel = nil, nil, nil
	p.peers = map[string]*peerConn{}
	p.seen = netip.AddrPort{}
	p.cookie = meet.Cookie{}
	p.mu.Unlock()
	if ep == nil {
		return
	}
	cancel()
	for _, pc := range peers {
		pc.close()
	}
	ctx, done := context.WithTimeout(context.Background(), time.Second)
	defer done()
	_ = ep.Close(ctx)
}

func (p *puncher) quicConfig(tc *tls.Config) *quic.Config {
	return &quic.Config{TLSConfig: tc, MaxIdleTimeout: punchIdle, KeepAlivePeriod: punchBeat,
		MaxBidiRemoteStreams: maxStreams, MaxUniRemoteStreams: -1,
		MaxStreamReadBufferSize: 4 << 20, MaxStreamWriteBufferSize: 4 << 20, MaxConnReadBufferSize: 16 << 20}
}

// register announces the tokens of the active links and of the invitations
// waiting, and of those being accepted here.
func (p *puncher) register(ctx context.Context) {
	s := p.s
	tokens := map[meet.Token]tokenInfo{}
	if links, err := s.store.Links(ctx, nil); err == nil {
		for _, l := range links {
			if l.State != StateActive || len(l.PeerKey) != ed25519.PublicKeySize || l.PeerLinkID == (id.ID{}) {
				continue
			}
			tokens[meet.LinkToken(s.pub, l.ID[:], l.PeerKey, l.PeerLinkID[:])] = tokenInfo{key: l.PeerKey, dial: bytes.Compare(s.pub, l.PeerKey) < 0}
		}
	}
	now := s.now()
	if invs, err := s.store.Invites(ctx, nil); err == nil {
		mine := KeyHash(s.pub)
		for _, inv := range invs {
			if inv.UsedAt == nil && inv.ExpiresAt.After(now) {
				tokens[meet.InviteToken(mine, inv.ID[:])] = tokenInfo{invite: true}
			}
		}
	}
	p.mu.Lock()
	for t, ti := range p.extra {
		tokens[t] = ti
	}
	p.tokens = tokens
	addr, conn := p.addr, p.conn
	for a, in := range p.intros {
		if now.Sub(in.at) > introValid {
			delete(p.intros, a)
		}
	}
	for t := range p.invited {
		if _, ok := tokens[t]; !ok {
			delete(p.invited, t)
		}
	}
	for t, ats := range p.fresh {
		if len(ats) == 0 || now.Sub(ats[len(ats)-1]) >= introWindow {
			delete(p.fresh, t)
		}
	}
	p.mu.Unlock()
	if conn == nil || len(tokens) == 0 {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(rctx, "ip4", hostPart(addr))
	if err != nil || len(ips) == 0 {
		s.log.DebugContext(ctx, "federation: meeting point not found", slog.String("address", addr), slog.Any("error", err))
		return
	}
	ap := netip.AddrPortFrom(ips[0].Unmap(), portPart(addr))
	p.mu.Lock()
	p.meetAP = ap
	p.mu.Unlock()
	list := make([]meet.Token, 0, len(tokens))
	for t := range tokens {
		list = append(list, t)
	}
	for len(list) > 0 {
		n := min(len(list), meet.MaxTokens)
		p.mu.Lock()
		cookie := p.cookie
		p.mu.Unlock()
		_, _ = conn.WriteToUDPAddrPort(meet.Register(list[:n], cookie), ap)
		list = list[n:]
		if len(list) > 0 {
			// The service takes one register a second from an address: the next part waits (audit V1, 6.2).
			select {
			case <-ctx.Done():
				return
			case <-time.After(1100 * time.Millisecond):
			}
		}
	}
}

func hostPart(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

func portPart(addr string) uint16 {
	if _, p, err := net.SplitHostPort(addr); err == nil {
		if ap, err := netip.ParseAddrPort("0.0.0.0:" + p); err == nil {
			return ap.Port()
		}
	}
	return 7845
}

// handle takes a packet of the meeting protocol off the socket.
func (p *puncher) handle(from netip.AddrPort, b []byte) {
	from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
	pk, err := meet.Parse(b)
	if err != nil {
		return
	}
	p.mu.Lock()
	fromMeet := p.meetAP.IsValid() && from == p.meetAP
	switch {
	case pk.Kind == meet.KindSeen && fromMeet:
		p.seen, p.seenAt = pk.Addr, p.s.now()
		fresh := pk.Cookie != p.cookie && p.s.now().Sub(p.reregAt) >= 5*time.Second
		p.cookie = pk.Cookie
		if fresh {
			p.reregAt = p.s.now()
		}
		p.mu.Unlock()
		if fresh {
			// A register is introduced only with the cookie of the address
			// it comes from: announced again with it, past the service's
			// one-second gap.
			go func() {
				time.Sleep(1200 * time.Millisecond)
				p.register(context.Background())
			}()
		}
		return
	case pk.Kind == meet.KindIntro && fromMeet:
		p.introduced(pk.Token, pk.Addr)
	case pk.Kind == meet.KindProbe:
		// A probe from an address the meeting point did not give, on a token
		// it introduced: the other box gives it another port for each
		// destination ("symmetric"). That port is the one that works. Only
		// from the IP introduced, though: a probe is easily sent under another
		// address, and would have this server send its probes and a QUIC
		// dial wherever it says (security review, 2026-11-29, P1).
		if !p.hasIntroFrom(pk.Token, from.Addr()) || p.intros[from].token == pk.Token {
			p.mu.Unlock()
			return
		}
		p.introduced(pk.Token, from)
	default:
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
}

// hasIntroFrom: an address of this IP was introduced on the token, lately.
func (p *puncher) hasIntroFrom(t meet.Token, ip netip.Addr) bool {
	now := p.s.now()
	for a, in := range p.intros {
		if in.token == t && a.Addr() == ip.Unmap() && now.Sub(in.at) <= introValid {
			return true
		}
	}
	return false
}

// introAllowed: an address another server can be at, as the meeting point
// sees it. Never this machine's network nor link-local: a meeting point that
// lies (taken over, its name spoofed, or set by hand) would have this server
// probe and dial inside its own network (P2). Private addresses only through
// a meeting point that is itself on a private network. Called with p.mu held.
func (p *puncher) introAllowed(a netip.Addr) bool {
	ip := a.Unmap()
	if !ip.IsValid() || forbiddenIP(ip, p.s.o.AllowLoopback) {
		return false
	}
	if ip.IsLoopback() {
		return true // allowed: two servers on one machine
	}
	if ip.IsPrivate() || cgnat.Contains(ip) || tailscaleULA.Contains(ip) {
		m := p.meetAP.Addr().Unmap()
		return m.IsValid() && (m.IsPrivate() || m.IsLoopback() || cgnat.Contains(m))
	}
	return ip.IsGlobalUnicast()
}

// maxIntroAddrs: new addresses a token may be introduced at in introWindow.
// A link's server moves seldom; a box changing ports per destination gives a
// few. Past it, nothing more is probed nor dialled for the token a while.
const (
	maxIntroAddrs = 4
	introWindow   = time.Minute
)

// introBudget takes a place for a new address of the token. Called with p.mu held.
func (p *puncher) introBudget(t meet.Token) bool {
	now := p.s.now()
	kept := p.fresh[t][:0]
	for _, at := range p.fresh[t] {
		if now.Sub(at) < introWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= maxIntroAddrs {
		p.fresh[t] = kept
		return false
	}
	p.fresh[t] = append(kept, now)
	return true
}

// introduced: the other end of a token is at addr. Probes open this box
// toward it (for a few seconds, the other may be late), and the dialing side
// opens the connection. Called with p.mu held.
func (p *puncher) introduced(t meet.Token, addr netip.AddrPort) {
	ti, ok := p.tokens[t]
	if !ok || p.conn == nil || !p.introAllowed(addr.Addr()) {
		return
	}
	if p.intros[addr].token != t && !p.introBudget(t) {
		return
	}
	p.intros[addr] = intro{token: t, at: p.s.now()}
	conn := p.conn
	k := dialKey(t, ti)
	// A connection to another address is stale: the other server moved
	// (another network, a box that changed its port). It is replaced.
	busy := p.dialing[k+addr.String()]
	if ti.key != nil {
		pc := p.peers[string(ti.key)]
		busy = busy || (pc != nil && sameAddr(pc.qc.RemoteAddr(), addr))
	}
	dial := ti.dial && !busy
	if dial {
		p.dialing[k+addr.String()] = true
	}
	go func() {
		for _, d := range []time.Duration{0, 100, 200, 300, 400, 1000, 1000, 2000} {
			time.Sleep(d * time.Millisecond)
			_, _ = conn.WriteToUDPAddrPort(meet.Probe(t), addr)
		}
	}()
	if dial {
		go p.dial(addr, t, ti)
	}
}

// dialKey names what one dial is for: a link's server, or an invitation.
func dialKey(t meet.Token, ti tokenInfo) string {
	if ti.key != nil {
		return "k:" + string(ti.key) + "@"
	}
	return "t:" + string(t[:]) + "@"
}

// dial opens the connection to an introduced server, after the first probes.
func (p *puncher) dial(addr netip.AddrPort, t meet.Token, ti tokenInfo) {
	defer func() {
		p.mu.Lock()
		delete(p.dialing, dialKey(t, ti)+addr.String())
		p.mu.Unlock()
	}()
	time.Sleep(150 * time.Millisecond)
	p.mu.Lock()
	ep, base := p.ep, p.cfg
	p.mu.Unlock()
	if ep == nil {
		return
	}
	tc := base.Clone()
	tc.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
		k, err := certKey(raw)
		if err != nil {
			return err
		}
		if ti.key != nil && !bytes.Equal(k, ti.key) {
			return ErrBadSignature
		}
		if ti.pinHash != nil && !bytes.Equal(KeyHash(k), ti.pinHash) {
			return ErrBadSignature
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), punchDial)
	defer cancel()
	qc, err := ep.Dial(ctx, "udp", addr.String(), p.quicConfig(tc))
	if err != nil {
		p.s.log.Info("federation: no way through the boxes", slog.String("address", addr.String()), slog.Any("error", err))
		return
	}
	key, err := certKey(rawCerts(qc))
	if err != nil {
		qc.Abort(err)
		return
	}
	p.adopt(qc, key, t)
}

// keyFits says whether key may take a connection on a token: the link's key, or the key whose hash an
// invitation's code carries; an invitation made here takes any key (audit V1, 6.1).
func keyFits(ti tokenInfo, key ed25519.PublicKey) bool {
	if ti.key != nil {
		return bytes.Equal(ti.key, key)
	}
	return ti.pinHash == nil || bytes.Equal(KeyHash(key), ti.pinHash)
}

// acceptLoop takes the connections the other servers open here: from a
// linked server's key, or from an address just introduced for an invitation.
func (p *puncher) acceptLoop(ctx context.Context, ep *quic.Endpoint) {
	for {
		qc, err := ep.Accept(ctx)
		if err != nil {
			return
		}
		key, err := certKey(rawCerts(qc))
		if err != nil {
			qc.Abort(err)
			continue
		}
		p.mu.Lock()
		var tok meet.Token
		ok := false
		for t, ti := range p.tokens {
			if ti.key != nil && bytes.Equal(ti.key, key) {
				tok, ok = t, true
				break
			}
		}
		if !ok {
			// An invitation: from an address introduced on its token, or from
			// its IP on another port (a box that changes ports per destination).
			ra := qc.RemoteAddr()
			for a, in := range p.intros {
				if a.Addr().Unmap() == ra.Addr().Unmap() && p.tokens[in.token].invite && p.s.now().Sub(in.at) <= introValid {
					tok, ok = in.token, true
					if a == ra {
						break
					}
				}
			}
			// One connection per invitation, of one key, while it is open:
			// any key is taken here, so a second one would be a stranger's
			// way to hold this server's buffers (security review, P4).
			// The side accepting an invitation knows the inviter's key by its code's hash: any other key is
			// someone who read the token on the way, and would be handed the invitation's secret (audit V1, 6.1).
			if ok && !keyFits(p.tokens[tok], key) {
				ok = false
			}
			if ok {
				if k, taken := p.invited[tok]; taken && k != string(key) && p.peers[k] != nil {
					ok = false
				} else {
					p.invited[tok] = string(key)
				}
			}
		}
		p.mu.Unlock()
		if !ok {
			qc.Abort(errors.New("not introduced"))
			continue
		}
		p.adopt(qc, key, tok)
	}
}

// adopt keeps a connection for the server of this key: its streams are
// served by the handler of the linked servers, and requests go out on new ones.
func (p *puncher) adopt(qc *quic.Conn, key ed25519.PublicKey, t meet.Token) {
	p.mu.Lock()
	if old := p.peers[string(key)]; old != nil && p.s.now().Sub(old.at) < 10*time.Second && old.qc.Wait(doneCtx) == context.Canceled {
		// Two dials met (the announced port and the one learnt from a probe):
		// the first stays, its requests may be under way.
		p.mu.Unlock()
		qc.Abort(nil)
		return
	}
	p.mu.Unlock()
	pc := &peerConn{qc: qc, key: key, ln: newChanListener(), at: p.s.now()}
	pc.srv = &http.Server{Handler: p.handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 5 * time.Minute, ErrorLog: nil}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			st, err := qc.NewStream(ctx)
			if err != nil {
				return nil, err
			}
			return newStreamConn(st, qc), nil
		},
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 0,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
	pc.client = &http.Client{Transport: tr, CheckRedirect: noRedirect}
	go func() { _ = pc.srv.Serve(pc.ln) }()
	go func() {
		ctx := context.Background()
		for {
			st, err := qc.AcceptStream(ctx)
			if err != nil {
				return
			}
			if !pc.ln.push(newStreamConn(st, qc)) {
				st.Reset(0)
				return
			}
		}
	}()
	p.mu.Lock()
	old := p.peers[string(key)]
	p.peers[string(key)] = pc
	waiters := p.waiters[t]
	delete(p.waiters, t)
	p.mu.Unlock()
	if old != nil {
		old.close()
	}
	for _, w := range waiters {
		w <- pc
	}
	p.s.log.Info("federation: a way through the boxes is open", slog.String("peer", Fingerprint(key)), slog.String("address", qc.RemoteAddr().String()))
	go func() {
		werr := qc.Wait(context.Background())
		p.s.log.Info("federation: the way through the boxes closed", slog.String("peer", Fingerprint(key)), slog.Any("reason", werr))
		p.mu.Lock()
		if p.peers[string(key)] == pc {
			delete(p.peers, string(key))
		}
		p.mu.Unlock()
		pc.srv.Close()
		pc.ln.Close()
	}()
}

// dropKey closes the way through to a server whose link was undone or suspended: it would stay
// open, kept alive from both sides (audit V1, 6.1).
func (p *puncher) dropKey(key ed25519.PublicKey) {
	if len(key) == 0 {
		return
	}
	p.mu.Lock()
	pc := p.peers[string(key)]
	delete(p.peers, string(key))
	p.mu.Unlock()
	if pc != nil {
		pc.close()
	}
}

func (pc *peerConn) close() {
	pc.qc.Abort(nil)
	pc.srv.Close()
	pc.ln.Close()
}

// peer gives the open connection to the server of this key, if any.
func (p *puncher) peer(key ed25519.PublicKey) *peerConn {
	if len(key) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.peers[string(key)]
}

// awaitInvite announces an invitation's token from this side, and waits for
// the way to the inviter to open: the code's key hash pins its key.
func (p *puncher) awaitInvite(ctx context.Context, keyHash []byte, inviteID id.ID) (ed25519.PublicKey, error) {
	p.mu.Lock()
	on := p.on
	p.mu.Unlock()
	if !on {
		return nil, ErrMeetOff
	}
	if err := p.start(); err != nil {
		return nil, ErrMeetOff
	}
	t := meet.InviteToken(keyHash, inviteID[:])
	w := make(chan *peerConn, 1)
	p.mu.Lock()
	p.extra[t] = tokenInfo{invite: true, dial: true, pinHash: keyHash}
	p.waiters[t] = append(p.waiters[t], w)
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.extra, t)
		delete(p.waiters, t)
		p.mu.Unlock()
	}()
	p.register(ctx)
	ctx, cancel := context.WithTimeout(ctx, inviteWait)
	defer cancel()
	again := time.NewTicker(3 * time.Second) // the inviter may announce a little later
	defer again.Stop()
	for {
		select {
		case pc := <-w:
			// Checked again here: the secret goes out on this connection (audit V1, 6.1).
			if keyFits(tokenInfo{pinHash: keyHash}, pc.key) {
				return pc.key, nil
			}
			pc.close()
			p.mu.Lock()
			p.waiters[t] = append(p.waiters[t], w)
			p.mu.Unlock()
		case <-again.C:
			p.register(ctx)
		case <-ctx.Done():
			return nil, ErrPunchFailed
		}
	}
}

// punchTLS is this server's certificate, made of its installation key: no
// authority, the other side checks the key itself.
func punchTLS(key ed25519.PrivateKey) (*tls.Config, error) {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates:       []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:         tls.VersionTLS13,
		NextProtos:         []string{punchALPN},
		ClientAuth:         tls.RequireAnyClientCert,
		InsecureSkipVerify: true, // no authority: the key is checked by hand
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			_, err := certKey(raw)
			return err
		},
	}, nil
}

func rawCerts(qc *quic.Conn) [][]byte {
	var out [][]byte
	for _, c := range qc.ConnectionState().PeerCertificates {
		out = append(out, c.Raw)
	}
	return out
}

func certKey(raw [][]byte) (ed25519.PublicKey, error) {
	if len(raw) != 1 {
		return nil, ErrBadSignature
	}
	c, err := x509.ParseCertificate(raw[0])
	if err != nil {
		return nil, err
	}
	k, ok := c.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, ErrBadSignature
	}
	// The certificate is signed by its own key: whoever presents it holds it
	// (TLS proves that too, by the handshake's signature).
	if err := c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature); err != nil {
		return nil, err
	}
	return k, nil
}

// demuxConn passes QUIC its packets, and the meeting protocol's to the puncher.
type demuxConn struct {
	*net.UDPConn
	p *puncher
}

func (c *demuxConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, ap, err := c.UDPConn.ReadFromUDPAddrPort(b)
		if err != nil {
			return n, nil, err
		}
		if meet.Is(b[:n]) {
			c.p.handle(ap, append([]byte(nil), b[:n]...))
			continue
		}
		return n, net.UDPAddrFromAddrPort(ap), nil
	}
}

// streamConn is a QUIC stream as a connection, for HTTP. Deadlines become
// the stream's contexts; a read woken because its deadline changed is read
// again, or ends as a timeout when the new deadline has passed (net/http
// aborts a pending read so, and takes any other error for a closed client).
// The stream's read context may not change during a read (net/http sets the
// deadline from another goroutine): a new one waits in rnext, and the read
// takes it before reading again.
type streamConn struct {
	st *quic.Stream
	qc *quic.Conn

	mu       sync.Mutex
	rcancel  context.CancelFunc
	wcancel  context.CancelFunc
	rdl, wdl time.Time
	rgen     int             // read deadlines set so far
	reading  bool            // a Read is in the stream's Read
	rnext    context.Context // the read context to set before the next one
}

func newStreamConn(st *quic.Stream, qc *quic.Conn) *streamConn {
	return &streamConn{st: st, qc: qc}
}

func (c *streamConn) Read(b []byte) (int, error) {
	for {
		c.mu.Lock()
		gen := c.rgen
		if c.rnext != nil {
			c.st.SetReadContext(c.rnext)
			c.rnext = nil
		}
		c.reading = true
		c.mu.Unlock()
		n, err := c.st.Read(b)
		c.mu.Lock()
		c.reading = false
		changed, dl := c.rgen != gen, c.rdl
		c.mu.Unlock()
		if err == nil || n > 0 {
			return n, err
		}
		past := !dl.IsZero() && !time.Now().Before(dl)
		if errors.Is(err, context.DeadlineExceeded) || (changed && past) {
			return 0, os.ErrDeadlineExceeded
		}
		if changed && errors.Is(err, context.Canceled) {
			continue
		}
		return n, err
	}
}

func (c *streamConn) Write(b []byte) (int, error) {
	n, err := c.st.Write(b)
	if err == nil {
		err = c.st.Flush()
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		c.mu.Lock()
		dl := c.wdl
		c.mu.Unlock()
		if !dl.IsZero() && !time.Now().Before(dl) {
			err = os.ErrDeadlineExceeded
		}
	}
	return n, err
}

func (c *streamConn) Close() error {
	c.mu.Lock()
	if c.rcancel != nil {
		c.rcancel()
	}
	if c.wcancel != nil {
		c.wcancel()
	}
	c.mu.Unlock()
	return c.st.Close()
}

func (c *streamConn) LocalAddr() net.Addr  { return net.UDPAddrFromAddrPort(c.qc.LocalAddr()) }
func (c *streamConn) RemoteAddr() net.Addr { return net.UDPAddrFromAddrPort(c.qc.RemoteAddr()) }

func (c *streamConn) SetDeadline(t time.Time) error {
	_ = c.SetReadDeadline(t)
	return c.SetWriteDeadline(t)
}

func deadlineCtx(t time.Time) (context.Context, context.CancelFunc) {
	if t.IsZero() {
		return context.WithCancel(context.Background())
	}
	return context.WithDeadline(context.Background(), t)
}

func (c *streamConn) SetReadDeadline(t time.Time) error {
	ctx, cancel := deadlineCtx(t)
	c.mu.Lock()
	if c.reading {
		c.rnext = ctx
	} else {
		c.st.SetReadContext(ctx)
		c.rnext = nil
	}
	old := c.rcancel
	c.rcancel, c.rdl = cancel, t
	c.rgen++
	c.mu.Unlock()
	if old != nil {
		old() // wakes a read waiting on the old deadline
	}
	return nil
}

func (c *streamConn) SetWriteDeadline(t time.Time) error {
	ctx, cancel := deadlineCtx(t)
	c.st.SetWriteContext(ctx)
	c.mu.Lock()
	old := c.wcancel
	c.wcancel, c.wdl = cancel, t
	c.mu.Unlock()
	if old != nil {
		old()
	}
	return nil
}

func sameAddr(a, b netip.AddrPort) bool {
	return a.Addr().Unmap() == b.Addr().Unmap() && a.Port() == b.Port()
}

// doneCtx is already done: Conn.Wait with it says whether the connection
// is still open (context.Canceled) without waiting.
var doneCtx = func() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}()
