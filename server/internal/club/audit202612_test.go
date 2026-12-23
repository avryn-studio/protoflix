package club

import (
	"fmt"
	"testing"
)

const (
	auditPass  = "une phrase assez longue 1"
	auditPass2 = "une autre phrase longue 2"
)

// A change of address asked with a stolen password ends with that password (audit 2026-12).
func TestAPasswordChangeStopsAChangeOfAddress(t *testing.T) {
	for _, how := range []string{"change", "reset"} {
		t.Run(how, func(t *testing.T) {
			w := newWorld(t)
			ctx := t.Context()
			if err := w.s.SignUp(ctx, "lea@example.org", "Lea", "192.0.2.1"); err != nil {
				t.Fatal(err)
			}
			_, tok := w.last("lea@example.org", "verifier")
			a, err := w.s.Verify(ctx, tok, auditPass)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.s.ChangeEmail(ctx, &Who{Account: a}, "voleur@example.org", auditPass, ""); err != nil {
				t.Fatal(err)
			}
			_, stolen := w.last("voleur@example.org", "verifier")
			if how == "change" {
				err = w.s.ChangePassword(ctx, &Who{Account: a}, auditPass, auditPass2, false)
			} else {
				if err = w.s.Forgot(ctx, "lea@example.org", "192.0.2.1"); err != nil {
					t.Fatal(err)
				}
				_, r := w.last("lea@example.org", "oubli")
				err = w.s.Reset(ctx, r, auditPass2)
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, err := w.s.Verify(ctx, stolen, ""); err == nil {
				t.Errorf("the account went to %s after its password changed", got.Email)
			}
		})
	}
}

// One machine holds a whole IPv6 /64: sign-ups are counted by network.
func TestSignUpsAreCountedByNetwork(t *testing.T) {
	w := newWorld(t)
	var refused bool
	for i := range maxSignupsPerIPDay + 1 {
		err := w.s.SignUp(t.Context(), fmt.Sprintf("p%d@example.org", i), "P", fmt.Sprintf("2001:db8::%x", i+1))
		refused = refused || err != nil
	}
	if !refused {
		t.Error("a /64 signed up without limit")
	}
}
