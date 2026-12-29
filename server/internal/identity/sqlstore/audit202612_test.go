package sqlstore_test

import (
	"errors"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/totp"
)

// What was handed over before the account closed its sessions opens nothing after: a pairing approved, a
// sign-in link shown, a reset code given (audit 2026-12).
func TestPasswordChangeVoidsWhatWasHandedOver(t *testing.T) {
	const pw, next = "correct horse battery", "a brand new passphrase"
	type held struct {
		pairing identity.Pairing
		link    identity.SignInLink
	}
	hand := func(t *testing.T, e *env, stolen identity.Principal) held {
		t.Helper()
		var h held
		var err error
		if h.pairing, err = e.svc.StartPairing(e.ctx, tv, remote); err != nil {
			t.Fatal(err)
		}
		if _, err = e.svc.ApprovePairing(e.ctx, stolen, h.pairing.Code, local); err != nil {
			t.Fatal(err)
		}
		if h.link, err = e.svc.CreateSignInLink(e.ctx, stolen); err != nil {
			t.Fatal(err)
		}
		return h
	}
	refused := func(t *testing.T, e *env, h held) {
		t.Helper()
		if _, pending, err := e.svc.PollPairing(e.ctx, h.pairing.PollToken, "", local); err == nil || pending {
			t.Errorf("the approved pairing still opens a session (pending %v)", pending)
		}
		if _, err := e.svc.RedeemSignInLink(e.ctx, h.link.Token, tv, "", local); err == nil {
			t.Error("the sign-in link still opens a session")
		}
	}

	t.Run("password changed", func(t *testing.T) {
		e := newEnv(t)
		mine := e.principal(t, e.setupAdmin(t))
		stolen := e.principal(t, mustLogin(t, e, "admin@example.test", pw))
		h := hand(t, e, stolen)
		reset, err := e.svc.CreatePasswordReset(e.ctx, mine, mine.AccountID, e.passwordOf(t, mine))
		if err != nil {
			t.Fatal(err)
		}
		if err := e.svc.ChangePassword(e.ctx, mine, pw, next); err != nil {
			t.Fatal(err)
		}
		refused(t, e, h)
		if _, err := e.svc.RedeemPasswordReset(e.ctx, reset.Code, "yet another passphrase", tv, "", local); err == nil {
			t.Error("a reset code given before the change still works")
		}
	})
	t.Run("password reset", func(t *testing.T) {
		e := newEnv(t)
		mine := e.principal(t, e.setupAdmin(t))
		h := hand(t, e, e.principal(t, mustLogin(t, e, "admin@example.test", pw)))
		reset, err := e.svc.CreatePasswordReset(e.ctx, mine, mine.AccountID, e.passwordOf(t, mine))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.RedeemPasswordReset(e.ctx, reset.Code, next, web, "", local); err != nil {
			t.Fatal(err)
		}
		refused(t, e, h)
	})
	t.Run("device removed", func(t *testing.T) {
		e := newEnv(t)
		mine := e.principal(t, e.setupAdmin(t))
		stolen := e.principal(t, mustLogin(t, e, "admin@example.test", pw))
		h := hand(t, e, stolen)
		if err := e.svc.RevokeMyDevice(e.ctx, mine, stolen.DeviceID); err != nil {
			t.Fatal(err)
		}
		refused(t, e, h)
	})
	t.Run("the honest case", func(t *testing.T) {
		e := newEnv(t)
		mine := e.principal(t, e.setupAdmin(t))
		h := hand(t, e, mine)
		// Leaving the computer locks its session, and the television goes on signing in.
		if err := e.svc.Logout(e.ctx, mine, false); err != nil {
			t.Fatal(err)
		}
		if _, pending, err := e.svc.PollPairing(e.ctx, h.pairing.PollToken, "", local); err != nil || pending {
			t.Fatalf("pairing: %v, pending %v", err, pending)
		}
		if _, err := e.svc.RedeemSignInLink(e.ctx, h.link.Token, web, "", local); err != nil {
			t.Fatalf("link: %v", err)
		}
	})
}

