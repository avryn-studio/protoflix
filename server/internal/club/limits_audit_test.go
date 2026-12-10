package club

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/identity"
)

// A burst of simultaneous wrong passwords: no more are checked than the limit (audit V1, 9.1).
func TestABurstOfGuessesKeepsToTheLimit(t *testing.T) {
	c := &clock{t: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)}
	s, err := New(t.Context(), Options{Dir: t.TempDir(), SiteURL: "https://x", Mailer: &mails{}, Now: c.now, Key: bytes.Repeat([]byte{7}, 32),
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 4096, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CreateVerified(t.Context(), "v@x.test", pw, "V"); err != nil {
		t.Fatal(err)
	}
	var checked atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.SignIn(context.Background(), "v@x.test", "wrong password guess", "198.51.100.4")
			var e *Error
			if !errors.As(err, &e) || e.Code != "rate_limited" {
				checked.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := checked.Load(); n > maxFailuresPerAccount {
		t.Fatalf("%d passwords checked, limit %d", n, maxFailuresPerAccount)
	}
	// The owner, from another network, still signs in: a stranger's tries do not lock the account.
	if a, _, err := s.SignIn(context.Background(), "v@x.test", pw, "203.0.113.20"); err != nil || a == nil {
		t.Fatalf("the owner was locked out: %v", err)
	}
}

// Simultaneous codes on one challenge: no more than its cap are read (audit V1, 9.1).
func TestABurstOfCodesKeepsToTheChallenge(t *testing.T) {
	s, _, c := newService(t)
	ctx := t.Context()
	a, _ := s.CreateVerified(ctx, "s@x.test", pw, "S")
	who, _ := s.WhoOf(ctx, a)
	secret, _, err := s.StartTOTP(ctx, who, pw)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := TOTPCode(secret, c.now())
	if _, err := s.EnableTOTP(ctx, who, code); err != nil {
		t.Fatal(err)
	}
	c.add(time.Minute)
	_, ch, err := s.SignIn(ctx, "s@x.test", pw, "198.51.100.4")
	if err != nil || ch == "" {
		t.Fatal(err)
	}
	var checked atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.SignInTOTP(context.Background(), ch, "000000", "198.51.100.4")
			var e *Error
			if errors.As(err, &e) && e.Code == "code" {
				checked.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := checked.Load(); n > maxChallengeAttempts {
		t.Fatalf("%d codes read on one challenge, cap %d", n, maxChallengeAttempts)
	}
}
