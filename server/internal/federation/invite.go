package federation

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// An invitation code holds what the other server needs to reach this one and
// to be sure it is this one (ADR 0050, §1), packed short enough to send in a
// message:
//
//	pfl1.<base64url of: 3 | key hash (16) | secret (16) | invitation (16) | n | n × (length, address)>
//
// The key itself comes in the signed answer to the handshake; the receiving
// server checks it against the hash before pinning it.
//
// Version 3 (links v2, audit V1, 6.1): the secret no longer travels. The
// server that accepts sends a proof bound to its own key and link
// (InviteProof); whoever answers at an address of the code, a device that took
// a home address over or someone on the way, learns nothing it could use.
// A server of version 2 cannot read a code of version 3, so it never sends
// the secret for one; a code of version 2 is refused here (ErrOldCode).
const codePrefix = "pfl1."

const codeVersion = 3

// ErrBadCode: not an invitation code of this version.
var ErrBadCode = errors.New("federation: not an invitation code")

// ErrOldCode: a code of a server not up to date with links v2.
var ErrOldCode = errors.New("federation: invitation code of an older version")

// InviteProof proves, without giving it, that the server of this key, for
// this link, holds the code's secret: an HMAC keyed by the SHA-256 of the
// secret, the one thing the inviting server keeps of it.
func InviteProof(secretHash []byte, key ed25519.PublicKey, link, invite string) []byte {
	m := hmac.New(sha256.New, secretHash)
	m.Write([]byte("protoflix-invite-proof-v1"))
	for _, b := range [][]byte{key, []byte(link), []byte(invite)} {
		m.Write([]byte{byte(len(b))})
		m.Write(b)
	}
	return m.Sum(nil)
}

// LinkSeed is what both servers of a link draw from the invitation's secret
// and from the X25519 keys they traded at the handshake, then forgot: the
// tokens of the meeting point come from it. Whoever reads the code one day
// (a message kept) cannot make them, nor whoever saw only the handshake
// (security review of links v2, M1).
func LinkSeed(secretHash, shared []byte) []byte {
	m := hmac.New(sha256.New, secretHash)
	m.Write([]byte("protoflix-link-seed-v2"))
	m.Write(shared)
	return m.Sum(nil)
}

// meetShared: the X25519 secret of a handshake, from this side's key of the
// handshake and the other's. A key that is not one (or a low-order point,
// which would give zero) is refused.
func meetShared(mine *ecdh.PrivateKey, theirs []byte) ([]byte, error) {
	pub, err := ecdh.X25519().NewPublicKey(theirs)
	if err != nil {
		return nil, err
	}
	return mine.ECDH(pub)
}

// Code is the content of an invitation code.
type Code struct {
	KeyHash   []byte // first 16 bytes of the SHA-256 of the inviting server's key
	Secret    []byte // 16 bytes
	Invite    []byte // the invitation's id, 16 bytes
	Addresses []string
}

// KeyHash is what a code carries of a key.
func KeyHash(key ed25519.PublicKey) []byte {
	h := sha256.Sum256(key)
	return h[:16]
}

// Encode returns the code to hand over.
func (c Code) Encode() string {
	b := make([]byte, 0, 64+32*len(c.Addresses))
	b = append(b, codeVersion)
	b = append(b, c.KeyHash...)
	b = append(b, c.Secret...)
	b = append(b, c.Invite...)
	b = append(b, byte(len(c.Addresses)))
	for _, a := range c.Addresses {
		b = append(b, byte(len(a)))
		b = append(b, a...)
	}
	return codePrefix + base64.RawURLEncoding.EncodeToString(b)
}

var codeInText = regexp.MustCompile(`pfl1\.[A-Za-z0-9_-]{40,1000}`)

// ParseCode reads a code, found anywhere in a text: a whole message pasted
// will do, as will a code broken over lines.
func ParseCode(s string) (Code, error) {
	// As written first (a code on its line of a message), then without the
	// breaks a copy may have put in it.
	old := false
	for _, text := range []string{s, strings.Join(strings.Fields(s), "")} {
		for _, m := range codeInText.FindAllString(text, 4) {
			c, err := parseCode(m)
			if err == nil {
				return c, nil
			}
			old = old || errors.Is(err, ErrOldCode)
		}
	}
	if old {
		return Code{}, ErrOldCode
	}
	return Code{}, ErrBadCode
}

func parseCode(m string) (Code, error) {
	// Words glued after a code broken over lines come after its last byte:
	// the code says its own length, what follows is ignored.
	enc := m[len(codePrefix):]
	if len(enc)%4 == 1 {
		enc = enc[:len(enc)-1]
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(enc)
	if err != nil {
		b, err = base64.RawURLEncoding.DecodeString(enc[:len(enc)/4*4])
	}
	if err == nil && len(b) > 0 && b[0] == codeVersion-1 {
		return Code{}, ErrOldCode
	}
	if err != nil || len(b) < 1+16*3+1 || b[0] != codeVersion {
		return Code{}, ErrBadCode
	}
	c := Code{KeyHash: b[1:17], Secret: b[17:33], Invite: b[33:49]}
	n, rest := int(b[49]), b[50:]
	if n == 0 || n > 8 {
		return Code{}, ErrBadCode
	}
	for range n {
		if len(rest) < 1 || len(rest) < 1+int(rest[0]) {
			return Code{}, ErrBadCode
		}
		a := string(rest[1 : 1+int(rest[0])])
		rest = rest[1+int(rest[0]):]
		ca, err := CleanAddress(a)
		if err != nil {
			return Code{}, ErrBadCode
		}
		c.Addresses = append(c.Addresses, ca)
	}
	return c, nil
}

// CleanAddress keeps the scheme, host and path of a server's address.
func CleanAddress(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "https+pin") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrBadCode
	}
	out := strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/")
	if len(out) > 200 {
		return "", ErrBadCode
	}
	return out, nil
}
