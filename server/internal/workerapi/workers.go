package workerapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
)

// Worker is an enrolled machine, as the administration shows it.
type Worker struct {
	ID         id.ID
	Name       string
	CreatedAt  time.Time
	LastSeenAt *time.Time
	Version    string
	Types      []string
}

// Errors of the workers.
var (
	ErrNotFound  = errors.New("workerapi: no such worker")
	ErrNameTaken = errors.New("workerapi: a worker already has this name")
	ErrBadName   = errors.New("workerapi: a worker's name is 1 to 64 characters")
)

// Store keeps the enrolled workers (migration 00073, workerapi/sqlstore).
type Store interface {
	// Add enrolls a worker under a name not taken (ErrNameTaken).
	Add(ctx context.Context, w Worker, tokenHash []byte) error
	List(ctx context.Context) ([]Worker, error)
	// Revoke removes a worker (ErrNotFound).
	Revoke(ctx context.Context, w id.ID) error
	// ByTokenHash finds the worker a token belongs to (ErrNotFound).
	ByTokenHash(ctx context.Context, hash []byte) (Worker, error)
	// Seen records a worker's hello.
	Seen(ctx context.Context, w id.ID, version string, types []string, at time.Time) error
}

// tokenPrefix marks a worker's token; the key's pin follows, then the secret.
const tokenPrefix = "pfw1_"

// HashToken is what is kept of a token.
func HashToken(t string) []byte {
	h := sha256.Sum256([]byte(t))
	return h[:]
}

// Enroll adds a worker and returns its token, made of the pin of this server's
// key and a secret: the one string a worker needs besides the address. Shown
// once; only its hash is kept.
func Enroll(ctx context.Context, st Store, name string, pin []byte, now time.Time) (Worker, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 || strings.ContainsAny(name, "\x00\r\n") {
		return Worker{}, "", ErrBadName
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Worker{}, "", err
	}
	token := tokenPrefix + base64.RawURLEncoding.EncodeToString(pin) + "_" + base64.RawURLEncoding.EncodeToString(secret)
	w := Worker{ID: id.NewAt(now), Name: name, CreatedAt: now.UTC().Truncate(time.Millisecond)}
	if err := st.Add(ctx, w, HashToken(token)); err != nil {
		return Worker{}, "", err
	}
	return w, token, nil
}

// byToken finds the worker a token belongs to.
func byToken(ctx context.Context, st Store, token string) (Worker, error) {
	if !strings.HasPrefix(token, tokenPrefix) || len(token) > 200 {
		return Worker{}, ErrNotFound
	}
	return st.ByTokenHash(ctx, HashToken(token))
}
