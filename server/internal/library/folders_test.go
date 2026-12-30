package library_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
)

func TestMakeFolder(t *testing.T) {
	svc, admin, data, root := browseEnv(t)
	ctx := context.Background()
	made, err := svc.MakeFolder(ctx, admin, root, "  Séries d'été ")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "Séries d'été"); made != want {
		t.Fatalf("made %q, want %q", made, want)
	}
	if st, err := os.Stat(made); err != nil || !st.IsDir() {
		t.Fatalf("not there: %v", err)
	}
	l, err := svc.Browse(ctx, admin, made)
	if err != nil || l.RemoveProblem != "" || l.WriteProblem != "" {
		t.Fatalf("a new folder should be writable and removable: %+v, %v", l, err)
	}
	// Its name is taken, by a folder or by a file.
	if err := os.WriteFile(filepath.Join(root, "note"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Séries d'été", "note"} {
		if _, err := svc.MakeFolder(ctx, admin, root, name); !errors.Is(err, library.ErrFolderExists) {
			t.Errorf("%q: %v", name, err)
		}
	}
	bad := []string{"", "  ", ".", "..", "../ailleurs", "a/b", `a\b`, "/tmp/x", ".caché", "@eaDir", "a\nb", "a\x00b", strings.Repeat("x", 256)}
	if runtime.GOOS == "windows" {
		bad = append(bad, "a:b", "NUL", "con", "a?", "fin.", `C:\x`)
	}
	for _, name := range bad {
		if _, err := svc.MakeFolder(ctx, admin, root, name); !errors.Is(err, library.ErrFolderName) {
			t.Errorf("%q: %v", name, err)
		}
	}
	for parent, want := range map[string]error{
		data:                          library.ErrBrowseRefused,
		filepath.Join(root, "absent"): library.ErrBrowseMissing,
		"relatif":                     library.ErrBadBrowsePath,
		"":                            library.ErrBadBrowsePath,
	} {
		if _, err := svc.MakeFolder(ctx, admin, parent, "x"); !errors.Is(err, want) {
			t.Errorf("in %q: %v, want %v", parent, err, want)
		}
	}
	// The data folder's own name, asked for from its parent.
	if _, err := svc.MakeFolder(ctx, admin, filepath.Dir(data), filepath.Base(data)); !errors.Is(err, library.ErrBrowseRefused) {
		t.Errorf("the data folder: %v", err)
	}
	if _, err := svc.MakeFolder(ctx, identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}, root, "x"); !errors.Is(err, library.ErrForbidden) {
		t.Errorf("not an administrator: %v", err)
	}
}

func TestRemoveFolder(t *testing.T) {
	places := t.TempDir()
	svc, admin, data, root := browseEnv(t, library.Place{Path: places})
	ctx := context.Background()
	mk := func(parts ...string) string {
		p := filepath.Join(append([]string{root}, parts...)...)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	empty, full, hidden, nested, used := mk("vide"), mk("plein"), mk("caché"), mk("parent"), mk("usage", "Films")
	mk("parent", "enfant")
	for _, f := range []string{filepath.Join(full, "film.mkv"), filepath.Join(hidden, ".seul")} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Create(ctx, admin, "Films", library.Movies, []string{used}); err != nil {
		t.Fatal(err)
	}
	inUse := mk("usage", "Films", "sous-dossier")

	// The library is empty but for that folder: neither it nor what holds it goes.
	for path, want := range map[string]error{
		full: library.ErrFolderNotEmpty, hidden: library.ErrFolderNotEmpty, nested: library.ErrFolderNotEmpty,
		used: library.ErrFolderInUse, filepath.Dir(used): library.ErrFolderInUse, root: library.ErrFolderInUse,
		places: library.ErrFolderProtected, data: library.ErrBrowseRefused, filepath.Dir(data): library.ErrFolderProtected,
		filepath.Join(full, "film.mkv"): library.ErrFolderProtected,
		filepath.Join(root, "absent"):   library.ErrBrowseMissing, "relatif": library.ErrBadBrowsePath, "": library.ErrBadBrowsePath,
		filepath.VolumeName(root) + string(filepath.Separator): library.ErrFolderProtected,
	} {
		if err := svc.RemoveFolder(ctx, admin, path); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", path, err, want)
		}
	}
	for _, f := range []string{filepath.Join(full, "film.mkv"), filepath.Join(hidden, ".seul"), used, places, data} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s went away: %v", f, err)
		}
	}
	if err := svc.RemoveFolder(ctx, identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}, empty); !errors.Is(err, library.ErrForbidden) {
		t.Errorf("not an administrator: %v", err)
	}
	for path, want := range map[string]string{empty: "", full: library.RemoveNotEmpty, used: library.RemoveInUse, places: library.RemoveProtected} {
		if l, err := svc.Browse(ctx, admin, path); err != nil || l.RemoveProblem != want {
			t.Errorf("%s: %q, want %q (%v)", path, l.RemoveProblem, want, err)
		}
	}
	// An empty folder goes, inside a library too.
	for _, path := range []string{empty, inUse} {
		if err := svc.RemoveFolder(ctx, admin, path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", path, err)
		}
	}
}

