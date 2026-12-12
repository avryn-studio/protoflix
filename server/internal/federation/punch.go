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
	"strings"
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
	// A way that died (a box that forgot it, a network left) is known after
	// punchIdle, and the next round of the meeting point opens another:
	// 2 minutes held a sync in 502 (essai N100, 2026-12-10). A beat every
	// 5 s, a few bytes, lets 4 be lost before the way is given up.
	punchIdle  = 20 * time.Second
	punchBeat  = 5 * time.Second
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
	app     bool // a device of the apps, which opens the connection itself (ADR 0067)
}

type intro struct {
	token meet.Token
	at    time.Time
}

type peerConn struct {
	qc     *quic.Conn
	at     time.Time // adopted
	rank   []byte    // the same on both sides (wayRank): of two ways, both keep the smaller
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
	addr    string         // the meeting point
	meetAP  netip.AddrPort // the meeting point over IPv4
	meetAP6 netip.AddrPort // and over IPv6, when it has an address there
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
	seen6   netip.AddrPort // the address the meeting point sees over IPv6
	seenAt  time.Time
	cookie  meet.Cookie  // the meeting point's, for the address it sees here
	cookie6 meet.Cookie  // the same over IPv6
	nonces  []meet.Nonce // of the last registers: a seen answers one of them (audit V1, 6.2)
	// reregAt: when a new cookie last called for a register. A "seen" is believed on its source address,
	// which anyone can write: one register at a time, every 5 s at most (audit V1, 6.2).
	reregAt time.Time
	// invited: the key of the connection taken on each invitation's token.
	invited map[meet.Token]string
	now     chan struct{}
	// apps: the ways the TV and the phones opened here (ADR 0067): the keys of the devices announced,
	// the handler of the API that serves them, and one connection per device.
	apps away
	// regMu, regAt: one register at a time, a second apart.
	regMu sync.Mutex
	regAt time.Time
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
	// Seen6: the address seen over IPv6, which needs no box's port and often goes straight through.
	Seen6 string `json:"seen_ipv6,omitempty"`
}

