package library_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

func browseEnv(t *testing.T, places ...library.Place) (*library.Service, identity.Principal, string, string) {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "b.db")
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
	svc := library.NewService(sqlstore.New(db), library.Options{DataDir: data, Places: func() []library.Place { return places },
		IsMedia: func(n string) bool { return strings.HasSuffix(n, ".mkv") }})
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	return svc, admin, data, t.TempDir()
}

func find(l library.Listing, name string) *library.BrowseEntry {
	for i := range l.Entries {
		if l.Entries[i].Name == name {
			return &l.Entries[i]
		}
	}
	return nil
}

func TestBrowse(t *testing.T) {
	svc, admin, data, root := browseEnv(t)
	ctx := context.Background()
	for _, d := range []string{"Films", "Séries", "vide", ".cache", "@eaDir", "déjà utilisé"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"Films/a.mkv", "Films/b.mkv", "Films/notes.txt", "secret.txt"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(f)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Create(ctx, admin, "Existante", library.Movies, []string{filepath.Join(root, "déjà utilisé")}); err != nil {
		t.Fatal(err)
	}
	l, err := svc.Browse(ctx, admin, root)
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != root || l.Parent == nil || *l.Parent != filepath.Dir(root) {
		t.Fatalf("listing: %+v", l)
	}
	// Folders only: no file, nothing hidden, nothing technical.
	var names []string
	for _, e := range l.Entries {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, "|"); got != "déjà utilisé|Films|Séries|vide" {
		t.Fatalf("entries: %s", got)
	}
	if f := find(l, "Films"); f == nil || f.MediaHint == nil || *f.MediaHint != 2 || f.Refused || !f.Browsable {
		t.Fatalf("Films: %+v", f)
	}
	if v := find(l, "vide"); v.MediaHint == nil || *v.MediaHint != 0 {
		t.Fatalf("vide: %+v", v)
	}
	if u := find(l, "déjà utilisé"); !u.Refused || u.ReasonCode != library.ReasonOverlapsSource || !u.Browsable {
		t.Fatalf("used folder: %+v", u)
	}
	// The parent of a source can be walked through, not chosen.
	if l.Current == nil || !l.Current.Refused || !l.Current.Browsable {
		t.Fatalf("current: %+v", l.Current)
	}

	// The server's data and everything under it are never listed.
	if _, err := svc.Browse(ctx, admin, data); !errors.Is(err, library.ErrBrowseRefused) {
		t.Fatalf("data dir: %v", err)
	}
	if _, err := svc.Browse(ctx, admin, filepath.Join(root, "absent")); !errors.Is(err, library.ErrBrowseMissing) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := svc.Browse(ctx, admin, "relative/path"); !errors.Is(err, library.ErrBadBrowsePath) {
		t.Fatalf("relative: %v", err)
	}
	// Admins only.
	if _, err := svc.Browse(ctx, identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}, root); !errors.Is(err, library.ErrForbidden) {
		t.Fatalf("adult: %v", err)
	}
	// Roots: something to start from, and no refused drive hides its listing.
	starts, err := svc.Browse(ctx, admin, "")
	if err != nil || len(starts.Entries) == 0 || starts.Parent != nil {
		t.Fatalf("roots: %+v, %v", starts, err)
	}
	if !starts.Entries[0].Browsable || !starts.Entries[0].Refused || starts.Entries[0].ReasonCode != storage.ReasonWholeDrive {
		t.Fatalf("a drive is walked through, not chosen: %+v", starts.Entries[0])
	}
	// The system's disk says its size (V2).
	if d := starts.Entries[0].Disk; d == nil || !d.System || d.TotalBytes <= 0 || d.FreeBytes < 0 || d.FreeBytes > d.TotalBytes {
		t.Fatalf("system disk: %+v", d)
	}
}

// The folders the administrator opened to the server come first; one that is
// not there any more is left out.
func TestBrowseStartsWithTheOpenedPlaces(t *testing.T) {
	films := t.TempDir()
	svc, admin, _, _ := browseEnv(t, library.Place{Path: filepath.Join(films, "gone")}, library.Place{Path: films})
	l, err := svc.Browse(context.Background(), admin, "")
	if err != nil || len(l.Entries) < 2 {
		t.Fatalf("%+v, %v", l, err)
	}
	if e := l.Entries[0]; e.Path != films || e.Refused || !e.Browsable {
		t.Errorf("first: %+v", e)
	}
}

func TestBrowseRefusesSystemAreasAndLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix system paths; links need privileges on Windows")
	}
	svc, admin, data, root := browseEnv(t)
	ctx := context.Background()
	for _, p := range []string{"/etc", "/proc", "/root", "/var/lib", "/etc/ssl"} {
		if _, err := svc.Browse(ctx, admin, p); !errors.Is(err, library.ErrBrowseRefused) && !errors.Is(err, library.ErrBrowseMissing) && !errors.Is(err, library.ErrBrowseDenied) {
			t.Errorf("%s listed: %v", p, err)
		} else if err == nil {
			t.Errorf("%s listed", p)
		}
	}
	// A link inside an allowed folder cannot lead there.
	for name, target := range map[string]string{"vers-etc": "/etc", "vers-data": data} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	l, err := svc.Browse(ctx, admin, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vers-etc", "vers-data"} {
		e := find(l, name)
		if e == nil || e.Browsable || !e.Refused {
			t.Errorf("%s: %+v", name, e)
		}
		if _, err := svc.Browse(ctx, admin, filepath.Join(root, name)); !errors.Is(err, library.ErrBrowseRefused) {
			t.Errorf("%s followed: %v", name, err)
		}
	}
}
