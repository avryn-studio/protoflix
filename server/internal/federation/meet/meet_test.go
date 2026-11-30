package meet

import (
	"bytes"
	"net/netip"
	"testing"
	"time"
)

func TestPackets(t *testing.T) {
	a := LinkToken([]byte("key-a"), []byte("link-a"), []byte("key-b"), []byte("link-b"))
	if a != LinkToken([]byte("key-b"), []byte("link-b"), []byte("key-a"), []byte("link-a")) {
		t.Fatal("a link's token depends on which side makes it")
	}
	if a == LinkToken([]byte("key-a"), []byte("link-a"), []byte("key-c"), []byte("link-b")) {
		t.Fatal("two links, one token")
	}
	// The keys alone do not make it: the ids of the link count.
	if a == LinkToken([]byte("key-a"), []byte("link-x"), []byte("key-b"), []byte("link-b")) {
		t.Fatal("a token made without the link's ids")
	}
	reg := Register([]Token{a}, Cookie{})
	if len(reg) != MinRegister || !Is(reg) || reg[0] != 0 {
		t.Fatalf("register: %d bytes", len(reg))
	}
	p, err := Parse(reg)
	if err != nil || p.Kind != KindRegister || len(p.Tokens) != 1 || p.Tokens[0] != a {
		t.Fatalf("%+v %v", p, err)
	}
	for _, addr := range []string{"203.0.113.7:41000", "[2001:db8::1]:7845"} {
		ap := netip.MustParseAddrPort(addr)
		p, err = Parse(Intro(a, ap))
		if err != nil || p.Kind != KindIntro || p.Token != a || p.Addr != ap {
			t.Fatalf("intro %s: %+v %v", addr, p, err)
		}
		p, err = Parse(Seen(ap, Cookie{7}))
		if err != nil || p.Addr != ap || p.Cookie != (Cookie{7}) {
			t.Fatalf("seen %s: %+v %v", addr, p, err)
		}
	}
	// A QUIC packet (fixed bit set) is never taken for one of these.
	if Is([]byte{0xc0, 'P', 'F', 'M', 1}) || Is([]byte{0x40, 0, 0, 0, 0}) {
		t.Fatal("QUIC taken for meet")
	}
	for _, bad := range [][]byte{nil, {0, 'P', 'F', 'M'}, {0, 'P', 'F', 'M', 9}, {0, 'P', 'F', 'M', KindRegister, 3, 1}, {0, 'P', 'F', 'M', KindIntro, 1, 2}} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("parsed %v", bad)
		}
	}
}

