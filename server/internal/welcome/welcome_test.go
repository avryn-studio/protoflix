package welcome_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/welcome"
	"protoflix/server/internal/welcome/sqlstore"
	"protoflix/server/migrations"
)

func setup(t *testing.T) (*welcome.Service, *welcome.Module, identity.Principal) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "w.db")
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
	aid := id.New()
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, 'a@x.test', 'a@x.test', 'Mamie', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, aid.Bytes()); err != nil {
		t.Fatal(err)
	}
	s := welcome.New(sqlstore.New(db))
	return s, &welcome.Module{S: s}, identity.Principal{AccountID: aid, Role: identity.RoleAdult, Network: identity.NetworkRemote}
}

func TestWelcomeOffSaysSo(t *testing.T) {
	s, _, p := setup(t)
	if _, err := s.Record(context.Background(), p, 1, 1, ""); !errors.Is(err, welcome.ErrOff) {
		t.Fatalf("off: %v", err)
	}
	if _, on := s.Current(); on {
		t.Fatal("on by default")
	}
}

func TestSettingsAreCleaned(t *testing.T) {
	s, mod, _ := setup(t)
	ctx := context.Background()
	long := ""
	for range 600 {
		long += "é"
	}
	mod.Configure(ctx, true, map[string]any{"public_url": " https://films.exemple.fr/pf/?x=1 ", "message": long})
	info, on := s.Current()
	if !on || info.PublicURL != "https://films.exemple.fr/pf" || len([]rune(info.Message)) != welcome.MaxMessage {
		t.Fatalf("info: %+v", info)
	}
	if err := mod.Check(ctx); err != nil {
		t.Fatal(err)
	}
	mod.Configure(ctx, true, map[string]any{"public_url": "films.exemple.fr"})
	if info, _ := s.Current(); info.PublicURL != "" || mod.Check(ctx) == nil {
		t.Fatalf("an address without scheme was taken: %+v", info)
	}
	mod.Configure(ctx, true, map[string]any{"public_url": "https://user:pw@x.test"})
	if info, _ := s.Current(); info.PublicURL != "" {
		t.Fatal("credentials kept in the address")
	}
}

func TestMeasuresKeptAndShownToAdmins(t *testing.T) {
	s, mod, p := setup(t)
	ctx := context.Background()
	mod.Configure(ctx, true, nil)
	for i := range 25 {
		if _, err := s.Record(ctx, p, int64(1_000_000*(i+1)), 30, "tv"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Record(ctx, p, 1, 1, "toaster"); !errors.Is(err, welcome.ErrInvalid) {
		t.Fatalf("unknown device: %v", err)
	}
	if _, err := s.Latest(ctx, p); !errors.Is(err, welcome.ErrForbidden) {
		t.Fatalf("not an admin: %v", err)
	}
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	list, err := s.Latest(ctx, admin)
	if err != nil || len(list) != 1 {
		t.Fatalf("latest: %+v %v", list, err)
	}
	c := list[0]
	if c.DownBps != 25_000_000 || c.Network != "remote" || c.Device != "tv" || c.DisplayName != "Mamie" {
		t.Fatalf("check: %+v", c)
	}
	if err := mod.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Latest(ctx, admin); len(list) != 0 {
		t.Fatal("purge kept measures")
	}
}
