package sqlstore_test

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/platform/totp"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// fastArgon keeps tests quick; production uses identity.DefaultArgon2.
var fastArgon = identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type env struct {
	svc   *identity.Service
	store *sqlstore.Store
	clock *clock
	ctx   context.Context
}

var (
	local  = identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.20"), Network: identity.NetworkLocal}
	remote = identity.RequestMeta{ClientIP: netip.MustParseAddr("203.0.113.9"), Network: identity.NetworkRemote}
	tv     = identity.DeviceInfo{Name: "Salon", Client: "protoflix-tv"}
	web    = identity.DeviceInfo{Name: "Firefox", Client: "protoflix-web"}
)

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "id.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &clock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := sqlstore.New(db).WithBox(box)
	svc, err := identity.NewService(store, identity.Options{
		Hasher: identity.NewHasher(fastArgon, 2),
		Now:    c.now, Tickets: box,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{svc: svc, store: store, clock: c, ctx: ctx}
}

func (e *env) setupAdmin(t *testing.T) identity.SessionGrant {
	t.Helper()
	g, err := e.svc.Setup(e.ctx, identity.NewAccount{Email: "admin@example.test", Password: "correct horse battery",
		DisplayName: "Admin"}, web, "", local)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *env) principal(t *testing.T, g identity.SessionGrant) identity.Principal {
	t.Helper()
	p, err := e.svc.Authenticate(e.ctx, g.Token, local)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	return p
}

// passwordOf is the password of the accounts made here.
func (e *env) passwordOf(t *testing.T, p identity.Principal) string {
	t.Helper()
	a, err := e.store.GetAccount(e.ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if a.Email == "admin@example.test" {
		return "correct horse battery"
	}
	return "another long password"
}

// invite creates an account through an invitation, on its own new device.
func (e *env) invite(t *testing.T, admin identity.Principal, email string, role identity.Role, pol *identity.Policy) identity.SessionGrant {
	t.Helper()
	inv, err := e.svc.CreateInvitation(e.ctx, admin, identity.InvitationRequest{Role: role, Policy: pol, Password: e.passwordOf(t, admin)})
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.svc.AcceptInvitation(e.ctx, inv.Code, identity.NewAccount{Email: email, Password: "another long password",
		DisplayName: strings.Split(email, "@")[0]}, tv, "", local)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func is(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestSetupOnlyOnceAndOnlyFromHome(t *testing.T) {
	e := newEnv(t)
	in := identity.NewAccount{Email: "a@example.test", Password: "correct horse battery", DisplayName: "A"}
	_, err := e.svc.Setup(e.ctx, in, web, "", remote)
	is(t, err, identity.ErrRemoteAccessDenied)
	need, _ := e.svc.SetupRequired(e.ctx)
	if !need {
		t.Fatal("setup should still be required")
	}
	g := e.setupAdmin(t)
	if g.Token == "" || g.DeviceSecret == "" || g.Account.Role != identity.RoleAdmin {
		t.Fatalf("grant = %+v", g)
	}
	_, err = e.svc.Setup(e.ctx, in, web, "", local)
	is(t, err, identity.ErrSetupDone)
}

func TestSetupValidatesInput(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Setup(e.ctx, identity.NewAccount{Email: "not-an-email", Password: "short", DisplayName: "", Color: "red"}, web, "", local)
	var ie *identity.Error
	if !errors.As(err, &ie) || ie.Code != "validation_failed" {
		t.Fatalf("err = %v", err)
	}
	for _, f := range []string{"email", "password", "display_name", "color"} {
		if ie.Fields[f] == "" {
			t.Errorf("no error reported for %s: %v", f, ie.Fields)
		}
	}
}

func TestLoginThrottlesGuessing(t *testing.T) {
	e := newEnv(t)
	e.setupAdmin(t)
	for i := 0; i < 5; i++ {
		_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", local)
		is(t, err, identity.ErrInvalidCredentials)
	}
	_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", local)
	is(t, err, identity.ErrInvalidCredentials) // 6th failure is recorded, then blocks
	_, err = e.svc.Login(e.ctx, "admin@example.test", "correct horse battery", web, "", local)
	var ie *identity.Error
	if !errors.As(err, &ie) || ie.Code != "rate_limited" || ie.RetryAfter <= 0 {
		t.Fatalf("expected rate limiting even with the right password, got %v", err)
	}
	e.clock.add(ie.RetryAfter + time.Second)
	if _, err := e.svc.Login(e.ctx, "ADMIN@Example.test", "correct horse battery", web, "", local); err != nil {
		t.Fatalf("login after the block (case-insensitive email): %v", err)
	}
	// Unknown accounts answer exactly like wrong passwords.
	_, err = e.svc.Login(e.ctx, "nobody@example.test", "whatever password", web, "", local)
	is(t, err, identity.ErrInvalidCredentials)
}

func TestSharedDeviceLocksOtherAccountsAndRotatesTokens(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	ap := e.principal(t, admin)
	e.invite(t, ap, "kid@example.test", identity.RoleChild, nil)

	// The kid signs in on the admin's browser (same device secret).
	kid, err := e.svc.Login(e.ctx, "kid@example.test", "another long password", web, admin.DeviceSecret, local)
	if err != nil {
		t.Fatal(err)
	}
	if kid.DeviceSecret != "" {
		t.Error("a known device must not get a new secret")
	}
	_, err = e.svc.Authenticate(e.ctx, admin.Token, local)
	is(t, err, identity.ErrSessionLocked)

	list, err := e.svc.RememberedAccounts(e.ctx, admin.DeviceSecret, local)
	if err != nil || len(list) != 2 {
		t.Fatalf("remembered = %+v, %v", list, err)
	}
	locked := map[string]bool{}
	for _, r := range list {
		locked[r.DisplayName] = r.Locked
	}
	if !locked["Admin"] || locked["kid"] {
		t.Errorf("locked = %v", locked)
	}

	// Unlocking the admin issues a new token; the old one is dead.
	g, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, ap.AccountID, "password", "correct horse battery", local)
	if err != nil {
		t.Fatal(err)
	}
	if g.Token == admin.Token {
		t.Fatal("token not rotated on unlock")
	}
	_, err = e.svc.Authenticate(e.ctx, admin.Token, local)
	is(t, err, identity.ErrUnauthenticated)
	if _, err := e.svc.Authenticate(e.ctx, g.Token, local); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Authenticate(e.ctx, kid.Token, local)
	is(t, err, identity.ErrSessionLocked)
}

func TestQuickCodeRules(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	if err := e.svc.SetQuickCode(e.ctx, p, "12a4"); !identity.IsValidation(err) {
		t.Fatalf("non-digit code accepted: %v", err)
	}
	if err := e.svc.SetQuickCode(e.ctx, p, "2468"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(e.ctx, p, false); err != nil {
		t.Fatal(err)
	}
	list, _ := e.svc.RememberedAccounts(e.ctx, admin.DeviceSecret, local)
	if len(list) != 1 || len(list[0].UnlockMethods) != 2 {
		t.Fatalf("quick code not offered locally: %+v", list)
	}
	list, _ = e.svc.RememberedAccounts(e.ctx, admin.DeviceSecret, remote)
	if len(list[0].UnlockMethods) != 1 {
		t.Fatalf("quick code offered remotely: %+v", list)
	}
	_, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", remote)
	is(t, err, identity.ErrQuickCodeNotAllowed)

	if _, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", local); err != nil {
		t.Fatalf("right quick code refused: %v", err)
	}

	// A device where the account never signed in with its password has no
	// quick code, even with the right digits.
	other, err := e.svc.Login(e.ctx, "admin@example.test", "correct horse battery", tv, "", local)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Unlock(e.ctx, other.DeviceSecret, p.AccountID, "quick_code", "2468", local)
	is(t, err, identity.ErrQuickCodeNotAllowed)

	// Five wrong codes delete it; the password is then required.
	for i := 0; i < 4; i++ {
		_, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "0000", local)
		is(t, err, identity.ErrInvalidCredentials)
	}
	_, err = e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "0000", local)
	is(t, err, identity.ErrQuickCodeLocked)
	e.clock.add(time.Hour) // past any in-memory throttle: the durable rule must hold alone
	_, err = e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", local)
	is(t, err, identity.ErrQuickCodeNotAllowed)
	if _, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "password", "correct horse battery", local); err != nil {
		t.Fatalf("password unlock after quick code lockout: %v", err)
	}
}

