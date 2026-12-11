package sqlstore_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func TestSetupNeedsTheCodeOfTheLogs(t *testing.T) {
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
	defer db.Close()
	code := identity.NewSetupToken()
	done := 0 // OnSetup calls: the code's file goes then
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{Hasher: identity.NewHasher(fastArgon, 2), SetupToken: code,
		OnSetup: func() { done++ }})
	if err != nil {
		t.Fatal(err)
	}
	acc := identity.NewAccount{Email: "admin@example.test", Password: "correct horse battery", DisplayName: "A"}
	for _, wrong := range []string{"", "WRONG-CODE"} {
		acc.SetupToken = wrong
		if _, err := svc.Setup(ctx, acc, web, "", local); !errors.Is(err, identity.ErrSetupToken) {
			t.Fatalf("setup with code %q: %v", wrong, err)
		}
	}
	if done != 0 {
		t.Fatalf("OnSetup ran %d times before the setup", done)
	}
	// Copied by hand: case and dashes do not matter.
	acc.SetupToken = strings.ToLower(strings.ReplaceAll(code, "-", " "))
	if _, err := svc.Setup(ctx, acc, web, "", local); err != nil {
		t.Fatalf("right code refused: %v", err)
	}
	acc.SetupToken = code
	if _, err := svc.Setup(ctx, acc, web, "", local); !errors.Is(err, identity.ErrSetupDone) {
		t.Fatalf("second setup: %v", err)
	}
	if done != 1 {
		t.Fatalf("OnSetup ran %d times, want once", done)
	}
}

func TestGuessingTheSetupCodeIsLimited(t *testing.T) {
	e := newEnv(t)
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
	defer db.Close()
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{Hasher: identity.NewHasher(fastArgon, 2), SetupToken: "ABCD-EFGH", Now: e.clock.now})
	if err != nil {
		t.Fatal(err)
	}
	acc := identity.NewAccount{Email: "admin@example.test", Password: "correct horse battery", DisplayName: "A", SetupToken: "nope"}
	for range 6 {
		if _, err := svc.Setup(ctx, acc, web, "", local); !errors.Is(err, identity.ErrSetupToken) {
			t.Fatal(err)
		}
	}
	var ie *identity.Error
	if _, err := svc.Setup(ctx, acc, web, "", local); !errors.As(err, &ie) || ie.Code != "rate_limited" {
		t.Fatalf("no limit on guessing: %v", err)
	}
}

