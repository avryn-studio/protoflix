package identity

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestHashVerifyAndRehash(t *testing.T) {
	ctx := context.Background()
	fast := NewHasher(Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 1)
	h, err := fast.Hash(ctx, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("unexpected encoding %s", h)
	}
	ok, rehash, err := fast.Verify(ctx, "correct horse battery", h)
	if err != nil || !ok || rehash {
		t.Fatalf("verify = %v %v %v", ok, rehash, err)
	}
	if ok, _, _ := fast.Verify(ctx, "correct horse batterY", h); ok {
		t.Fatal("wrong secret accepted")
	}
	stronger := NewHasher(Argon2Params{MemoryKiB: 128, Iterations: 1, Parallelism: 1}, 1)
	if _, rehash, _ := stronger.Verify(ctx, "correct horse battery", h); !rehash {
		t.Fatal("parameter change not detected")
	}
	for _, bad := range []string{"", "$argon2i$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5", "$argon2id$v=19$m=999999999,t=1,p=1$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5"} {
		if _, _, err := fast.Verify(ctx, "x", bad); err == nil {
			t.Errorf("malformed hash accepted: %q", bad)
		}
	}
	if _, _, _, err := parsePHC(dummyHash); err != nil {
		t.Fatalf("dummy hash must parse (timing equaliser): %v", err)
	}
}

func TestHasherBoundsConcurrency(t *testing.T) {
	h := NewHasher(Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 1)
	h.slots <- struct{}{} // occupy the only slot
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(ctx, "x"); err == nil {
		t.Fatal("hash ran beyond the concurrency limit")
	}
}

func TestThrottleBackoffAndReset(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	th := NewThrottle(func() time.Time { return now })
	for i := 0; i < th.Free; i++ {
		th.Fail("k")
		if th.Allow("k") != 0 {
			t.Fatalf("blocked after %d failures", i+1)
		}
	}
	th.Fail("k")
	first := th.Allow("k")
	if first != th.Base {
		t.Fatalf("first block = %v, want %v", first, th.Base)
	}
	now = now.Add(first)
	th.Fail("k")
	if got := th.Allow("k"); got != 2*th.Base {
		t.Fatalf("second block = %v, want doubling", got)
	}
	for i := 0; i < 30; i++ {
		th.Fail("k")
	}
	if got := th.Allow("k"); got != th.Max {
		t.Fatalf("block = %v, want capped at %v", got, th.Max)
	}
	if th.Allow("other") != 0 {
		t.Fatal("keys are not independent")
	}
	th.Succeed("k")
	if th.Allow("k") != 0 {
		t.Fatal("success did not clear the key")
	}
}

func TestThrottleMemoryIsBounded(t *testing.T) {
	th := NewThrottle(nil)
	th.MaxKeys = 100
	for i := 0; i < 10_000; i++ {
		th.Fail("ip:" + string(rune(i)))
	}
	if len(th.keys) > th.MaxKeys {
		t.Fatalf("%d keys kept, limit %d", len(th.keys), th.MaxKeys)
	}
}

func TestEmailNormalisation(t *testing.T) {
	ok := map[string]string{"  Alice@Example.COM ": "alice@example.com", "b@c.d": "b@c.d"}
	for in, want := range ok {
		if got, valid := normalizeEmail(in); !valid || got != want {
			t.Errorf("normalizeEmail(%q) = %q, %v", in, got, valid)
		}
	}
	for _, bad := range []string{"", "no-at", "Alice <a@b.c>", "a@b.c, d@e.f", strings.Repeat("a", 250) + "@b.cd"} {
		if _, valid := normalizeEmail(bad); valid {
			t.Errorf("normalizeEmail(%q) accepted", bad)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	for pw, ok := range map[string]bool{
		"seven77":          false, // 7
		"cheval12":         true,  // 8, ordinary
		"Password":         false,
		"MotDePasse":       false,
		"aaaaaaaaaa":       false,
		"12345678":         false,
		"azertyuiop":       false,
		"jean.dupont":      false, // the e-mail's local part
		"jean.dupont2024!": true,
		"correct horse":    true,
		"ÉtéÀLaMer":        true, // counted in characters, not bytes
	} {
		v := validation{}
		checkPassword(v, "password", pw, "jean.dupont@example.test")
		if got := len(v) == 0; got != ok {
			t.Errorf("%q: accepted = %v, want %v (%v)", pw, got, ok, v)
		}
	}
}