func TestQuickCodeDisallowedByPolicy(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	ap := e.principal(t, admin)
	pol := identity.DefaultPolicy(identity.RoleAdult)
	pol.QuickCodeAllowed = false
	g := e.invite(t, ap, "bob@example.test", identity.RoleAdult, &pol)
	bp := e.principal(t, g)
	is(t, e.svc.SetQuickCode(e.ctx, bp, "1234"), identity.ErrQuickCodeNotAllowed)
}

func TestInvitationsAreSingleUseAndExpire(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	ap := e.principal(t, admin)
	in := identity.NewAccount{Email: "c@example.test", Password: "another long password", DisplayName: "C"}

	inv, err := e.svc.CreateInvitation(e.ctx, ap, identity.InvitationRequest{Role: identity.RoleAdult})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.LookupInvitation(e.ctx, inv.Code, local); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AcceptInvitation(e.ctx, inv.Code, in, tv, "", local); err != nil {
		t.Fatal(err)
	}
	in.Email = "d@example.test"
	_, err = e.svc.AcceptInvitation(e.ctx, inv.Code, in, tv, "", local)
	is(t, err, identity.ErrInvitationInvalid)

	expiring, _ := e.svc.CreateInvitation(e.ctx, ap, identity.InvitationRequest{Role: identity.RoleAdult})
	e.clock.add(8 * 24 * time.Hour)
	_, err = e.svc.AcceptInvitation(e.ctx, expiring.Code, in, tv, "", local)
	is(t, err, identity.ErrInvitationInvalid)

	ap = e.principal(t, mustLogin(t, e, "admin@example.test", "correct horse battery"))
	revoked, _ := e.svc.CreateInvitation(e.ctx, ap, identity.InvitationRequest{Role: identity.RoleAdult})
	if err := e.svc.RevokeInvitation(e.ctx, ap, revoked.ID); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.AcceptInvitation(e.ctx, revoked.Code, in, tv, "", local)
	is(t, err, identity.ErrInvitationInvalid)

	// Email uniqueness ignores case.
	fresh, _ := e.svc.CreateInvitation(e.ctx, ap, identity.InvitationRequest{Role: identity.RoleAdult})
	in.Email = "C@Example.Test"
	_, err = e.svc.AcceptInvitation(e.ctx, fresh.Code, in, tv, "", local)
	is(t, err, identity.ErrEmailTaken)
}

