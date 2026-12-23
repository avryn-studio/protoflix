package sqlstore_test

import (
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/identity"
)

// A code an administrator gave survives a restart of the server (V2, ADR 0056): it is in the database.
// It serves once, a new one replaces the last, and it lasts a day.
func TestAdminResetCodeSurvivesRestart(t *testing.T) {
	e := newEnv(t)
	admin := e.principal(t, e.setupAdmin(t))
	bob := e.principal(t, e.invite(t, admin, "bob@example.test", identity.RoleAdult, nil))
	first, err := e.svc.CreatePasswordReset(e.ctx, admin, bob.AccountID, e.passwordOf(t, admin))
	if err != nil {
		t.Fatal(err)
	}
	code, err := e.svc.CreatePasswordReset(e.ctx, admin, bob.AccountID, e.passwordOf(t, admin))
	if err != nil {
		t.Fatal(err)
	}
	// The same database, a new service: what a restart leaves.
	again, err := identity.NewService(e.store, identity.Options{Hasher: identity.NewHasher(fastArgon, 2), Now: e.clock.now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := again.LookupPasswordReset(e.ctx, first.Code, local); !errors.Is(err, identity.ErrPasswordResetInvalid) {
		t.Fatalf("the replaced code: %v", err)
	}
	info, err := again.LookupPasswordReset(e.ctx, code.Code, local)
	if err != nil || info.Email != "bob@example.test" {
		t.Fatalf("lookup after restart: %+v %v", info, err)
	}
	if _, err := again.RedeemPasswordReset(e.ctx, code.Code, "a brand new passphrase", web, "", local); err != nil {
		t.Fatalf("redeem after restart: %v", err)
	}
	if _, err := again.RedeemPasswordReset(e.ctx, code.Code, "yet another passphrase", web, "", local); !errors.Is(err, identity.ErrPasswordResetInvalid) {
		t.Fatalf("used twice: %v", err)
	}
	late, err := again.CreatePasswordReset(e.ctx, admin, bob.AccountID, e.passwordOf(t, admin))
	if err != nil {
		t.Fatal(err)
	}
	e.clock.add(identity.AdminResetTTL + time.Second)
	if _, err := again.LookupPasswordReset(e.ctx, late.Code, local); !errors.Is(err, identity.ErrPasswordResetInvalid) {
		t.Fatalf("expired: %v", err)
	}
}
