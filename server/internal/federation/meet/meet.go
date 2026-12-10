// Package meet is the meeting point of linked servers that neither can reach
// (ADR 0052): over UDP, a server announces the tokens of its links; when two
// addresses announce the same token, each is told the other's, and the two
// open a way through their boxes themselves. The service sees tokens and
// addresses only: no key, no name, nothing of the media.
//
// A packet starts with a zero byte, which a QUIC packet never does (its fixed
// bit is set): one socket carries both.
package meet

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/netip"
	"time"
)

// Kinds of packets.
const (
	KindRegister = 1 // server → service: the tokens it is waiting on
	KindSeen     = 2 // service → server: the address it came from
	KindIntro    = 3 // service → server: another address with one of its tokens
	KindProbe    = 4 // server → server: opens the box's way back
)

// Bounds of the protocol.
const (
	TokenSize   = 16
	CookieSize  = 16
	NonceSize   = 16
	MaxTokens   = 64
	MinRegister = 256 // a register is padded to this: no answer is bigger than its question
	headerSize  = 5
)

var magic = [4]byte{0, 'P', 'F', 'M'}

// Token is what two servers meet on.
type Token [TokenSize]byte

// Cookie is what the service gives an address in seen, and wants back in its
// next register: proof that the register comes from where it says, which a
// sender lying about its address never receives (ADR 0052, security review).
// All zeros: none yet.
type Cookie [CookieSize]byte

// Nonce is drawn by a server for each register, and the service sends it back
// in seen: a seen forged under the service's address, by someone who did not
// read the register on its way, is told apart (audit V1, 6.2). All zeros: a
// service of before, which sends none.
type Nonce [NonceSize]byte

// Tokens change every hour (links v2, audit V1, 6.2): the meeting point, or
// someone on the way, sees an hour's token, never one that follows a link
// from hour to hour. A server announces the token of this hour and of the
// one before: two clocks a few minutes apart still meet on one of them.

// Hour is the period of a token.
func Hour(t time.Time) int64 { return t.Unix() / 3600 }

// LinkToken is the token of a link for an hour. With a seed (a link made
// from a code of version 3: both servers draw it from the invitation's
// secret, which never travels), only the two servers can make it. Without one
// (a link made before), from each server's key with the id it gave the link,
// in the order of the keys: the ids were sent only to the other server, in
// signed answers (security review, 2026-11-29, P3).
func LinkToken(seed, aKey, aLink, bKey, bLink []byte, hour int64) Token {
	var t Token
	var h [8]byte
	binary.BigEndian.PutUint64(h[:], uint64(hour))
	if len(seed) > 0 {
		m := hmac.New(sha256.New, seed)
		m.Write([]byte("protoflix-meet-link-v3"))
		m.Write(h[:])
		copy(t[:], m.Sum(nil))
		return t
	}
	if string(aKey) > string(bKey) {
		aKey, aLink, bKey, bLink = bKey, bLink, aKey, aLink
	}
	d := sha256.New()
	d.Write([]byte("protoflix-meet-link-v3-ids"))
	for _, b := range [][]byte{aKey, aLink, bKey, bLink} {
		d.Write([]byte{byte(len(b))})
		d.Write(b)
	}
	d.Write(h[:])
	copy(t[:], d.Sum(nil))
	return t
}

// InviteToken is the token of an invitation for an hour, made of the SHA-256
// of its secret: the inviter keeps it, the invited server has the code. The
// parts of a code a meeting point could guess (key hash, invitation id) are
// not enough.
func InviteToken(secretHash []byte, hour int64) Token {
	var h [8]byte
	binary.BigEndian.PutUint64(h[:], uint64(hour))
	m := hmac.New(sha256.New, secretHash)
	m.Write([]byte("protoflix-meet-invite-v2"))
	m.Write(h[:])
	var t Token
	copy(t[:], m.Sum(nil))
	return t
}

// Is says whether a packet is one of this protocol, not QUIC.
func Is(b []byte) bool {
	return len(b) >= headerSize && b[0] == magic[0] && b[1] == magic[1] && b[2] == magic[2] && b[3] == magic[3]
}

