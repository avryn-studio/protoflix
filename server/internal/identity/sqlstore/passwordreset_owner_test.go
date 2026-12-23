package sqlstore_test

import (
	"testing"

	"protoflix/server/internal/identity"
)

// Any administrator gives a code to another who forgot their password; the owner's account takes one from
// the owner only (ADR 0056, decided by the owner on 2026-12-10).
func TestAdminsResetAdminsButNotTheOwner(t *testing.T) {
	e := newEnv(t)
	owner := e.principal(t, e.setupAdmin(t))
	second := e.principal(t, e.invite(t, owner, "second@example.test", identity.RoleAdmin, nil))
	third := e.principal(t, e.invite(t, owner, "third@example.test", identity.RoleAdmin, nil))

	if _, err := e.svc.CreatePasswordReset(e.ctx, second, third.AccountID, e.passwordOf(t, second)); err != nil {
		t.Fatalf("an administrator's code for another administrator: %v", err)
	}
	_, err := e.svc.CreatePasswordReset(e.ctx, second, owner.AccountID, e.passwordOf(t, second))
	is(t, err, identity.ErrOwnerResetOnly)
	if _, err := e.svc.CreatePasswordReset(e.ctx, owner, second.AccountID, e.passwordOf(t, owner)); err != nil {
		t.Fatalf("the owner's code for an administrator: %v", err)
	}
	// Other changes to another administrator's account stay the owner's (audit V1, 1.1).
	adult := identity.RoleAdult
	_, err = e.svc.UpdateAccount(e.ctx, second, third.AccountID, identity.AccountChange{Role: &adult})
	is(t, err, identity.ErrOwnerOnly)
}
