package sqlstore_test

import (
	"context"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// New rights are told, so that the account's playbacks end and start again under them (audit V1, 11.1);
// a refused change tells nothing.
func TestNewRightsAreTold(t *testing.T) {
	e := newEnv(t)
	ap := e.principal(t, e.setupAdmin(t))
	var told []id.ID
	e.svc.SetPolicyChanged(func(_ context.Context, acc id.ID) { told = append(told, acc) })
	pol := identity.DefaultPolicy(identity.RoleAdmin)
	pol.RemoteAccess = false
	if _, err := e.svc.PutAccountPolicy(e.ctx, ap, ap.AccountID, pol); err != nil {
		t.Fatal(err)
	}
	if len(told) != 1 || told[0] != ap.AccountID {
		t.Fatalf("told %v", told)
	}
	pol.AllLibraries, pol.LibraryIDs = false, []id.ID{id.New()}
	if _, err := e.svc.PutAccountPolicy(e.ctx, ap, ap.AccountID, pol); err == nil || len(told) != 1 {
		t.Fatalf("a refused change was told: %v %v", err, told)
	}
	// An account made a child's: its new limits hold for what plays now.
	bob := e.principal(t, e.invite(t, ap, "bob@example.test", identity.RoleAdult, nil))
	child := identity.RoleChild
	if _, err := e.svc.UpdateAccount(e.ctx, ap, bob.AccountID, identity.AccountChange{Role: &child}); err != nil {
		t.Fatal(err)
	}
	if len(told) != 2 || told[1] != bob.AccountID {
		t.Fatalf("told %v", told)
	}
}
