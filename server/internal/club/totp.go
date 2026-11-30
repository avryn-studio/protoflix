package club

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"time"

	"protoflix/server/internal/platform/totp"
)

// TOTP as RFC 6238 has it, shared with the server's own double authentication (ADR 0060): SHA-1,
// 6 digits, steps of 30 seconds, one step of tolerance either way, and a code never accepted twice.
const (
	totpStep   = totp.Step
	totpDigits = totp.Digits
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func hotp(secret []byte, counter uint64) string { return totp.HOTP(secret, counter) }

func totpStepAt(t time.Time) int64 { return totp.StepAt(t) }

// TOTPCode gives the code of a secret (in base32) at a time. For tests and tools.
func TOTPCode(secret string, t time.Time) (string, error) { return totp.Code(secret, t) }

func totpMatch(secret []byte, code string, now time.Time, lastStep int64) int64 {
	return totp.Match(secret, code, now, lastStep)
}

func newTOTPSecret() []byte { return totp.NewSecret() }

func totpURI(email string, secret []byte) string { return totp.URI(email, secret) }

// seal and unseal keep a TOTP secret encrypted at rest, bound to its account.
func (s *Service) seal(accountID string, secret []byte) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return s.aead.Seal(nonce, nonce, secret, []byte(accountID))
}

func (s *Service) unseal(accountID string, sealed []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("club: a sealed secret too short")
	}
	return s.aead.Open(nil, sealed[:n], sealed[n:], []byte(accountID))
}

// Recovery codes: 10 of "xxxx-xxxx" in lower-case base32, 40 bits each. They are
// kept as HMACs under the service's key, so a copy of the database alone does not
// let them be guessed offline.
func newRecoveryCode() string { return totp.NewRecoveryCode() }

func normalizeRecovery(code string) string { return totp.NormalizeRecovery(code) }

func (s *Service) recoveryHash(accountID, code string) string {
	return hex.EncodeToString(s.mac("recovery", accountID+":"+normalizeRecovery(code)))
}

// cleanCode keeps the digits and letters of a code typed by a person.
func cleanCode(code string) string { return totp.Clean(code) }
