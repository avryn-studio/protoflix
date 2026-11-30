package playback

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"time"

	"protoflix/server/internal/platform/id"
)

// Playback tokens (ADR 0009): media URLs cannot always carry a header, so
// the path holds a short-lived token bound to one session:
//
//	base64url( session id (16) | expiry, Unix seconds (8) | HMAC-SHA-256 (16) )
//
// The key is derived from the server's secret key; nothing about a token
// is stored. A stolen URL works only while its session is live and the
// token has not expired.

// ErrBadToken: malformed, forged or expired.
var ErrBadToken = errors.New("playback: invalid or expired token")

// Signer issues and checks tokens.
type Signer struct{ key []byte }

// NewSigner derives the token key from the server secret key.
func NewSigner(secret []byte) *Signer {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("protoflix playback token v1"))
	return &Signer{key: m.Sum(nil)}
}

func (s *Signer) mac(body []byte) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write(body)
	return m.Sum(nil)[:16]
}

// Issue returns a token for a session, valid until exp.
func (s *Signer) Issue(sessionID id.ID, exp time.Time) string {
	b := make([]byte, 0, 40)
	b = append(b, sessionID.Bytes()...)
	b = binary.BigEndian.AppendUint64(b, uint64(exp.Unix()))
	b = append(b, s.mac(b)...)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Verify returns the session of a valid, unexpired token.
func (s *Signer) Verify(tok string, now time.Time) (id.ID, error) {
	b, err := base64.RawURLEncoding.DecodeString(tok)
	if err != nil || len(b) != 40 {
		return id.ID{}, ErrBadToken
	}
	if !hmac.Equal(b[24:], s.mac(b[:24])) {
		return id.ID{}, ErrBadToken
	}
	if int64(binary.BigEndian.Uint64(b[16:24])) < now.Unix() {
		return id.ID{}, ErrBadToken
	}
	sid, err := id.FromBytes(b[:16])
	if err != nil {
		return id.ID{}, ErrBadToken
	}
	return sid, nil
}