func TestServerIntroduces(t *testing.T) {
	s := NewServer()
	now := time.Unix(1_000_000, 0)
	s.now = func() time.Time { return now }
	tok := LinkToken([]byte("a"), []byte("1"), []byte("b"), []byte("2"))
	other := LinkToken([]byte("a"), []byte("1"), []byte("c"), []byte("3"))
	pa := netip.MustParseAddrPort("198.51.100.1:40000")
	pb := netip.MustParseAddrPort("203.0.113.2:50000")

	// Alone: told its address, nothing else.
	r := s.Handle(pa, Register([]Token{tok, other}, s.cookieFor(pa, now)))
	if len(r) != 1 || r[0].To != pa {
		t.Fatalf("alone: %+v", r)
	}
	if p, _ := Parse(r[0].Data); p.Kind != KindSeen || p.Addr != pa {
		t.Fatalf("seen: %+v", p)
	}
	// The other end comes: each is told of the other.
	now = now.Add(2 * time.Second)
	r = s.Handle(pb, Register([]Token{tok}, s.cookieFor(pb, now)))
	got := map[netip.AddrPort]netip.AddrPort{}
	for _, x := range r {
		p, _ := Parse(x.Data)
		if p.Kind == KindIntro {
			if p.Token != tok {
				t.Fatal("introduced on the wrong token")
			}
			got[x.To] = p.Addr
		}
	}
	if got[pa] != pb || got[pb] != pa || len(got) != 2 {
		t.Fatalf("introductions: %v", got)
	}
	// Too soon again: nothing.
	if r := s.Handle(pb, Register([]Token{tok}, s.cookieFor(pb, now))); r != nil {
		t.Fatalf("a register each second at most: %+v", r)
	}
	// What the sender receives is never bigger than what it sent.
	now = now.Add(2 * time.Second)
	reg := Register([]Token{tok}, s.cookieFor(pb, now))
	size := 0
	for _, x := range s.Handle(pb, reg) {
		if x.To == pb {
			size += len(x.Data)
		}
	}
	if size > len(reg) {
		t.Fatalf("%d bytes back for %d", size, len(reg))
	}
	// A register not padded is ignored.
	short := Register([]Token{tok}, s.cookieFor(pa, now))[:headerSize+1+TokenSize]
	now = now.Add(2 * time.Second)
	if r := s.Handle(pa, short); r != nil {
		t.Fatal("short register answered")
	}
	// Forgotten after a while.
	now = now.Add(Forget + time.Second)
	s.Sweep()
	if tokens, addrs := s.Size(); tokens != 0 || addrs != 0 {
		t.Fatalf("kept %d tokens, %d addresses", tokens, addrs)
	}
	// A third address on a token: introduced to the newest only.
	pc := netip.MustParseAddrPort("192.0.2.3:1234")
	s.Handle(pa, Register([]Token{tok}, s.cookieFor(pa, now)))
	now = now.Add(2 * time.Second)
	s.Handle(pb, Register([]Token{tok}, s.cookieFor(pb, now)))
	now = now.Add(2 * time.Second)
	n := 0
	for _, x := range s.Handle(pc, Register([]Token{tok}, s.cookieFor(pc, now))) {
		if p, _ := Parse(x.Data); p.Kind == KindIntro && x.To != pc {
			n++
			if x.To != pb {
				t.Fatalf("introduced to %v", x.To)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d introductions", n)
	}
	if !bytes.Equal(Probe(tok)[:headerSize], []byte{0, 'P', 'F', 'M', KindProbe}) {
		t.Fatal("probe")
	}
}

// A register under an address it does not come from is answered by seen
// alone, to that address, and kept nowhere: the service sends no one more
// than was sent under their name (security review, 2026-11-29, M1).
func TestSpoofedRegisterNotIntroduced(t *testing.T) {
	s := NewServer()
	now := time.Unix(1_000_000, 0)
	s.now = func() time.Time { return now }
	toks := make([]Token, MaxTokens)
	for i := range toks {
		toks[i][0], toks[i][1] = byte(i), 1
	}
	victim := netip.MustParseAddrPort("198.51.100.7:443")
	w := netip.MustParseAddrPort("203.0.113.1:2000")
	in, toVictim := 0, 0
	for round := range 50 {
		now = now.Add(1100 * time.Millisecond)
		v := netip.AddrPortFrom(victim.Addr(), uint16(1000+round))
		// Lying about the source: no cookie of that address.
		pk := Register(toks, Cookie{1, 2, 3})
		in += len(pk)
		for _, r := range s.Handle(v, pk) {
			if r.To.Addr() == victim.Addr() {
				toVictim += len(r.Data)
			}
		}
		pk = Register(toks, s.cookieFor(w, now))
		in += len(pk)
		for _, r := range s.Handle(w, pk) {
			if r.To.Addr() == victim.Addr() {
				toVictim += len(r.Data)
			}
		}
	}
	if toVictim*10 > in {
		t.Fatalf("the victim got %d bytes for %d sent", toVictim, in)
	}
	// The cookie of the period before still holds; older ones do not.
	c := s.cookieFor(w, now)
	if !s.validCookie(w, c, now.Add(cookieEvery)) || s.validCookie(w, c, now.Add(3*cookieEvery)) {
		t.Fatal("cookie periods")
	}
	if s.validCookie(victim, c, now) {
		t.Fatal("a cookie holds for another address")
	}
}
