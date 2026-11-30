package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// newSecret returns a random URL-safe secret of n bytes and its SHA-256.
// Session tokens and device secrets use 32 bytes; invitation codes 18.
func newSecret(n int) (string, []byte) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("identity: crypto/rand: " + err.Error())
	}
	s := base64.RawURLEncoding.EncodeToString(b)
	return s, hashSecret(s)
}

// hashSecret is how secrets are looked up: only the hash is stored, so a
// database leak does not reveal usable tokens. A plain SHA-256 is enough:
// the secrets are random and long, unlike passwords.
func hashSecret(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// maxSecretLen rejects absurd inputs before hashing them.
const maxSecretLen = 256
