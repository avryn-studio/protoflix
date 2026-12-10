package club

import (
	"strings"
	"testing"
	"time"
)

// The owners hear, once a day, that the release manifest expires within a week
// (audit V1, 8.1); not before.
func TestOwnersHearOfAManifestAboutToExpire(t *testing.T) {
	w := newWorld(t)
	w.staff("owner@example.org", OwnerRole)
	ctx := t.Context()
	mails := func() int {
		w.s.WaitMail()
		w.mail.mu.Lock()
		defer w.mail.mu.Unlock()
		n := 0
		for _, m := range w.mail.sent {
			if m.to == "owner@example.org" && strings.Contains(m.subject, "Manifeste") {
				n++
			}
		}
		return n
	}
	w.s.manifestDue(ctx, w.clock.now().Add(20*24*time.Hour))
	if n := mails(); n != 0 {
		t.Fatalf("%d mails three weeks ahead", n)
	}
	w.s.manifestDue(ctx, w.clock.now().Add(3*24*time.Hour))
	w.s.manifestDue(ctx, w.clock.now().Add(3*24*time.Hour))
	if n := mails(); n != 1 {
		t.Fatalf("%d mails, want one a day", n)
	}
	w.clock.add(25 * time.Hour)
	w.s.manifestDue(ctx, w.clock.now().Add(2*24*time.Hour))
	if n := mails(); n != 2 {
		t.Fatalf("%d mails the next day", n)
	}
}
