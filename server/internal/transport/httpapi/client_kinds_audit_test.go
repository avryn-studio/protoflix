package httpapi

import (
	"strconv"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// One account cannot fill the recent errors with kinds of its own (audit V1, 7.3); the same one again
// still passes, and another account is not held back.
func TestAnAccountReportsAFewKindsAnHour(t *testing.T) {
	var a clientErrorsAPI
	now := time.Now()
	acc, other := id.New(), id.New()
	for i := 0; i < clientKindsPerHour; i++ {
		if !a.allowKind(acc, "Kind"+strconv.Itoa(i), now) {
			t.Fatalf("kind %d refused", i)
		}
	}
	if a.allowKind(acc, "OneMore", now) {
		t.Fatal("a kind past the limit was taken")
	}
	if !a.allowKind(acc, "Kind0", now) || !a.allowKind(other, "OneMore", now) {
		t.Fatal("a known kind, or another account, refused")
	}
	if !a.allowKind(acc, "OneMore", now.Add(time.Hour)) {
		t.Fatal("still refused an hour later")
	}
}