// Meet reports the state of the way through the meeting point.
func (s *Service) Meet() MeetState {
	p := s.punch
	p.mu.Lock()
	defer p.mu.Unlock()
	st := MeetState{On: p.on && p.conn != nil}
	if st.On && (p.seen.IsValid() || p.seen6.IsValid()) {
		if p.seen.IsValid() {
			st.Seen = p.seen.String()
		}
		if p.seen6.IsValid() {
			st.Seen6 = p.seen6.String()
		}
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
	// One socket for IPv4 and IPv6 (where the system has IPv6): the meeting
	// point is reached over both, and a way through opens over either.
	c, err := net.ListenUDP("udp", &net.UDPAddr{})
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
	p.seen, p.seen6 = netip.AddrPort{}, netip.AddrPort{}
	p.cookie, p.cookie6 = meet.Cookie{}, meet.Cookie{}
	p.nonces = nil
	p.mu.Unlock()
	if ep == nil {
		return
	}
	cancel()
	for _, pc := range peers {
		pc.close()
	}
	p.dropApps(nil)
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
	now := s.now()
	hours := meetHours(now)
	if links, err := s.store.Links(ctx, nil); err == nil {
		for _, l := range links {
			if l.State != StateActive || len(l.PeerKey) != ed25519.PublicKeySize || l.PeerLinkID == (id.ID{}) {
				continue
			}
			for _, h := range hours {
				tokens[meet.LinkToken(l.MeetSeed, s.pub, l.ID[:], l.PeerKey, l.PeerLinkID[:], h)] = tokenInfo{key: l.PeerKey, dial: bytes.Compare(s.pub, l.PeerKey) < 0}
			}
		}
	}
	if invs, err := s.store.Invites(ctx, nil); err == nil {
		for _, inv := range invs {
			if inv.UsedAt == nil && inv.ExpiresAt.After(now) && len(inv.SecretHash) > 0 {
				for _, h := range hours {
					tokens[meet.InviteToken(inv.SecretHash, h)] = tokenInfo{invite: true}
				}
			}
		}
	}
	appKeys := p.appTokens(ctx, hours, tokens)
	p.mu.Lock()
	for t, ti := range p.extra {
		tokens[t] = ti
	}
	p.tokens = tokens
	p.apps.keys = appKeys
	defer p.dropApps(appKeys)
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
	ips, err := net.DefaultResolver.LookupNetIP(rctx, "ip", hostPart(addr))
	if err != nil || len(ips) == 0 {
		s.log.DebugContext(ctx, "federation: meeting point not found", slog.String("address", addr), slog.Any("error", err))
		return
	}
	var ap4, ap6 netip.AddrPort
	for _, ip := range ips {
		ip = ip.Unmap()
		switch {
		case ip.Is4() && !ap4.IsValid():
			ap4 = netip.AddrPortFrom(ip, portPart(addr))
		case ip.Is6() && !ap6.IsValid():
			ap6 = netip.AddrPortFrom(ip, portPart(addr))
		}
	}
	p.mu.Lock()
	p.meetAP, p.meetAP6 = ap4, ap6
	p.mu.Unlock()
	list := make([]meet.Token, 0, len(tokens))
	for t := range tokens {
		list = append(list, t)
	}
	// The service drops a register less than a second after the last from this address: one called
	// for at once (a device, a link, the switch) waits its turn rather than being lost until the next round.
	p.regMu.Lock()
	defer p.regMu.Unlock()
	for len(list) > 0 {
		if wait := time.Until(p.regAt.Add(1100 * time.Millisecond)); wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
		p.regAt = time.Now()
		n := min(len(list), meet.MaxTokens)
		p.mu.Lock()
		cookie, cookie6 := p.cookie, p.cookie6
		nonce, nonce6 := p.newNonce(), p.newNonce()
		p.mu.Unlock()
		if ap4.IsValid() {
			_, _ = conn.WriteToUDPAddrPort(meet.Register(list[:n], cookie, nonce), ap4)
		}
		if ap6.IsValid() {
			// Fails at once on a machine with no IPv6 route: nothing to do then.
			_, _ = conn.WriteToUDPAddrPort(meet.Register(list[:n], cookie6, nonce6), ap6)
		}
		list = list[n:] // the next part waits its second too (audit V1, 6.2)
	}
}

// newNonce draws the nonce of a register and keeps it, with the few before:
// a seen may answer one sent just before the last. Under p.mu.
func (p *puncher) newNonce() meet.Nonce {
	var n meet.Nonce
	_, _ = rand.Read(n[:])
	p.nonces = append(p.nonces, n)
	if len(p.nonces) > 16 {
		p.nonces = p.nonces[len(p.nonces)-16:]
	}
	return n
}

// sentNonce: a seen answers a register of this server; one forged under the
// meeting point's address by someone who did not read it is not taken. Under p.mu.
func (p *puncher) sentNonce(n meet.Nonce) bool {
	if n == (meet.Nonce{}) {
		return false
	}
	for _, m := range p.nonces {
		if m == n {
			return true
		}
	}
	return false
}

// meetHours: the tokens announced are those of this hour and of the one
// before, so two servers whose clocks are a few minutes apart share one.
func meetHours(now time.Time) []int64 {
	h := meet.Hour(now)
	return []int64{h, h - 1}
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
	over6 := p.meetAP6.IsValid() && from == p.meetAP6
	fromMeet := (p.meetAP.IsValid() && from == p.meetAP) || over6
	switch {
	case pk.Kind == meet.KindSeen && fromMeet && p.sentNonce(pk.Nonce):
		seen, cookie := &p.seen, &p.cookie
		if over6 {
			seen, cookie = &p.seen6, &p.cookie6
		}
		*seen, p.seenAt = pk.Addr, p.s.now()
		fresh := pk.Cookie != *cookie && p.s.now().Sub(p.reregAt) >= 5*time.Second
		*cookie = pk.Cookie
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
	if addr == p.seen || addr == p.seen6 {
		return // this server itself, announcing over its other family
	}
	if p.intros[addr].token != t && !p.introBudget(t) {
		return
	}
	p.intros[addr] = intro{token: t, at: p.s.now()}
	conn := p.conn
	k := dialKey(t, ti)
	// A connection to another address of the same family is stale: the other
	// server moved (another network, a box that changed its port). It is
	// replaced. One open over the other family covers the link: the meeting
	// point introduces both families at each round, and taking one for the
	// other would close a working way every 25 s.
	busy := p.dialing[k+addr.String()]
	if ti.key != nil {
		pc := p.peers[string(ti.key)]
		busy = busy || (pc != nil && covers(pc.qc.RemoteAddr(), addr))
		// An invitation of the same server being dialed there: its way serves the link.
		busy = busy || p.dialing["h:"+string(KeyHash(ti.key))+"@"+addr.String()]
	}
	if ti.pinHash != nil {
		// A link of the same server being dialed there: its way serves the
		// invitation (waitersFor), one dial and not two that close each other.
		at := "@" + addr.String()
		for d := range p.dialing {
			if kb, ok := strings.CutPrefix(d, "k:"); ok && strings.HasSuffix(kb, at) &&
				bytes.Equal(KeyHash(ed25519.PublicKey(strings.TrimSuffix(kb, at))), ti.pinHash) {
				busy = true
			}
		}
	}
	if ti.pinHash != nil {
		// The inviter, already reached: on the other hour's token, or for a
		// link the two servers already have. That way serves this invitation:
		// a second dial would be refused as busy, and the wait would time out
		// (essai N100, 2026-12-10).
		for k, pc := range p.peers {
			if bytes.Equal(KeyHash(ed25519.PublicKey(k)), ti.pinHash) && covers(pc.qc.RemoteAddr(), addr) {
				busy = true
				for _, w := range p.waiters[t] {
					select {
					case w <- pc:
					default:
					}
				}
				delete(p.waiters, t)
			}
		}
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
	// An invitation being accepted: by its code, not by its token. It
	// announces the tokens of two hours, and is introduced on both: one dial,
	// or the second would take the place of the first mid-handshake.
	if ti.pinHash != nil {
		return "h:" + string(ti.pinHash) + "@"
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
	tc.NextProtos = []string{punchALPN} // a server dials a server, never as an app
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
		if qc.ConnectionState().NegotiatedProtocol == meet.AppALPN {
			p.acceptApp(qc, key)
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
	pc := &peerConn{qc: qc, key: key, ln: newChanListener(), at: p.s.now(), rank: wayRank(qc)}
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

	// Kept or not, in one hold of the lock: two connections adopted at once
	// would each find none and the second close the first.
	p.mu.Lock()
	old := p.peers[string(key)]
	if old != nil && p.s.now().Sub(old.at) < 10*time.Second && old.qc.Wait(doneCtx) == context.Canceled && !takesPlace(pc.rank, old.rank) {
		// Two dials met: the announced port and the one learnt from a probe,
		// or both servers at once (a link's token and an invitation's). Both
		// sides keep the same one, whatever the order they came in, or each
		// would close the other's. What waits for this key takes it.
		waiters := p.waitersFor(t, key)
		p.mu.Unlock()
		qc.Abort(nil)
		serve(waiters, old)
		return
	}
	p.peers[string(key)] = pc
	waiters := p.waitersFor(t, key)
	p.mu.Unlock()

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
	if old != nil {
		old.close()
	}
	serve(waiters, pc)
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

// waitersFor takes what waits on this token, and the invitations being
// accepted whose code names this key: a way opened for a link serves them
// (one dial between two servers, not one per token). Under p.mu.
func (p *puncher) waitersFor(t meet.Token, key ed25519.PublicKey) []chan *peerConn {
	ws := p.waiters[t]
	delete(p.waiters, t)
	kh := KeyHash(key)
	for tok, ti := range p.extra {
		if ti.pinHash != nil && bytes.Equal(ti.pinHash, kh) && len(p.waiters[tok]) > 0 {
			ws = append(ws, p.waiters[tok]...)
			delete(p.waiters, tok)
		}
	}
	return ws
}

// serve hands the way to each wait; one wait may watch two tokens (two hours): it takes the first.
func serve(waiters []chan *peerConn, pc *peerConn) {
	for _, w := range waiters {
		select {
		case w <- pc:
		default:
		}
	}
}

// wayRank orders the ways between two servers alike on both sides: bytes
// drawn from the connection's TLS secrets, which both ends share and no one
// else knows.
func wayRank(qc *quic.Conn) []byte {
	cs := qc.ConnectionState()
	b, err := cs.ExportKeyingMaterial("protoflix-way-rank-v1", nil, 16)
	if err != nil {
		return nil
	}
	return b
}

// takesPlace: a new way replaces a young one when it ranks before it.
func takesPlace(newRank, oldRank []byte) bool {
	return newRank != nil && oldRank != nil && bytes.Compare(newRank, oldRank) < 0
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
func (p *puncher) awaitInvite(ctx context.Context, keyHash, secretHash []byte) (ed25519.PublicKey, error) {
	p.mu.Lock()
	on := p.on
	p.mu.Unlock()
	if !on {
		return nil, ErrMeetOff
	}
	if err := p.start(); err != nil {
		return nil, ErrMeetOff
	}
	// The tokens of this hour and the one before; a wait past the hour adds the next.
	w := make(chan *peerConn, 1)
	var ts []meet.Token
	watch := func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, h := range meetHours(p.s.now()) {
			t := meet.InviteToken(secretHash, h)
			if _, ok := p.extra[t]; ok {
				continue
			}
			ts = append(ts, t)
			p.extra[t] = tokenInfo{invite: true, dial: true, pinHash: keyHash}
			p.waiters[t] = append(p.waiters[t], w)
		}
	}
	watch()
	defer func() {
		p.mu.Lock()
		for _, t := range ts {
			delete(p.extra, t)
			delete(p.waiters, t)
		}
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
			for _, t := range ts {
				p.waiters[t] = append(p.waiters[t], w)
			}
			p.mu.Unlock()
		case <-again.C:
			watch()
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
		NextProtos:         []string{punchALPN, meet.AppALPN}, // the servers' first: chosen by order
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
		// On a socket for both families, an IPv4 sender comes as ::ffff:a.b.c.d:
		// QUIC sees it as the IPv4 address it dialled, or it drops the answers.
		return n, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())), nil
	}
}

// streamConn is a QUIC stream as a connection, for HTTP. As net.Conn promises,
// its calls may come from several goroutines at once (net/http sets deadlines
// and closes from others than the one that reads or writes), save two reads or
// two writes together. The stream itself does not allow it: see streamDeadline.
type streamConn struct {
	st   *quic.Stream
	qc   *quic.Conn
	r, w streamDeadline
}

func newStreamConn(st *quic.Stream, qc *quic.Conn) *streamConn {
	c := &streamConn{st: st, qc: qc}
	c.r.apply, c.w.apply = st.SetReadContext, st.SetWriteContext
	return c
}

// streamDeadline is the deadline of one direction of a stream, given to it as
// a context. The stream's context may not change during a call that reads it:
// a new one then waits in next, and the old one is cancelled, which wakes the
// call; do takes the new one and calls again.
type streamDeadline struct {
	apply func(context.Context) // the stream's SetReadContext or SetWriteContext

	mu     sync.Mutex
	at     time.Time
	cancel context.CancelFunc // of the last context
	gen    int                // deadlines set so far
	busy   bool               // a call is in the stream
	next   context.Context    // to apply before the next call
}

func (d *streamDeadline) set(t time.Time) {
	var ctx context.Context
	var cancel context.CancelFunc
	if t.IsZero() {
		ctx, cancel = context.WithCancel(context.Background())
	} else {
		ctx, cancel = context.WithDeadline(context.Background(), t)
	}
	d.mu.Lock()
	if d.busy {
		d.next = ctx
	} else {
		d.apply(ctx)
	}
	old := d.cancel
	d.cancel, d.at = cancel, t
	d.gen++
	d.mu.Unlock()
	if old != nil {
		old() // wakes a call waiting on the old deadline
	}
}

// do runs call, a read or a write of the stream, and runs it again when it was
// woken only because the deadline changed. It ends as a timeout when the
// deadline has passed (net/http aborts a pending read so, and takes any other
// error for a closed client).
func (d *streamDeadline) do(call func() error) error {
	for {
		d.mu.Lock()
		gen := d.gen
		if d.next != nil {
			d.apply(d.next)
			d.next = nil
		}
		d.busy = true
		d.mu.Unlock()
		err := call()
		d.mu.Lock()
		d.busy = false
		changed, at := d.gen != gen, d.at
		if d.next != nil {
			d.apply(d.next)
			d.next = nil
		}
		d.mu.Unlock()
		if err == nil {
			return nil
		}
		past := !at.IsZero() && !time.Now().Before(at)
		if errors.Is(err, context.DeadlineExceeded) || (changed && past) {
			return os.ErrDeadlineExceeded
		}
		if !changed || !errors.Is(err, context.Canceled) {
			return err
		}
	}
}

// release frees the timer of the last deadline.
func (d *streamDeadline) release() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cancel != nil {
		d.cancel()
	}
}

func (c *streamConn) Read(b []byte) (int, error) {
	var n int
	var end error // came with the last bytes
	err := c.r.do(func() (err error) {
		if n, err = c.st.Read(b); n > 0 {
			end, err = err, nil
		}
		return err
	})
	if err == nil {
		err = end
	}
	return n, err
}

func (c *streamConn) Write(b []byte) (int, error) {
	var n int
	err := c.w.do(func() error {
		m, err := c.st.Write(b[n:]) // the rest, when woken in the middle
		n += m
		return err
	})
	if err == nil {
		err = c.st.Flush()
	}
	return n, err
}

// Close ends both directions, which wakes the calls that wait. What was
// written is still sent, as by a TCP connection. The stream's own Close would
// wait for the other end to acknowledge it, for as long as the write context
// allows: it would read that context while SetWriteDeadline may change it,
// and hold http.Server.Close, which closes its connections one by one.
func (c *streamConn) Close() error {
	err := errors.Join(c.st.CloseRead(), c.st.CloseWrite())
	c.r.release()
	c.w.release()
	return err
}

func (c *streamConn) LocalAddr() net.Addr  { return net.UDPAddrFromAddrPort(c.qc.LocalAddr()) }
func (c *streamConn) RemoteAddr() net.Addr { return net.UDPAddrFromAddrPort(c.qc.RemoteAddr()) }

func (c *streamConn) SetDeadline(t time.Time) error {
	c.r.set(t)
	c.w.set(t)
	return nil
}
func (c *streamConn) SetReadDeadline(t time.Time) error  { c.r.set(t); return nil }
func (c *streamConn) SetWriteDeadline(t time.Time) error { c.w.set(t); return nil }

func sameAddr(a, b netip.AddrPort) bool {
	return a.Addr().Unmap() == b.Addr().Unmap() && a.Port() == b.Port()
}

// covers: a way open at the address open stands for one at addr. The same
// address, or another family: two families of one server are not a move.
func covers(open, addr netip.AddrPort) bool {
	return sameAddr(open, addr) || open.Addr().Unmap().Is4() != addr.Addr().Unmap().Is4()
}

// doneCtx is already done: Conn.Wait with it says whether the connection
// is still open (context.Canceled) without waiting.
var doneCtx = func() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}()
