package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/argon2"
)

// Argon2Params are the Argon2id cost parameters.
type Argon2Params struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
}

// DefaultArgon2 follows the OWASP Password Storage Cheat Sheet minimum for
// Argon2id (19 MiB, 2 iterations, 1 lane). Verified 2026-11-05; re-check
// when changing it. Raising it re-hashes passwords at the next sign-in.
var DefaultArgon2 = Argon2Params{MemoryKiB: 19 * 1024, Iterations: 2, Parallelism: 1}

const (
	saltLen = 16
	keyLen  = 32
)

// Hasher hashes and verifies secrets with Argon2id. A semaphore bounds how
// many hashes run at once: each one allocates MemoryKiB, so a burst of
// sign-in attempts must not exhaust the memory of a small home server.
//
// The queue in front of it is bounded too (audit V1, 2.9): past a few waiting
// requests per slot, or after hashWait, a request is turned away as "too many
// attempts" instead of holding a goroutine and its connection.
type Hasher struct {
	params  Argon2Params
	slots   chan struct{}
	waiting atomic.Int32
	maxWait int32
}

const (
	waitPerSlot = 8
	hashWait    = 15 * time.Second
	busyRetry   = 5 * time.Second
)

// NewHasher returns a hasher allowing maxConcurrent simultaneous hashes.
func NewHasher(p Argon2Params, maxConcurrent int) *Hasher {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	return &Hasher{params: p, slots: make(chan struct{}, maxConcurrent), maxWait: int32(waitPerSlot * maxConcurrent)}
}

func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.slots <- struct{}{}:
		return nil
	default:
	}
	if h.waiting.Add(1) > h.maxWait {
		h.waiting.Add(-1)
		return rateLimited(busyRetry)
	}
	defer h.waiting.Add(-1)
	t := time.NewTimer(hashWait)
	defer t.Stop()
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-t.C:
		return rateLimited(busyRetry)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.slots }

// Hash returns the PHC-formatted Argon2id hash of secret.
func (h *Hasher) Hash(ctx context.Context, secret string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(secret), salt, h.params.Iterations, h.params.MemoryKiB, h.params.Parallelism, keyLen)
	h.release()
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, h.params.MemoryKiB, h.params.Iterations, h.params.Parallelism,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Verify checks secret against encoded. needsRehash is true when the hash
// was made with other parameters than the hasher's.
func (h *Hasher) Verify(ctx context.Context, secret, encoded string) (ok, needsRehash bool, err error) {
	p, salt, want, err := parsePHC(encoded)
	if err != nil {
		return false, false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, false, err
	}
	got := argon2.IDKey([]byte(secret), salt, p.Iterations, p.MemoryKiB, p.Parallelism, uint32(len(want)))
	h.release()
	ok = subtle.ConstantTimeCompare(got, want) == 1
	return ok, ok && p != h.params, nil
}

// burn spends the same work as a verification, so that a sign-in for an
// unknown email takes as long as one for a known email.
//
// Its error is the same a known email would get (no room to verify now): saying « wrong password » then
// would tell which emails have an account.
func (h *Hasher) burn(ctx context.Context) error {
	_, _, err := h.Verify(ctx, "x", dummyHash)
	return err
}

// dummyHash is a valid hash of a random value with DefaultArgon2.
const dummyHash = "$argon2id$v=19$m=19456,t=2,p=1$c29tZXNhbHRzb21lc2FsdA$4ZrYwq2V4Bv7m1d1Qy5zM0n6Wl0c6Jm0q3k6n0b2s1Q"

var errBadHash = errors.New("identity: malformed password hash")

func parsePHC(s string) (Argon2Params, []byte, []byte, error) {
	// $argon2id$v=19$m=…,t=…,p=…$salt$key
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return Argon2Params{}, nil, nil, errBadHash
	}
	var v int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return Argon2Params{}, nil, nil, errBadHash
	}
	var p Argon2Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Iterations, &p.Parallelism); err != nil {
		return Argon2Params{}, nil, nil, errBadHash
	}
	if p.MemoryKiB == 0 || p.MemoryKiB > 1<<21 || p.Iterations == 0 || p.Iterations > 64 || p.Parallelism == 0 {
		return Argon2Params{}, nil, nil, errBadHash
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	key, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(salt) < 8 || len(key) < 16 {
		return Argon2Params{}, nil, nil, errBadHash
	}
	return p, salt, key, nil
}
