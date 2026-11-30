// Package totp computes the codes of an authenticator app (RFC 6238 over RFC 4226), and the recovery
// codes that stand in for it: what the project's site (ADR 0045) and the server (ADR 0060) share.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// SHA-1, 6 digits, steps of 30 seconds, one step of tolerance either way: what every authenticator app
// reads from an otpauth:// address without being told more.
const (
	Step   = 30
	Digits = 6
	Skew   = 1
	Issuer = "ProtoFlix"
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// HOTP is RFC 4226 with a 6-digit code.
func HOTP(secret []byte, counter uint64) string {
	m := hmac.New(sha1.New, secret)
	var c [8]byte
	binary.BigEndian.PutUint64(c[:], counter)
	m.Write(c[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, v%1_000_000)
}

// StepAt is the counter of a time.
func StepAt(t time.Time) int64 { return t.Unix() / Step }

// Code gives the code of a secret (in base32) at a time. For tests and tools.
func Code(secret string, t time.Time) (string, error) {
	k, err := b32.DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", err
	}
	return HOTP(k, uint64(StepAt(t))), nil
}

// Match finds the step a code was made for, within the tolerance and after the last step used; 0 when
// none. Every candidate is computed: the time taken does not say which matched.
func Match(secret []byte, code string, now time.Time, lastStep int64) int64 {
	if len(code) != Digits {
		return 0
	}
	cur := StepAt(now)
	found := int64(0)
	for d := -Skew; d <= Skew; d++ {
		step := cur + int64(d)
		if subtle.ConstantTimeCompare([]byte(HOTP(secret, uint64(step))), []byte(code)) == 1 && step > lastStep && found == 0 {
			found = step
		}
	}
	return found
}

// NewSecret draws a 160-bit secret, the size RFC 4226 recommends.
func NewSecret() []byte {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return b
}

// Encode is a secret as an app takes it typed by hand.
func Encode(secret []byte) string { return b32.EncodeToString(secret) }

// URI is the otpauth:// address an app reads from a QR code.
func URI(account string, secret []byte) string {
	label := url.PathEscape(Issuer + ":" + account)
	q := url.Values{"secret": {Encode(secret)}, "issuer": {Issuer}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// NewRecoveryCode is "xxxx-xxxx" in lower-case base32, 40 bits.
func NewRecoveryCode() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	c := strings.ToLower(b32.EncodeToString(b))
	return c[:4] + "-" + c[4:]
}

// NormalizeRecovery is a recovery code as typed, without dashes, spaces or case; "" when it cannot be one.
func NormalizeRecovery(code string) string {
	c := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(code))
	if len(c) != 8 {
		return ""
	}
	return c
}

// Clean keeps what a person typed of a code, without spaces.
func Clean(code string) string {
	return strings.NewReplacer(" ", "", "\t", "").Replace(strings.TrimSpace(code))
}
