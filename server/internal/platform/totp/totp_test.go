package totp

import (
	"testing"
	"time"
)

// RFC 6238, appendix B, SHA-1 secret: the last six digits of its eight-digit codes.
func TestRFC6238(t *testing.T) {
	secret := []byte("12345678901234567890")
	for _, c := range []struct {
		unix int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1234567890, "005924"}, {2000000000, "279037"}} {
		if got := HOTP(secret, uint64(c.unix/Step)); got != c.want {
			t.Errorf("%d: %s, want %s", c.unix, got, c.want)
		}
	}
}

func TestMatchToleratesOneStepAndNoReplay(t *testing.T) {
	secret := NewSecret()
	now := time.Unix(1_800_000_000, 0)
	prev := HOTP(secret, uint64(StepAt(now)-1))
	if step := Match(secret, prev, now, 0); step != StepAt(now)-1 {
		t.Fatalf("previous step: %d", step)
	}
	if step := Match(secret, prev, now, StepAt(now)-1); step != 0 {
		t.Fatal("a code used once was accepted again")
	}
	if Match(secret, HOTP(secret, uint64(StepAt(now)+2)), now, 0) != 0 {
		t.Fatal("two steps ahead accepted")
	}
	if NormalizeRecovery(" AbCd-eFgH ") != "abcdefgh" || NormalizeRecovery("abc") != "" {
		t.Fatal("recovery code normalisation")
	}
}
