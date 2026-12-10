package federation

import (
	"bytes"
	"crypto/ed25519"
	"net/http"
	"testing"
	"time"
)

// FuzzParseCode: a pasted invitation code, any text. Read or refused, never a
// panic; one read writes back to the same code.
func FuzzParseCode(f *testing.F) {
	c := Code{KeyHash: bytes.Repeat([]byte{1}, 16), Secret: bytes.Repeat([]byte{2}, 16), Invite: bytes.Repeat([]byte{3}, 16),
		Addresses: []string{"https://films.example.org", "http://192.168.1.20:8096", "https+pin://[2001:db8::1]:8443"}}
	f.Add(c.Encode())
	f.Add("pfl1.")
	f.Add("pfl1.AAAA\nBBBB")
	f.Fuzz(func(t *testing.T, s string) {
		c, err := ParseCode(s)
		if err != nil {
			return
		}
		again, err := ParseCode(c.Encode())
		if err != nil || !bytes.Equal(again.KeyHash, c.KeyHash) || !bytes.Equal(again.Secret, c.Secret) || len(again.Addresses) != len(c.Addresses) {
			t.Fatalf("written back: %v", err)
		}
	})
}

// FuzzVerify: the signature headers of a request of another server, any text.
// Never a panic, and never taken without a key that signed it.
func FuzzVerify(f *testing.F) {
	_, key, _ := ed25519.GenerateKey(nil)
	now := time.Unix(1797000000, 0)
	h := http.Header{}
	Sign(h, key, http.MethodGet, "/api/v1/federation/peer/catalog", "lnk_x", nil, now)
	f.Add(h.Get(HeaderKey), h.Get(HeaderSignature), h.Get(HeaderLink), h.Get(HeaderDate), h.Get(HeaderNonce), []byte(nil))
	f.Add("", "", "", "", "", []byte("{}"))
	f.Fuzz(func(t *testing.T, k, sig, link, date, nonce string, body []byte) {
		h := http.Header{}
		h.Set(HeaderKey, k)
		h.Set(HeaderSignature, sig)
		h.Set(HeaderLink, link)
		h.Set(HeaderDate, date)
		h.Set(HeaderNonce, nonce)
		s, err := Verify(h, http.MethodGet, "/api/v1/federation/peer/catalog", body, now)
		if err == nil && len(s.Key) != ed25519.PublicKeySize {
			t.Fatal("taken without a key")
		}
	})
}
