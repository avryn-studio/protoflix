package library

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"protoflix/server/internal/platform/fsinfo"
)

func TestTheLineThatOpensAFolder(t *testing.T) {
	if u := unitOf("0::/system.slice/protoflix.service\n"); u != "protoflix.service" {
		t.Errorf("unit: %q", u)
	}
	for _, s := range []string{"", "0::/\n", "0::/user.slice/user-1000.slice/session-2.scope\n"} {
		if u := unitOf(s); u != "" {
			t.Errorf("unit of %q: %q", s, u)
		}
	}
	root := `/srv/Mes films d'été 100%`
	ro := writeFix(root, WriteReadOnly, "protoflix", "protoflix.service", false)
	if strings.Contains(ro, "setfacl") || !strings.Contains(ro, `'-/srv/Mes films d'\''été 100%%'`) || !strings.HasSuffix(ro, "sudo systemctl restart protoflix.service") {
		t.Errorf("read-only: %s", ro)
	}
	if denied := writeFix(root, WriteDenied, "protoflix", "protoflix.service", false); !strings.HasPrefix(denied, "sudo setfacl -R -m 'u:protoflix:rwX,d:u:protoflix:rwX' ") || !strings.HasSuffix(denied, ro) {
		t.Errorf("denied: %s", denied)
	}
	if s := writeFix(root, WriteDenied, "protoflix", "protoflix.service", true); s != "" {
		t.Errorf("a share's rights are set on the NAS: %s", s)
	}
}

func TestTheLineThatOpensAFolderOnWindows(t *testing.T) {
	const account = `NT SERVICE\ProtoFlix`
	for root, want := range map[string]string{
		`D:\Films`:            `icacls "D:\Films" /grant "NT SERVICE\ProtoFlix:(OI)(CI)M"`,
		`D:\Films d'été & co`: `icacls "D:\Films d'été & co" /grant "NT SERVICE\ProtoFlix:(OI)(CI)M"`,
		`D:\`:                 `icacls "D:\." /grant "NT SERVICE\ProtoFlix:(OI)(CI)M"`,
		`D:\L'été à 100 $(x)`: `icacls 'D:\L''été à 100 $(x)' /grant 'NT SERVICE\ProtoFlix:(OI)(CI)M'`,
		`D:\100 %TEMP%`:       `icacls 'D:\100 %TEMP%' /grant 'NT SERVICE\ProtoFlix:(OI)(CI)M'`,
		"D:\\a\" & calc":      "",
	} {
		if got := icaclsFix(root, account, false); got != want {
			t.Errorf("%s:\n got %s\nwant %s", root, got, want)
		}
	}
	if s := icaclsFix(`\\nas\films`, account, true); s != "" {
		t.Errorf("a share's rights are set on the NAS: %s", s)
	}
}

func TestAFolderOfAnotherAccountIsSaid(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the rights of a folder do not stop this account")
	}
	dir := t.TempDir()
	if w := writeCheck(dir, fsinfo.Local); w.Problem != "" {
		t.Fatalf("open folder: %+v", w)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if w := writeCheck(dir, fsinfo.Local); w.Problem != WriteDenied || w.Account == "" {
		t.Fatalf("closed folder: %+v", w)
	}
}