// Packet is a decoded packet.
type Packet struct {
	Kind   byte
	Tokens []Token        // register
	Token  Token          // intro, probe
	Addr   netip.AddrPort // seen, intro
	Cookie Cookie         // seen, register
	Nonce  Nonce          // seen, register
}

var errBad = errors.New("meet: bad packet")

func header(kind byte) []byte {
	return append(magic[:len(magic):len(magic)], kind)
}

// Register asks the service to introduce these tokens' other ends, with the
// cookie its last seen gave (zeros the first time: then only seen comes back)
// and a nonce the seen sends back.
func Register(tokens []Token, c Cookie, n Nonce) []byte {
	if len(tokens) > MaxTokens {
		tokens = tokens[:MaxTokens]
	}
	b := append(header(KindRegister), byte(len(tokens)))
	for _, t := range tokens {
		b = append(b, t[:]...)
	}
	b = append(b, c[:]...)
	b = append(b, n[:]...)
	for len(b) < MinRegister {
		b = append(b, 0)
	}
	return b
}

// Seen tells a server its address as the service sees it, the cookie to
// send back, and the nonce of the register it answers.
func Seen(addr netip.AddrPort, c Cookie, n Nonce) []byte {
	return append(append(appendAddr(header(KindSeen), addr), c[:]...), n[:]...)
}

// Intro tells a server where the other end of a token is.
func Intro(t Token, addr netip.AddrPort) []byte {
	return appendAddr(append(header(KindIntro), t[:]...), addr)
}

// Probe is sent to the other end, to open the way back through the box.
func Probe(t Token) []byte {
	return append(header(KindProbe), t[:]...)
}

func appendAddr(b []byte, a netip.AddrPort) []byte {
	ip := a.Addr().Unmap()
	if ip.Is4() {
		v := ip.As4()
		b = append(b, 4)
		b = append(b, v[:]...)
	} else {
		v := ip.As16()
		b = append(b, 16)
		b = append(b, v[:]...)
	}
	return binary.BigEndian.AppendUint16(b, a.Port())
}

func readAddr(b []byte) (netip.AddrPort, []byte, error) {
	if len(b) < 1 {
		return netip.AddrPort{}, nil, errBad
	}
	n := int(b[0])
	if (n != 4 && n != 16) || len(b) < 1+n+2 {
		return netip.AddrPort{}, nil, errBad
	}
	ip, _ := netip.AddrFromSlice(b[1 : 1+n])
	port := binary.BigEndian.Uint16(b[1+n:])
	if port == 0 || !ip.IsValid() {
		return netip.AddrPort{}, nil, errBad
	}
	return netip.AddrPortFrom(ip, port), b[1+n+2:], nil
}

// Parse decodes a packet of this protocol.
func Parse(b []byte) (Packet, error) {
	if !Is(b) {
		return Packet{}, errBad
	}
	p := Packet{Kind: b[4]}
	rest := b[headerSize:]
	switch p.Kind {
	case KindRegister:
		if len(rest) < 1 {
			return p, errBad
		}
		n := int(rest[0])
		if n > MaxTokens || len(rest) < 1+n*TokenSize {
			return p, errBad
		}
		for i := 0; i < n; i++ {
			var t Token
			copy(t[:], rest[1+i*TokenSize:])
			p.Tokens = append(p.Tokens, t)
		}
		if tail := rest[1+n*TokenSize:]; len(tail) >= CookieSize {
			copy(p.Cookie[:], tail)
			if len(tail) >= CookieSize+NonceSize {
				copy(p.Nonce[:], tail[CookieSize:])
			}
		}
	case KindSeen:
		a, tail, err := readAddr(rest)
		if err != nil {
			return p, err
		}
		p.Addr = a
		if len(tail) >= CookieSize {
			copy(p.Cookie[:], tail)
			if len(tail) >= CookieSize+NonceSize {
				copy(p.Nonce[:], tail[CookieSize:])
			}
		}
	case KindIntro, KindProbe:
		if len(rest) < TokenSize {
			return p, errBad
		}
		copy(p.Token[:], rest)
		if p.Kind == KindIntro {
			a, _, err := readAddr(rest[TokenSize:])
			if err != nil {
				return p, err
			}
			p.Addr = a
		}
	default:
		return p, errBad
	}
	return p, nil
}
