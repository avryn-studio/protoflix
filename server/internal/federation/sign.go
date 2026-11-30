package federation

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Requests between servers are signed one by one with the installation key
// (ADR 0050, §3): nothing a log or a proxy keeps can be replayed or reused.
//
//	protoflix-peer-v1\n<METHOD>\n<path?query>\n<link>\n<date>\n<nonce>\n<hex SHA-256 of the body>
//
// <link> is the link's id at the receiver, which knows the sender's key by it.
// Answers are signed back, over the request's own signature and the body:
//
//	protoflix-peer-answer-v2\n<the request's Protoflix-Signature>\n<hex SHA-256 of the body>
//
// The request's signature, not only its nonce: a nonce is read by anyone on
// the way, and an answer over it alone could be had from this server with a
// request of another key, or of none (security review, 2026-11-29).
const (
	HeaderKey       = "Protoflix-Key"
	HeaderLink      = "Protoflix-Link"
	HeaderDate      = "Protoflix-Date"
	HeaderNonce     = "Protoflix-Nonce"
	HeaderSignature = "Protoflix-Signature"

	requestContext = "protoflix-peer-v1"
	answerContext  = "protoflix-peer-answer-v2"
	// ClockSkew bounds how far a request's date may be from ours.
	ClockSkew = 5 * time.Minute
)

// Signature errors.
var (
	ErrUnsigned     = errors.New("federation: request not signed")
	ErrBadSignature = errors.New("federation: bad signature")
	ErrStale        = errors.New("federation: date out of the allowed window")
	ErrReplayed     = errors.New("federation: nonce already used")
)

func bodyHash(body []byte) string {
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:])
}

func requestMessage(method, uri, link, date, nonce string, body []byte) []byte {
	return []byte(strings.Join([]string{requestContext, method, uri, link, date, nonce, bodyHash(body)}, "\n"))
}

func answerMessage(request string, body []byte) []byte {
	return []byte(answerContext + "\n" + request + "\n" + bodyHash(body))
}

// answerTo is what an answer is bound to: the request's signature, which
// itself covers its nonce, method, path, link, date and body.
func answerTo(h http.Header) string { return h.Get(HeaderSignature) }

// Sign sets the signature headers of a request to the other server. uri is
// the path and query as the receiver routes them (/api/v1/…). It returns what
// the answer is signed over (VerifyAnswer).
func Sign(h http.Header, key ed25519.PrivateKey, method, uri, link string, body []byte, now time.Time) string {
	var n [16]byte
	_, _ = rand.Read(n[:])
	nonce := base64.RawURLEncoding.EncodeToString(n[:])
	date := strconv.FormatInt(now.Unix(), 10)
	sig := ed25519.Sign(key, requestMessage(method, uri, link, date, nonce, body))
	h.Set(HeaderKey, base64.RawURLEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
	h.Set(HeaderLink, link)
	h.Set(HeaderDate, date)
	h.Set(HeaderNonce, nonce)
	h.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(sig))
	return answerTo(h)
}

// Signed is what a verified request says of itself.
type Signed struct {
	Key   ed25519.PublicKey
	Link  string
	Nonce string
	// Answer is what the answer to it is signed over (SignAnswer).
	Answer string
}

// Verify checks a request's signature and date. The key is the one the
// request carries: the caller compares it with the key it pinned for the
// link, and only then keeps the nonce (NonceCache.Use): a stranger's
// requests never fill the cache. The signature is checked before the date:
// ErrStale is said only of a request its key really signed.
func Verify(h http.Header, method, uri string, body []byte, now time.Time) (Signed, error) {
	keyB, sigB, link, date, nonce := h.Get(HeaderKey), h.Get(HeaderSignature), h.Get(HeaderLink), h.Get(HeaderDate), h.Get(HeaderNonce)
	if keyB == "" || sigB == "" || date == "" || nonce == "" {
		return Signed{}, ErrUnsigned
	}
	key, err := base64.RawURLEncoding.DecodeString(keyB)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return Signed{}, ErrBadSignature
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB)
	if err != nil || len(sig) != ed25519.SignatureSize || len(nonce) > 64 || len(link) > 64 {
		return Signed{}, ErrBadSignature
	}
	sec, err := strconv.ParseInt(date, 10, 64)
	if err != nil {
		return Signed{}, ErrBadSignature
	}
	if !ed25519.Verify(key, requestMessage(method, uri, link, date, nonce, body), sig) {
		return Signed{}, ErrBadSignature
	}
	if d := now.Sub(time.Unix(sec, 0)); d > ClockSkew || d < -ClockSkew {
		return Signed{}, ErrStale
	}
	return Signed{Key: key, Link: link, Nonce: nonce, Answer: sigB}, nil
}

// SignAnswer signs an answer to a request; request is Signed.Answer.
func SignAnswer(h http.Header, key ed25519.PrivateKey, request string, body []byte) {
	h.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, answerMessage(request, body))))
}

// VerifyAnswer checks an answer against the key pinned for the link; request
// is what Sign returned.
func VerifyAnswer(h http.Header, key ed25519.PublicKey, request string, body []byte) error {
	sig, err := base64.RawURLEncoding.DecodeString(h.Get(HeaderSignature))
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(key, answerMessage(request, body), sig) {
		return ErrBadSignature
	}
	return nil
}

// Fingerprint is how people compare two servers' keys: ten bytes of its
// SHA-256, in base32, by groups of four.
func Fingerprint(key ed25519.PublicKey) string {
	sum := sha256.Sum256(key)
	s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:10])
	var b strings.Builder
	for i := 0; i < len(s); i += 4 {
		if i > 0 {
			b.WriteByte('-')
		}
		b.WriteString(s[i:min(i+4, len(s))])
	}
	return b.String()
}

// NonceCache remembers the nonces seen within twice the clock skew, in two
// windows of that length: the older is dropped whole when a new one starts,
// so nothing is ever scanned. Each owner (a link) has its share of a window:
// one link, however busy, never makes the others' requests refused.
type NonceCache struct {
	mu       sync.Mutex
	cur, old map[string]struct{}
	counts   map[string]int // nonces of each owner in cur
	since    time.Time
	max      int
	perOwner int
}

// NewNonceCache bounds each window; past max, the request is refused rather
// than a nonce forgotten early. Only requests of known links get there.
func NewNonceCache(max int) *NonceCache {
	return &NonceCache{cur: map[string]struct{}{}, old: map[string]struct{}{}, counts: map[string]int{}, max: max}
}

// PerOwner bounds what one owner keeps in a window (0: no bound but max).
func (c *NonceCache) PerOwner(n int) *NonceCache {
	c.perOwner = n
	return c
}

// Use reports whether the nonce is new, and keeps it.
func (c *NonceCache) Use(n string, now time.Time) bool { return c.UseFor("", n, now) }

// UseFor is Use for a nonce of an owner (a link), counted in its share.
func (c *NonceCache) UseFor(owner, n string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.Sub(c.since) > 2*ClockSkew {
		c.old, c.cur, c.since = c.cur, map[string]struct{}{}, now
		clear(c.counts)
	}
	k := owner + "/" + n
	if _, ok := c.cur[k]; ok {
		return false
	}
	if _, ok := c.old[k]; ok {
		return false
	}
	if len(c.cur) >= c.max || (c.perOwner > 0 && c.counts[owner] >= c.perOwner) {
		return false
	}
	c.cur[k] = struct{}{}
	c.counts[owner]++
	return true
}
