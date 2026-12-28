package winapp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestFolderIsOpenedToTheServerAndClosed(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "Vidéos")
	film := filepath.Join(dir, "Été", "film.mkv")
	if err := os.MkdirAll(filepath.Dir(film), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(film, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rights := func(path string) string {
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		for _, ace := range strings.Split(sd.String(), "(") {
			if strings.Contains(ace, ServiceSID(Service)) {
				return ace
			}
		}
		return ""
	}
	before := rights(dir)
	if before != "" {
		t.Fatal(before)
	}
	for _, c := range []struct {
		write bool
		mask  string
	}{{false, "0x1200a9"}, {true, "0x1301bf"}, {false, "0x1200a9"}} {
		if err := setRights(dir, mask(c.write), windows.SET_ACCESS); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{dir, film} {
			if got := rights(p); !strings.Contains(got, ";"+c.mask+";") {
				t.Errorf("write %v, %s: %q", c.write, p, got)
			}
		}
	}
	if err := setRights(dir, 0, windows.REVOKE_ACCESS); err != nil {
		t.Fatal(err)
	}
	if got := rights(dir) + rights(film); got != "" {
		t.Errorf("still there: %s", got)
	}
}

func TestWhatIsNotAFolderOfFilmsIsRefused(t *testing.T) {
	windir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{windir, filepath.Join(windir, "System32"), filepath.VolumeName(windir) + `\`, home, filepath.Dir(home)} {
		if err := openable(p); !errors.Is(err, ErrTooWide) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := openable(t.TempDir()); err != nil {
		t.Error(err)
	}
	if err := openable(filepath.Join(t.TempDir(), "none")); !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
}
