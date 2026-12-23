// Package backup makes the encrypted backups that leave the machine (ADR
// 0070): the database and the rest of the data folder in one archive, sealed
// for a public key before anything is sent, then kept in a folder or in an
// S3-compatible storage. The server can seal a backup; only the recovery key,
// which the administrator keeps, opens it.
package backup

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"strings"
)

const (
	recoveryBytes  = 20 // 160 random bits
	recoveryChars  = 36 // 32 of them, then 4 of check
	recoveryPrefix = "PFR1"
	recoveryInfo   = "protoflix-backup-recovery-v1"
	keyIDSize      = 8
)

// crockford is Crockford's base32 alphabet (no I, L, O, U).
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// ErrBadRecoveryKey: not a recovery key, or one typed wrong. It never repeats
// what was typed.
var ErrBadRecoveryKey = errors.New("this is not a recovery key: check each group of four characters")

// ParseRecoveryKey reads a recovery key as a person writes it (spaces, dashes,
// lower case, O for 0, I or L for 1) and returns the private key it stands for.
func ParseRecoveryKey(s string) (*ecdh.PrivateKey, error) {
	if len(s) > 200 {
		return nil, ErrBadRecoveryKey
	}
	s = strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s))
	s, ok := strings.CutPrefix(s, recoveryPrefix)
	if !ok || len(s) != recoveryChars {
		return nil, ErrBadRecoveryKey
	}
	s = strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(s)
	secret := make([]byte, 0, recoveryBytes)
	var acc, bits uint32
	for i := range recoveryChars - 4 {
		v := strings.IndexByte(crockford, s[i])
		if v < 0 {
			return nil, ErrBadRecoveryKey
		}
		acc, bits = acc<<5|uint32(v), bits+5
		if bits >= 8 {
			bits -= 8
			secret = append(secret, byte(acc>>bits))
			acc &= 1<<bits - 1
		}
	}
	if recoveryCheck(secret) != s[recoveryChars-4:] {
		return nil, ErrBadRecoveryKey
	}
	seed, err := hkdf.Key(sha256.New, secret, nil, recoveryInfo, 32)
	if err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPrivateKey(seed)
}

// FormatRecoveryKey writes 20 random bytes as a recovery key. The browser does
// the same (web/src/features/admin/recoveryKey.ts): both have the same test.
func FormatRecoveryKey(secret [recoveryBytes]byte) string {
	var b strings.Builder
	var acc, bits uint32
	for _, c := range secret {
		acc, bits = acc<<8|uint32(c), bits+8
		for bits >= 5 {
			bits -= 5
			b.WriteByte(crockford[acc>>bits&31])
			acc &= 1<<bits - 1
		}
	}
	body := b.String() + recoveryCheck(secret[:])
	out := recoveryPrefix
	for i := 0; i < len(body); i += 4 {
		out += "-" + body[i:i+4]
	}
	return out
}

// recoveryCheck is the low 20 bits of the CRC-32: it tells a typing mistake,
// nothing more.
func recoveryCheck(secret []byte) string {
	c := crc32.ChecksumIEEE(secret) & (1<<20 - 1)
	return string([]byte{crockford[c>>15&31], crockford[c>>10&31], crockford[c>>5&31], crockford[c&31]})
}

// KeyID names a public key without giving it: what a backup's header carries
// and what the administrator reads.
func KeyID(pub *ecdh.PublicKey) string { return hex.EncodeToString(keyID(pub)) }

func keyID(pub *ecdh.PublicKey) []byte {
	h := sha256.Sum256(pub.Bytes())
	return h[:keyIDSize]
}
