package discovery

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
)

// Fingerprint is the short form of a server's installation key (audit V1, 6.6): what the
// mDNS announcement carries ("fp=…") and a phone or TV pins, next to the whole key that
// /api/v1/server/info gives. The first 16 bytes of its SHA-256, in hex.
func Fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:16])
}

// ProofPrefix starts what a server signs to prove it holds its key: the prefix, then the
// client's nonce. No other signature of that key starts this way (federation, push relay).
const ProofPrefix = "protoflix-server-proof-v1\n"

// Proof signs a client's nonce with the installation key.
func Proof(key ed25519.PrivateKey, nonce []byte) []byte {
	return ed25519.Sign(key, append([]byte(ProofPrefix), nonce...))
}

// VerifyProof checks a proof against a pinned key: what the applications do, in Go for tests.
func VerifyProof(pub ed25519.PublicKey, nonce, proof []byte) bool {
	return len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, append([]byte(ProofPrefix), nonce...), proof)
}
