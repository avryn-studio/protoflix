package identity

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Audit V1, 1.7: a flood of new keys (one IPv6 /64 each, random emails) must not push out the
// keys that are blocked or counting failures: that would hand an account a fresh allowance.
func TestAFloodOfKeysDoesNotClearABlock(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	th := NewThrottle(func() time.Time { return now })
	th.MaxKeys = 10
	for range th.AccountFree + 1 {
		th.Fail("account:victim@example.test")
	}
	if th.Allow("account:victim@example.test") == 0 {
		t.Fatal("not blocked")
	}
	for i := range 1000 {
		th.Fail(fmt.Sprintf("ip:2001:db8:%x::/64", i), fmt.Sprintf("account:%d@example.test", i))
	}
	if th.Allow("account:victim@example.test") == 0 {
		t.Fatal("the flood cleared the block")
	}
	// Memory still has a ceiling.
	for i := range 20 * th.MaxKeys {
		th.Fail(fmt.Sprintf("ip:10.%d.%d.%d", i>>16&255, i>>8&255, i&255))
	}
	others := 0
	for k := range th.keys {
		if !strings.HasPrefix(k, "account:") {
			others++
		}
	}
	if others > th.MaxKeys {
		t.Fatalf("%d keys kept", others)
	}
	if th.Allow("account:victim@example.test") == 0 {
		t.Fatal("the second flood cleared the block")
	}
}
