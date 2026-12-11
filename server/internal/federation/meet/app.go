package meet

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
)

// The apps' way home (ADR 0067). A TV or a phone holds the secret of its
// device, given at its first sign-in; the server keeps its SHA-256. From that
// hash alone, both make the device's meeting token and the key it shows in
// QUIC: nothing new to hand out, nothing new to keep, and a device revoked is
// no longer announced. The meeting point cannot tell these tokens from a
// link's.

// AppALPN is the protocol of an app's connection through the boxes.
const AppALPN = "protoflix-app/1"

func appDerive(secretHash []byte, label string) []byte {
	m := hmac.New(sha256.New, secretHash)
	m.Write([]byte(label))
	return m.Sum(nil)
}

// AppToken is the token of a device for an hour.
func AppToken(secretHash []byte, hour int64) Token {
	seed := appDerive(secretHash, "protoflix-app-meet-seed-v1")
	var h [8]byte
	binary.BigEndian.PutUint64(h[:], uint64(hour))
	m := hmac.New(sha256.New, seed)
	m.Write([]byte("protoflix-meet-app-v1"))
	m.Write(h[:])
	var t Token
	copy(t[:], m.Sum(nil))
	return t
}

// AppKey is the key a device shows in its QUIC handshake.
func AppKey(secretHash []byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(appDerive(secretHash, "protoflix-app-quic-key-v1"))
}

// AppPort is the local UDP port a device tries first for an hour. The same app opened again, or after another
// network, comes from the same address over IPv6: the meeting point then replaces the end it had for the
// device rather than keep the old one beside it, which would push the server's end out until its next register
// (two ends at most per family). It changes with the hour, as the token, so it marks no one for long.
func AppPort(secretHash []byte, hour int64) int {
	seed := appDerive(secretHash, "protoflix-app-udp-port-v1")
	var h [8]byte
	binary.BigEndian.PutUint64(h[:], uint64(hour))
	m := hmac.New(sha256.New, seed)
	m.Write(h[:])
	return 33000 + int(binary.BigEndian.Uint32(m.Sum(nil))%28000)
}
