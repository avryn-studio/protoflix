//go:build windows

package storage

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// closedParent is a folder open to this account inside one that is not, as a
// folder of someone's profile given to the service.
func closedParent(t *testing.T) (closed, open string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	grand := filepath.Join(base, "grand")
	closed = filepath.Join(grand, "closed")
	open = filepath.Join(closed, "open")
	if err := os.MkdirAll(open, 0o755); err != nil {
		t.Fatal(err)
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	set := func(dir, sddl string) {
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			t.Fatal(err)
		}
		acl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
			t.Fatal(err)
		}
	}
	full := "D:P(A;OICI;FA;;;" + me.User.Sid.String() + ")"
	set(open, full)
	set(closed, "D:P(D;;FA;;;"+me.User.Sid.String()+")")
	set(grand, "D:P(D;;FA;;;"+me.User.Sid.String()+")")
	t.Cleanup(func() { set(grand, full); set(closed, full) })
	return closed, open
}

func TestRealPathInsideAClosedFolder(t *testing.T) {
	closed, open := closedParent(t)
	if _, err := filepath.EvalSymlinks(open); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("EvalSymlinks = %v: this test no longer shows anything", err)
	}
	film := filepath.Join(open, "Film.mkv")
	if err := os.WriteFile(film, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{open, film} {
		if got, err := RealPath(p); err != nil || !strings.EqualFold(got, p) {
			t.Errorf("RealPath(%s) = %q, %v", p, got, err)
		}
	}
	if _, err := RealPath(closed); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("RealPath of the closed folder = %v", err)
	}
	if _, err := RealPath(filepath.Join(open, "absent")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("RealPath of nothing = %v", err)
	}

	// A link there must not lead to the server's data unseen.
	data := t.TempDir()
	link := filepath.Join(open, "link")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, data).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := NormalizeRoot(link, data); err == nil {
		t.Error("a link to the data folder was accepted")
	}
	if _, err := NormalizeRoot(open, data); err != nil {
		t.Errorf("the open folder: %v", err)
	}
}