// An administrator who no longer is one leaves no way back behind: neither an invitation nor a code for
// another administrator's account (audit 2026-12).
func TestADemotedAdministratorLeavesNoWayBack(t *testing.T) {
	disabled, adult := identity.StateDisabled, identity.RoleAdult
	for name, change := range map[string]identity.AccountChange{"demoted": {Role: &adult}, "disabled": {State: &disabled}} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			owner := e.principal(t, e.setupAdmin(t))
			second := e.principal(t, e.invite(t, owner, "second@example.test", identity.RoleAdmin, nil))
			third := e.principal(t, e.invite(t, owner, "third@example.test", identity.RoleAdmin, nil))
			member := e.principal(t, e.invite(t, owner, "member@example.test", identity.RoleAdult, nil))
			back, err := e.svc.CreateInvitation(e.ctx, second, identity.InvitationRequest{Role: identity.RoleAdmin, Password: e.passwordOf(t, second)})
			if err != nil {
				t.Fatal(err)
			}
			kept, err := e.svc.CreateInvitation(e.ctx, owner, identity.InvitationRequest{Role: identity.RoleAdult})
			if err != nil {
				t.Fatal(err)
			}
			his, err := e.svc.CreatePasswordReset(e.ctx, second, third.AccountID, e.passwordOf(t, second))
			if err != nil {
				t.Fatal(err)
			}
			owners, err := e.svc.CreatePasswordReset(e.ctx, owner, member.AccountID, e.passwordOf(t, owner))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.svc.UpdateAccount(e.ctx, owner, second.AccountID, change); err != nil {
				t.Fatal(err)
			}
			if _, err := e.svc.LookupInvitation(e.ctx, back.Code, local); err == nil {
				t.Error("the invitation still works")
			}
			if _, err := e.svc.LookupPasswordReset(e.ctx, his.Code, local); err == nil {
				t.Error("the code still works")
			}
			if _, err := e.svc.LookupInvitation(e.ctx, kept.Code, local); err != nil {
				t.Errorf("the owner's invitation went too: %v", err)
			}
			if _, err := e.svc.LookupPasswordReset(e.ctx, owners.Code, local); err != nil {
				t.Errorf("the owner's code went too: %v", err)
			}
		})
	}
}