// A code is enough to watch, never to administer.
func TestAQuickCodeDoesNotAdminister(t *testing.T) {
	e := newEnv(t)
	admin := e.setupAdmin(t)
	p := e.principal(t, admin)
	if !p.IsAdmin() || p.AdminPasswordRequired() {
		t.Fatalf("after the password: %+v", p)
	}
	if err := e.svc.SetQuickCode(e.ctx, p, "2468"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(e.ctx, p, false); err != nil {
		t.Fatal(err)
	}
	g, err := e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", local)
	if err != nil {
		t.Fatal(err)
	}
	if !g.QuickUnlocked {
		t.Fatal("grant does not say so")
	}
	q, err := e.svc.Authenticate(e.ctx, g.Token, local)
	if err != nil {
		t.Fatal(err)
	}
	if q.IsAdmin() || !q.AdminPasswordRequired() {
		t.Fatalf("after the code: %+v", q)
	}
	if _, err := e.svc.ListAccounts(e.ctx, q); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("accounts listed after a quick code: %v", err)
	}
	child := identity.RoleChild
	if _, err := e.svc.UpdateAccount(e.ctx, q, q.AccountID, identity.AccountChange{Role: &child}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("role changed after a quick code: %v", err)
	}
	if _, err := e.svc.CreateInvitation(e.ctx, q, identity.InvitationRequest{Role: identity.RoleAdmin}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("admin invited after a quick code: %v", err)
	}

	if err := e.svc.ConfirmPassword(e.ctx, q, "wrong password!!"); !errors.Is(err, identity.ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := e.svc.ConfirmPassword(e.ctx, q, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	q, err = e.svc.Authenticate(e.ctx, g.Token, local)
	if err != nil {
		t.Fatal(err)
	}
	if !q.IsAdmin() {
		t.Fatalf("rights not back: %+v", q)
	}

	// A new lock asks again; a password unlock gives everything at once.
	if err := e.svc.Logout(e.ctx, q, false); err != nil {
		t.Fatal(err)
	}
	g, err = e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "quick_code", "2468", local)
	if err != nil {
		t.Fatal(err)
	}
	q, _ = e.svc.Authenticate(e.ctx, g.Token, local)
	if q.IsAdmin() {
		t.Fatal("confirmation outlived the lock")
	}
	if err := e.svc.Logout(e.ctx, q, false); err != nil {
		t.Fatal(err)
	}
	g, err = e.svc.Unlock(e.ctx, admin.DeviceSecret, p.AccountID, "password", "correct horse battery", local)
	if err != nil {
		t.Fatal(err)
	}
	q, _ = e.svc.Authenticate(e.ctx, g.Token, local)
	if !q.IsAdmin() || g.QuickUnlocked {
		t.Fatalf("password unlock: %+v", q)
	}
}

func TestLiveTVRightFollowsTheRole(t *testing.T) {
	e := newEnv(t)
	ap := e.principal(t, e.setupAdmin(t))
	if !ap.Policy.LiveTVAllowed {
		t.Fatal("admin without live TV")
	}
	kid := e.principal(t, e.invite(t, ap, "kid@example.test", identity.RoleChild, nil))
	if kid.Policy.LiveTVAllowed {
		t.Fatal("child has live TV by default")
	}
	adult := e.principal(t, e.invite(t, ap, "grown@example.test", identity.RoleAdult, nil))
	if !adult.Policy.LiveTVAllowed {
		t.Fatal("adult without live TV")
	}
	child := identity.RoleChild
	if _, err := e.svc.UpdateAccount(e.ctx, ap, adult.AccountID, identity.AccountChange{Role: &child}); err != nil {
		t.Fatal(err)
	}
	pol, err := e.svc.AccountPolicy(e.ctx, ap, adult.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if pol.LiveTVAllowed {
		t.Fatal("adult turned child keeps live TV")
	}
	// The administrator can open it, knowingly, and it is stored.
	pol.LiveTVAllowed = true
	if _, err := e.svc.PutAccountPolicy(e.ctx, ap, adult.AccountID, pol); err != nil {
		t.Fatal(err)
	}
	if pol, _ = e.svc.AccountPolicy(e.ctx, ap, adult.AccountID); !pol.LiveTVAllowed {
		t.Fatal("right not stored")
	}
}

// Through the gateway of a container (the browser of the machine that runs
// Docker, Docker Desktop), the setup code is enough to create the first
// administrator; without a setup code, the gateway stays remote.
func TestSetupThroughTheContainerGatewayNeedsTheCode(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	gw := identity.RequestMeta{ClientIP: remote.ClientIP, Network: identity.NetworkRemote, ContainerGateway: true}
	acc := identity.NewAccount{Email: "admin@example.test", Password: "correct horse battery", DisplayName: "A"}
	if _, err := e.svc.Setup(ctx, acc, web, "", gw); !errors.Is(err, identity.ErrRemoteAccessDenied) {
		t.Fatalf("gateway without a setup code: %v", err)
	}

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
	defer db.Close()
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{Hasher: identity.NewHasher(fastArgon, 2), SetupToken: "ABCD-EFGH", Now: e.clock.now})
	if err != nil {
		t.Fatal(err)
	}
	acc.SetupToken = "nope"
	if _, err := svc.Setup(ctx, acc, web, "", gw); !errors.Is(err, identity.ErrSetupToken) {
		t.Fatalf("gateway, wrong code: %v", err)
	}
	acc.SetupToken = "ABCD-EFGH"
	if _, err := svc.Setup(ctx, acc, web, "", remote); !errors.Is(err, identity.ErrRemoteAccessDenied) {
		t.Fatalf("outside, right code: %v", err)
	}
	g, err := svc.Setup(ctx, acc, web, "", gw)
	if err != nil || g.Account.Role != identity.RoleAdmin {
		t.Fatalf("gateway, right code: %+v, %v", g, err)
	}
}
