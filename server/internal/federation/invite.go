package federation

import (
	"crypto/ed25519"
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
//	pfl1.<base64url of: 2 | key hash (16) | secret (16) | invitation (16) | n | n × (length, address)>
//
// The key itself comes in the signed answer to the handshake; the receiving
// server checks it against the hash before pinning it.
const codePrefix = "pfl1."

const codeVersion = 2

// ErrBadCode: not an invitation code of this version.
var ErrBadCode = errors.New("federation: not an invitation code")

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
	for _, text := range []string{s, strings.Join(strings.Fields(s), "")} {
		for _, m := range codeInText.FindAllString(text, 4) {
			if c, err := parseCode(m); err == nil {
				return c, nil
			}
		}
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
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrBadCode
	}
	out := strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/")
	if len(out) > 200 {
		return "", ErrBadCode
	}
	return out, nil
}