// Their own double authentication asks an administrator for the password, on whatever page: a session left
// open or stolen would otherwise take it off alone (audit 2026-12).
func TestAnAdministratorsOwnSecondFactorAsksForThePassword(t *testing.T) {
	e := newEnv(t)
	p := e.principal(t, e.setupAdmin(t))
	en, err := e.svc.StartSecondFactor(e.ctx, p, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := totp.Code(en.Secret, e.clock.now())
	if _, err := e.svc.ConfirmSecondFactor(e.ctx, p, c); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DisableSecondFactorOf(e.ctx, p, p.AccountID); !errors.Is(err, identity.ErrSecondFactorOwn) {
		t.Errorf("without the password: %v", err)
	}
	if _, err := e.svc.Login(e.ctx, "admin@example.test", "correct horse battery", web, "", local); !errors.Is(err, identity.ErrSecondFactorRequired) {
		t.Errorf("the sign-in no longer asks for the code: %v", err)
	}
}

// A session left open is not enough to keep the server: a code for an administrator's account, an
// administrator invited or made ask for the password (audit 2026-12, D4).
func TestAdministratorsAreMadeWithThePassword(t *testing.T) {
	e := newEnv(t)
	owner := e.principal(t, e.setupAdmin(t))
	other := e.principal(t, e.invite(t, owner, "other@example.test", identity.RoleAdmin, nil))
	member := e.principal(t, e.invite(t, owner, "member@example.test", identity.RoleAdult, nil))
	admin, adult := identity.RoleAdmin, identity.RoleAdult
	pw := e.passwordOf(t, owner)

	for name, try := range map[string]func(password string) error{
		"a code for oneself": func(password string) error {
			_, err := e.svc.CreatePasswordReset(e.ctx, owner, owner.AccountID, password)
			return err
		},
		"a code for another administrator": func(password string) error {
			_, err := e.svc.CreatePasswordReset(e.ctx, owner, other.AccountID, password)
			return err
		},
		"an administrator invited": func(password string) error {
			_, err := e.svc.CreateInvitation(e.ctx, owner, identity.InvitationRequest{Role: admin, Password: password})
			return err
		},
		"a member promoted": func(password string) error {
			_, err := e.svc.UpdateAccount(e.ctx, owner, member.AccountID, identity.AccountChange{Role: &admin, Password: password})
			return err
		},
	} {
		if err := try(""); !errors.Is(err, identity.ErrPasswordAgain) {
			t.Errorf("%s, without the password: %v", name, err)
		}
		if err := try("a wrong passphrase"); !errors.Is(err, identity.ErrInvalidCredentials) {
			t.Errorf("%s, with a wrong password: %v", name, err)
		}
		if err := try(pw); err != nil {
			t.Errorf("%s, with the password: %v", name, err)
		}
	}
	// The rest of the household stays without it.
	if _, err := e.svc.UpdateAccount(e.ctx, owner, member.AccountID, identity.AccountChange{Role: &adult}); err != nil {
		t.Error(err)
	}
	if _, err := e.svc.CreatePasswordReset(e.ctx, owner, member.AccountID, ""); err != nil {
		t.Error(err)
	}
	if _, err := e.svc.CreateInvitation(e.ctx, owner, identity.InvitationRequest{Role: adult}); err != nil {
		t.Error(err)
	}
}

// A code may come in a link somebody else sent: the device is named before the account is given to it, and
// naming it neither spends the code nor lets it be guessed (audit 2026-12, D7).
func TestTheWaitingDeviceIsNamed(t *testing.T) {
	e := newEnv(t)
	me := e.principal(t, e.setupAdmin(t))
	pairing, err := e.svc.StartPairing(e.ctx, tv, remote)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := e.svc.LookupPairing(e.ctx, me, pairing.Code)
	if err != nil || dev.Name != tv.Name || !dev.Remote {
		t.Fatalf("%+v, %v", dev, err)
	}
	if _, err := e.svc.ApprovePairing(e.ctx, me, pairing.Code, local); err != nil {
		t.Fatalf("naming the device spent its code: %v", err)
	}
	for range 6 {
		if _, err := e.svc.LookupPairing(e.ctx, me, "ABCD-2345"); err == nil {
			t.Fatal("a guessed code names a device")
		}
	}
	if _, err = e.svc.LookupPairing(e.ctx, me, "ABCD-2345"); !errors.Is(err, identity.ErrRateLimited) {
		t.Errorf("codes are guessed without limit: %v", err)
	}
}

// Somebody mistyping behind an address holds back neither a device where the other accounts are known nor a
// television asking for a code; the address, and each account, keep their limits (audit 2026-12, D7).
func TestAKnownDeviceIsNotHeldBackByItsAddress(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	owner := e.principal(t, admin)
	e.invite(t, owner, "bob@example.test", identity.RoleAdult, nil)
	login := func(email, pw, secret string) error {
		_, err := e.svc.Login(e.ctx, email, pw, web, secret, local)
		return err
	}
	for range 6 {
		_ = login("bob@example.test", "a wrong passphrase", "")
	}
	const right = "correct horse battery"
	is(t, login("admin@example.test", right, ""), identity.ErrRateLimited) // a stranger to this account
	if err := login("admin@example.test", right, admin.DeviceSecret); err != nil {
		t.Errorf("the known device waits for somebody else's mistakes: %v", err)
	}
	if _, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, owner.AccountID, "password", right, local); err != nil {
		t.Errorf("nor does it unlock: %v", err)
	}
	if _, err := e.svc.StartPairing(e.ctx, tv, local); err != nil {
		t.Errorf("a television gets no code: %v", err)
	}
	// Known for one account, it is a stranger to the others.
	is(t, login("bob@example.test", "another long password", admin.DeviceSecret), identity.ErrRateLimited)
	// And it guesses no more than before, by either door.
	for i := range 6 {
		if i%2 == 0 {
			_ = login("admin@example.test", "a wrong passphrase", admin.DeviceSecret)
		} else {
			_, _ = e.svc.Unlock(e.ctx, admin.DeviceSecret, owner.AccountID, "password", "a wrong passphrase", local)
		}
	}
	is(t, login("admin@example.test", right, admin.DeviceSecret), identity.ErrRateLimited)
}
