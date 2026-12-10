package meet

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
	"time"
)

// Bounds of the service.
const (
	Forget     = 90 * time.Second // an end not announced again is forgotten
	MaxEntries = 200_000
	minGap     = time.Second // between two registers of one address
	// One machine cannot fill the tables meant for everyone: so many ports, and so many new tokens per
	// Forget, from one IPv4 address or one IPv6 /64 (audit V1, 6.2). Far beyond a server's needs, a carrier
	// NAT shared by a few of them included.
	maxPortsPerIP = 64
	maxNewPerIP   = 1024
	// cookieEvery: a cookie holds for this long, and the one before it too.
	cookieEvery = 2 * time.Minute
)

type end struct {
	addr netip.AddrPort
	at   time.Time
}

// Server is the meeting point. It keeps everything in memory, and writes
// nothing of the tokens anywhere.
type Server struct {
	mu      sync.Mutex
	tokens  map[Token][]end // two ends at most, the latest
	sources map[netip.AddrPort]time.Time
	ports   map[netip.Addr]int    // sources held per machine
	made    map[netip.Addr]*quota // new tokens per machine, this Forget
	entries int
	now     func() time.Time
	secret  [32]byte // the cookies' key, never written anywhere
}

// NewServer makes an empty meeting point.
func NewServer() *Server {
	s := &Server{tokens: map[Token][]end{}, sources: map[netip.AddrPort]time.Time{}, ports: map[netip.Addr]int{}, made: map[netip.Addr]*quota{}, now: time.Now}
	_, _ = rand.Read(s.secret[:])
	return s
}

type quota struct {
	n     int
	since time.Time
}

// machine is what counts as one sender: an IPv4 address, or an IPv6 /64.
func machine(a netip.Addr) netip.Addr {
	if a.Is4() {
		return a
	}
	return netip.PrefixFrom(a, 64).Masked().Addr()
}

// cookie is the one of an address for a period.
func (s *Server) cookie(a netip.AddrPort, period int64) Cookie {
	m := hmac.New(sha256.New, s.secret[:])
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(period))
	m.Write(b[:])
	ab, _ := a.MarshalBinary()
	m.Write(ab)
	var c Cookie
	copy(c[:], m.Sum(nil))
	return c
}

// cookieFor is the cookie an address gets now; validCookie, whether one it
// sent is of now or of the period before.
func (s *Server) cookieFor(a netip.AddrPort, now time.Time) Cookie {
	return s.cookie(a, now.UnixNano()/int64(cookieEvery))
}

func (s *Server) validCookie(a netip.AddrPort, c Cookie, now time.Time) bool {
	period := now.UnixNano() / int64(cookieEvery)
	for _, p := range []int64{period, period - 1} {
		want := s.cookie(a, p)
		if hmac.Equal(want[:], c[:]) {
			return true
		}
	}
	return false
}

// Reply is a packet to send, and where.
type Reply struct {
	To   netip.AddrPort
	Data []byte
}

// Handle takes a packet from an address and says what to send back. Every
// answer to the sender, together, is no bigger than its packet. A register
// without the cookie of its address only gets seen, with that cookie: it is
// neither kept nor introduced, so an address lied about is never sent more
// than the liar sent (introductions go only to ends that proved theirs).
func (s *Server) Handle(from netip.AddrPort, b []byte) []Reply {
	from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
	p, err := Parse(b)
	if err != nil || p.Kind != KindRegister || len(b) < MinRegister || !from.IsValid() || from.Port() == 0 {
		return nil
	}
	now := s.now()
	cookie := s.cookieFor(from, now)
	if !s.validCookie(from, p.Cookie, now) {
		return []Reply{{To: from, Data: Seen(from, cookie, p.Nonce)}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, ok := s.sources[from]; ok && now.Sub(last) < minGap {
		return nil
	}
	m := machine(from.Addr())
	if _, ok := s.sources[from]; !ok {
		if len(s.sources) >= MaxEntries || s.ports[m] >= maxPortsPerIP {
			return nil
		}
		s.ports[m]++
	}
	s.sources[from] = now
	q := s.made[m]
	if q == nil || now.Sub(q.since) > Forget {
		q = &quota{since: now}
		s.made[m] = q
	}
	budget := len(b)
	seen := Seen(from, cookie, p.Nonce)
	out := []Reply{{To: from, Data: seen}}
	budget -= len(seen)
	for _, t := range p.Tokens {
		ends := s.tokens[t]
		// Two ends at most per family: a server announces over IPv4 and over
		// IPv6, and is introduced to the other's address of the same family
		// (an IPv4 address cannot reach an IPv6 one).
		kept := ends[:0:0]
		var others, apart []end
		for _, e := range ends {
			if e.addr == from || now.Sub(e.at) > Forget {
				continue
			}
			if e.addr.Addr().Is4() != from.Addr().Is4() {
				apart = append(apart, e)
				continue
			}
			kept = append(kept, e)
			others = append(others, e)
		}
		if len(kept) >= 2 {
			kept = kept[len(kept)-1:] // the newest other stays
			others = kept
		}
		kept = append(apart, kept...)
		if len(ends) == 0 {
			if s.entries >= MaxEntries || q.n >= maxNewPerIP {
				continue
			}
			s.entries++
			q.n++
		}
		s.tokens[t] = append(kept, end{addr: from, at: now})
		for _, o := range others {
			// Each told of the other; the other's packet is small and comes
			// once per register of this one, which is bigger.
			if in := Intro(t, o.addr); budget >= len(in) {
				out = append(out, Reply{To: from, Data: in})
				budget -= len(in)
			}
			out = append(out, Reply{To: o.addr, Data: Intro(t, from)})
		}
	}
	return out
}

// Sweep forgets what was not announced again.
func (s *Server) Sweep() {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for t, ends := range s.tokens {
		kept := ends[:0]
		for _, e := range ends {
			if now.Sub(e.at) <= Forget {
				kept = append(kept, e)
			}
		}
		if len(kept) == 0 {
			delete(s.tokens, t)
			s.entries--
			continue
		}
		s.tokens[t] = kept
	}
	for a, at := range s.sources {
		if now.Sub(at) > Forget {
			delete(s.sources, a)
			m := machine(a.Addr())
			if s.ports[m]--; s.ports[m] <= 0 {
				delete(s.ports, m)
			}
		}
	}
	for m, q := range s.made {
		if now.Sub(q.since) > Forget {
			delete(s.made, m)
		}
	}
}

// Size says how many tokens and addresses are held.
func (s *Server) Size() (tokens, addresses int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.tokens), len(s.sources)
}

// Serve answers on conn until ctx ends.
func (s *Server) Serve(ctx context.Context, conn *net.UDPConn) error {
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				conn.Close()
				return
			case <-t.C:
				s.Sweep()
			}
		}
	}()
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		for _, r := range s.Handle(from, buf[:n]) {
			_, _ = conn.WriteToUDPAddrPort(r.Data, r.To)
		}
	}
}