func mustLogin(t *testing.T, e *env, email, pw string) identity.SessionGrant {
	t.Helper()
	g, err := e.svc.Login(e.ctx, email, pw, web, "", local)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestOnlyAdminsAdminister(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	ap := e.principal(t, admin)
	bob := e.principal(t, e.invite(t, ap, "bob@example.test", identity.RoleAdult, nil))

	_, err := e.svc.ListAccounts(e.ctx, bob)
	is(t, err, identity.ErrForbidden)
	_, err = e.svc.CreateInvitation(e.ctx, bob, identity.InvitationRequest{Role: identity.RoleAdmin})
	is(t, err, identity.ErrForbidden)
	adminRole := identity.RoleAdmin
	_, err = e.svc.UpdateAccount(e.ctx, bob, bob.AccountID, identity.AccountChange{Role: &adminRole})
	is(t, err, identity.ErrForbidden)
	_, err = e.svc.AccountPolicy(e.ctx, bob, ap.AccountID)
	is(t, err, identity.ErrForbidden)
}

func TestLastAdminIsProtected(t *testing.T) {
	e := newEnv(t)
	ap := e.principal(t, e.setupAdmin(t))
	adult, disabled := identity.RoleAdult, identity.StateDisabled
	_, err := e.svc.UpdateAccount(e.ctx, ap, ap.AccountID, identity.AccountChange{Role: &adult})
	is(t, err, identity.ErrLastAdmin)
	_, err = e.svc.UpdateAccount(e.ctx, ap, ap.AccountID, identity.AccountChange{State: &disabled})
	is(t, err, identity.ErrLastAdmin)

	second := e.principal(t, e.invite(t, ap, "second@example.test", identity.RoleAdmin, nil))
	// The owner's account is the owner's alone (audit V1, 1.1); one of two admins may step down.
	_, err = e.svc.UpdateAccount(e.ctx, second, ap.AccountID, identity.AccountChange{Role: &adult})
	is(t, err, identity.ErrOwnerOnly)
	if _, err := e.svc.UpdateAccount(e.ctx, second, second.AccountID, identity.AccountChange{Role: &adult}); err != nil {
		t.Fatalf("demoting oneself, one of two admins: %v", err)
	}
}

func TestDisablingAnAccountSignsItOutEverywhere(t *testing.T) {
	e := newEnv(t)
	ap := e.principal(t, e.setupAdmin(t))
	g := e.invite(t, ap, "bob@example.test", identity.RoleAdult, nil)
	disabled := identity.StateDisabled
	bp := e.principal(t, g)
	if _, err := e.svc.UpdateAccount(e.ctx, ap, bp.AccountID, identity.AccountChange{State: &disabled}); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Authenticate(e.ctx, g.Token, local)
	is(t, err, identity.ErrUnauthenticated)
	_, err = e.svc.Login(e.ctx, "bob@example.test", "another long password", web, "", local)
	is(t, err, identity.ErrForbidden)
}

func TestAccountsCannotTouchEachOthersDevices(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	ap := e.principal(t, admin)
	bob := e.principal(t, e.invite(t, ap, "bob@example.test", identity.RoleAdult, nil))

	// Bob tries to sign the admin out of the admin's device.
	err := e.svc.RevokeMyDevice(e.ctx, bob, ap.DeviceID)
	is(t, err, identity.ErrNotFound)
	if _, err := e.svc.Authenticate(e.ctx, admin.Token, local); err != nil {
		t.Fatalf("admin session affected by bob: %v", err)
	}
	// Even the admin cannot sign bob out through "my devices".
	err = e.svc.RevokeMyDevice(e.ctx, ap, bob.DeviceID)
	is(t, err, identity.ErrNotFound)

	devs, err := e.svc.MyDevices(e.ctx, bob)
	if err != nil || len(devs) != 1 || devs[0].ID != bob.DeviceID {
		t.Fatalf("bob's devices = %+v, %v", devs, err)
	}
}

func TestSessionExpiryAndRemoteAccess(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	ap := e.principal(t, admin)
	pol := identity.DefaultPolicy(identity.RoleAdult)
	pol.RemoteAccess = false
	g := e.invite(t, ap, "home@example.test", identity.RoleAdult, &pol)
	_, err := e.svc.Authenticate(e.ctx, g.Token, remote)
	is(t, err, identity.ErrRemoteAccessDenied)
	_, err = e.svc.Login(e.ctx, "home@example.test", "another long password", web, "", remote)
	is(t, err, identity.ErrRemoteAccessDenied)

	e.clock.add(31 * 24 * time.Hour)
	_, err = e.svc.Authenticate(e.ctx, admin.Token, local)
	is(t, err, identity.ErrSessionExpired)
}

func TestChangePasswordRevokesOtherSessions(t *testing.T) {
	e := newEnv(t)
	first := e.setupAdmin(t)
	second := mustLogin(t, e, "admin@example.test", "correct horse battery") // another device
	p := e.principal(t, first)
	err := e.svc.ChangePassword(e.ctx, p, "wrong current pw", "a brand new passphrase")
	is(t, err, identity.ErrInvalidCredentials)
	if err := e.svc.ChangePassword(e.ctx, p, "correct horse battery", "a brand new passphrase"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(e.ctx, first.Token, local); err != nil {
		t.Fatalf("current session must survive: %v", err)
	}
	_, err = e.svc.Authenticate(e.ctx, second.Token, local)
	is(t, err, identity.ErrUnauthenticated)
	mustLogin(t, e, "admin@example.test", "a brand new passphrase")
}

func TestPolicyValidation(t *testing.T) {
	e := newEnv(t)
	ap := e.principal(t, e.setupAdmin(t))
	pol := identity.DefaultPolicy(identity.RoleAdult)
	pol.AllLibraries = false
	pol.LibraryIDs = []id.ID{id.New()}
	_, err := e.svc.PutAccountPolicy(e.ctx, ap, ap.AccountID, pol)
	if !identity.IsValidation(err) {
		t.Fatalf("unknown library accepted: %v", err)
	}
	pol = identity.DefaultPolicy(identity.RoleChild)
	pol.AgeLimit = "18"
	_, err = e.svc.PutAccountPolicy(e.ctx, ap, ap.AccountID, pol)
	if !identity.IsValidation(err) {
		t.Fatalf("bad age limit accepted: %v", err)
	}
}

func TestForgetAccountOnDevice(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	if err := e.svc.Forget(e.ctx, admin.DeviceSecret, p.AccountID); err != nil {
		t.Fatal(err)
	}
	list, _ := e.svc.RememberedAccounts(e.ctx, admin.DeviceSecret, local)
	if len(list) != 0 {
		t.Fatalf("still remembered: %+v", list)
	}
	_, err := e.svc.Authenticate(e.ctx, admin.Token, local)
	is(t, err, identity.ErrUnauthenticated)
	_, err = e.svc.RememberedAccounts(e.ctx, "not-a-device-secret", local)
	is(t, err, identity.ErrDeviceUnknown)
}

// A burst sent at once gets no more tries than a patient guesser: attempts
// are counted before the slow check.
func TestQuickCodeBurstGetsNoMoreTries(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	if err := e.svc.SetQuickCode(e.ctx, p, "2468"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(e.ctx, p, false); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wrong := 0
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "0000", local)
			if errors.Is(err, identity.ErrInvalidCredentials) {
				mu.Lock()
				wrong++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wrong > 4 {
		t.Fatalf("%d codes were checked and refused: at most 5 tries, the 5th locks", wrong)
	}
}

func TestLoginBurstIsBounded(t *testing.T) {
	e := newEnv(t)
	e.setupAdmin(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	checked := 0
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", remote)
			if errors.Is(err, identity.ErrInvalidCredentials) {
				mu.Lock()
				checked++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if checked > 6 {
		t.Fatalf("%d passwords checked in one burst, expected 6 at most", checked)
	}
}

func TestStrangerCannotLockOutTheOwner(t *testing.T) {
	e := newEnv(t)
	e.setupAdmin(t)
	for i := 0; i < 6; i++ {
		_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", remote)
		is(t, err, identity.ErrInvalidCredentials)
	}
	_, err := e.svc.Login(e.ctx, "admin@example.test", "correct horse battery", web, "", remote)
	var ie *identity.Error
	if !errors.As(err, &ie) || ie.Code != "rate_limited" {
		t.Fatalf("the guessing address must be blocked: %v", err)
	}
	if _, err := e.svc.Login(e.ctx, "admin@example.test", "correct horse battery", web, "", local); err != nil {
		t.Fatalf("the owner, from elsewhere, is locked out: %v", err)
	}
}

func TestManyAddressesHitAnAccountCeiling(t *testing.T) {
	e := newEnv(t)
	e.setupAdmin(t)
	for i := 0; i < 51; i++ {
		m := identity.RequestMeta{ClientIP: netip.AddrFrom4([4]byte{203, 0, 113, byte(i)}), Network: identity.NetworkRemote}
		_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", m)
		is(t, err, identity.ErrInvalidCredentials)
	}
	m := identity.RequestMeta{ClientIP: netip.MustParseAddr("198.51.100.1"), Network: identity.NetworkRemote}
	_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", m)
	var ie *identity.Error
	if !errors.As(err, &ie) || ie.Code != "rate_limited" {
		t.Fatalf("no ceiling per account: %v", err)
	}
}

func TestIPv6ClientsAreThrottledByPrefix(t *testing.T) {
	e := newEnv(t)
	e.setupAdmin(t)
	for i := 0; i < 6; i++ {
		m := identity.RequestMeta{ClientIP: netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 15: byte(i + 1)}), Network: identity.NetworkRemote}
		_, err := e.svc.Login(e.ctx, "nobody@example.test", "wrong password!!", web, "", m)
		is(t, err, identity.ErrInvalidCredentials)
	}
	m := identity.RequestMeta{ClientIP: netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 200}), Network: identity.NetworkRemote}
	_, err := e.svc.Login(e.ctx, "other@example.test", "wrong password!!", web, "", m)
	var ie *identity.Error
	if !errors.As(err, &ie) || ie.Code != "rate_limited" {
		t.Fatalf("rotating inside one /64 escapes the limit: %v", err)
	}
}

// Signing in to one's own account does not clear the failures of the address,
// or a guest could guess other people's passwords without end.
func TestSigningInKeepsTheFailuresOfTheAddress(t *testing.T) {
	e := newEnv(t)
	ap := e.principal(t, e.setupAdmin(t))
	e.invite(t, ap, "guest@example.test", identity.RoleAdult, nil)
	for i := 0; i < 6; i++ {
		_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", remote)
		is(t, err, identity.ErrInvalidCredentials)
		if i == 3 {
			if _, err := e.svc.Login(e.ctx, "guest@example.test", "another long password", web, "", remote); err != nil {
				t.Fatalf("guest login: %v", err)
			}
		}
	}
	_, err := e.svc.Login(e.ctx, "admin@example.test", "wrong password!!", web, "", remote)
	var ie *identity.Error
	if !errors.As(err, &ie) || ie.Code != "rate_limited" {
		t.Fatalf("a sign-in cleared the failures: %v", err)
	}
}

func TestChangingThePasswordRemovesQuickCodes(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	if err := e.svc.SetQuickCode(e.ctx, p, "2468"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ChangePassword(e.ctx, p, "correct horse battery", "another long passphrase"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(e.ctx, p, false); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", local)
	is(t, err, identity.ErrQuickCodeNotAllowed)
}

func TestARevokedSessionCannotBeActivated(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	if err := e.svc.Logout(e.ctx, p, true); err != nil {
		t.Fatal(err)
	}
	if err := e.store.ActivateSession(e.ctx, p.SessionID, []byte("new token hash"), e.clock.now(), e.clock.now().Add(time.Hour)); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("revoked session activated: %v", err)
	}
}

func TestAChildAlwaysHasAnAgeLimit(t *testing.T) {
	e := newEnv(t)
	ap := e.principal(t, e.setupAdmin(t))
	free := identity.DefaultPolicy(identity.RoleAdult)
	if _, err := e.svc.CreateInvitation(e.ctx, ap, identity.InvitationRequest{Role: identity.RoleChild, Policy: &free}); !identity.IsValidation(err) {
		t.Fatalf("child invited without a limit: %v", err)
	}
	g := e.invite(t, ap, "kid@example.test", identity.RoleChild, nil)
	kid := e.principal(t, g).AccountID
	if _, err := e.svc.PutAccountPolicy(e.ctx, ap, kid, free); !identity.IsValidation(err) {
		t.Fatalf("limit removed from a child: %v", err)
	}
	a := e.invite(t, ap, "grown@example.test", identity.RoleAdult, nil)
	adult := e.principal(t, a).AccountID
	child := identity.RoleChild
	if _, err := e.svc.UpdateAccount(e.ctx, ap, adult, identity.AccountChange{Role: &child}); err != nil {
		t.Fatal(err)
	}
	pol, err := e.svc.AccountPolicy(e.ctx, ap, adult)
	if err != nil {
		t.Fatal(err)
	}
	if pol.AgeLimit != identity.DefaultPolicy(identity.RoleChild).AgeLimit {
		t.Fatalf("adult turned child keeps age limit %v", pol.AgeLimit)
	}
}

// Audit V1, 1.5 (the owner's decision, 2026-11-29): a quick code works 90 days after the password was
// last entered on the device, and a session opened by the code cannot set a new one to last longer.
func TestQuickCodeExpiresWithoutThePassword(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	if err := e.svc.SetQuickCode(e.ctx, p, "2468"); err != nil {
		t.Fatal(err)
	}
	lockAndUnlock := func(method, secret string) (identity.Principal, error) {
		cur, err := e.svc.Authenticate(e.ctx, admin.Token, local)
		if err == nil {
			_ = e.svc.Logout(e.ctx, cur, false)
		}
		g, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, method, secret, local)
		if err != nil {
			return identity.Principal{}, err
		}
		admin.Token = g.Token
		return e.principal(t, g), nil
	}

	// Day 80: the code works; the session it opens cannot make a new code.
	e.clock.add(80 * 24 * time.Hour)
	q, err := lockAndUnlock("quick_code", "2468")
	if err != nil {
		t.Fatalf("day 80: %v", err)
	}
	is(t, e.svc.SetQuickCode(e.ctx, q, "1357"), identity.ErrPasswordFirst)

	// Day 89: the password, which starts the 90 days again.
	e.clock.add(9 * 24 * time.Hour)
	if _, err := lockAndUnlock("password", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	e.clock.add(80 * 24 * time.Hour) // day 169: 80 days after the password
	if _, err := lockAndUnlock("quick_code", "2468"); err != nil {
		t.Fatalf("80 days after the password: %v", err)
	}

	// Past 90 days without the password (day 179.5, the session itself lives 180): the code is offered
	// no more, then refused and gone.
	e.clock.add(10*24*time.Hour + 12*time.Hour)
	cur, _ := e.svc.Authenticate(e.ctx, admin.Token, local)
	_ = e.svc.Logout(e.ctx, cur, false)
	list, _ := e.svc.RememberedAccounts(e.ctx, admin.DeviceSecret, local)
	if len(list) != 1 || len(list[0].UnlockMethods) != 1 {
		t.Fatalf("an expired code still offered: %+v", list)
	}
	_, err = e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", local)
	is(t, err, identity.ErrQuickCodeExpired)
	_, err = e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", local)
	is(t, err, identity.ErrQuickCodeNotAllowed)
}

// ADR 0060: the command on the machine is the way back for whoever lost the phone too; a session opened
// by quick code cannot turn double authentication on; an administrator turns it off for a member.
func TestSecondFactorWayBackAndLimits(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	on := func(p identity.Principal) {
		t.Helper()
		en, err := e.svc.StartSecondFactor(e.ctx, p, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		c, _ := totp.Code(en.Secret, e.clock.now())
		if _, err := e.svc.ConfirmSecondFactor(e.ctx, p, c); err != nil {
			t.Fatal(err)
		}
	}
	on(p)
	_, err := e.svc.Login(e.ctx, "admin@example.test", "correct horse battery", web, "", local)
	is(t, err, identity.ErrSecondFactorRequired)

	dir := t.TempDir()
	e.svc.SetLocalResetFile(filepath.Join(dir, identity.LocalResetFile))
	res, err := identity.WriteLocalReset(dir, "admin@example.test", e.clock.now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RedeemPasswordReset(e.ctx, res.Code, "a brand new passphrase", web, "", local); err != nil {
		t.Fatalf("the command's code: %v", err)
	}
	if on, _ := e.svc.HasSecondFactor(e.ctx, p.AccountID); on {
		t.Fatal("the command's code left the double authentication")
	}
	if _, err := e.svc.Login(e.ctx, "admin@example.test", "a brand new passphrase", web, "", local); err != nil {
		t.Fatalf("password alone after the way back: %v", err)
	}

	// A member's: not from a quick-code session; the administrator may turn it off.
	g := e.invite(t, e.principal(t, mustLogin(t, e, "admin@example.test", "a brand new passphrase")), "bob@example.test", identity.RoleAdult, nil)
	bob := e.principal(t, g)
	quick := bob
	quick.QuickUnlocked = true
	_, err = e.svc.StartSecondFactor(e.ctx, quick, "another long password")
	is(t, err, identity.ErrPasswordFirst)
	e.clock.add(time.Minute)
	en, err := e.svc.StartSecondFactor(e.ctx, bob, "another long password")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := totp.Code(en.Secret, e.clock.now())
	if _, err := e.svc.ConfirmSecondFactor(e.ctx, bob, c); err != nil {
		t.Fatal(err)
	}
	ap := e.principal(t, mustLogin(t, e, "admin@example.test", "a brand new passphrase"))
	if err := e.svc.DisableSecondFactorOf(e.ctx, ap, bob.AccountID); err != nil {
		t.Fatal(err)
	}
	is(t, e.svc.DisableSecondFactorOf(e.ctx, ap, bob.AccountID), identity.ErrSecondFactorOff)
}