// A link is neither removed nor a way round the server's data.
func TestFoldersThroughLinks(t *testing.T) {
	svc, admin, data, root := browseEnv(t)
	ctx := context.Background()
	real := filepath.Join(root, "vrai")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link, toData := filepath.Join(root, "lien"), filepath.Join(root, "vers-les-données")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no links here:", err)
	}
	if err := os.Symlink(data, toData); err != nil {
		t.Fatal(err)
	}
	if err := svc.RemoveFolder(ctx, admin, link); !errors.Is(err, library.ErrFolderProtected) {
		t.Errorf("a link: %v", err)
	}
	if _, err := svc.MakeFolder(ctx, admin, toData, "x"); !errors.Is(err, library.ErrBrowseRefused) {
		t.Errorf("in the data, through a link: %v", err)
	}
	if err := svc.RemoveFolder(ctx, admin, toData); !errors.Is(err, library.ErrBrowseRefused) {
		t.Errorf("the data, through a link: %v", err)
	}
	made, err := svc.MakeFolder(ctx, admin, link, "dedans")
	if err != nil || made != filepath.Join(link, "dedans") {
		t.Fatalf("%q, %v", made, err)
	}
	if err := svc.RemoveFolder(ctx, admin, made); err != nil {
		t.Error(err)
	}
}

func TestFolderRights(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix rights")
	}
	shell := func() string { // the umask of the process, as a new program gets it
		out, err := exec.Command("sh", "-c", "umask").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	before := shell()
	svc, admin, _, root := browseEnv(t)
	ctx := context.Background()
	open := filepath.Join(root, "ouvert")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	// A shared folder, which hands its group down.
	if err := os.Chmod(open, 0o775|os.ModeSetgid); err != nil {
		t.Fatal(err)
	}
	made, err := svc.MakeFolder(ctx, admin, open, "Films")
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(made); err != nil || st.Mode().Perm() != 0o775 || st.Mode()&os.ModeSetgid == 0 {
		t.Errorf("rights of the new folder: %v, %v, want those of the folder it is in", st.Mode(), err)
	}
	if after := shell(); after != before {
		t.Errorf("the server's umask went from %s to %s", before, after)
	}
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	if err := os.Chmod(open, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(open, 0o755) })
	if _, err := svc.MakeFolder(ctx, admin, open, "Séries"); !errors.Is(err, library.ErrFolderDenied) {
		t.Errorf("a closed folder: %v", err)
	}
	if err := svc.RemoveFolder(ctx, admin, made); !errors.Is(err, library.ErrFolderDenied) {
		t.Errorf("in a closed folder: %v", err)
	}
	if l, err := svc.Browse(ctx, admin, open); err != nil || l.WriteProblem != library.WriteDenied {
		t.Errorf("a closed folder is not said: %+v, %v", l, err)
	}
}
