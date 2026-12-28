package winapp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// me is this test's account, in place of the administrators': the rights are
// real, the folders temporary.
func me(t *testing.T) string {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Sid.String()
}

func rights(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

// Nobody but SYSTEM, the administrators and the service: not Users (BU), not
// Everyone (WD), not the authenticated ones (AU), nor Store applications (AC).
func TestFoldersAreClosedToOtherAccounts(t *testing.T) {
	sid := ServiceSID(Service)
	mine := me(t)
	top := filepath.Join(t.TempDir(), "é long")
	for name, r := range map[string]string{"data": DataRights(sid), "server": ServerRights(sid), "update": UpdateRights()} {
		// This account keeps access, or the test could not remove the folder.
		dir := top + name
		if err := makeFolder(dir, "O:"+mine+r+"(A;OICI;FA;;;"+mine+")"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "protoflix.db"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{dir, filepath.Join(dir, "protoflix.db")} {
			got := rights(t, p)
			for _, who := range []string{";WD)", ";BU)", ";AU)", ";AC)", ";IU)"} {
				if strings.Contains(got, who) {
					t.Errorf("%s: %s may enter: %s", name, who, got)
				}
			}
			if has := strings.Contains(got, sid); has != (name == "server" || (name == "data" && p == dir)) {
				t.Errorf("%s: the service among the rights: %v: %s", p, has, got)
			}
		}
		if !strings.HasPrefix(rights(t, dir), "D:P") {
			t.Errorf("%s inherits: %s", name, rights(t, dir))
		}
		// Again, over what is there: an upgrade.
		if err := makeFolder(dir, "O:"+mine+r+"(A;OICI;FA;;;"+mine+")"); err != nil {
			t.Errorf("second time: %v", err)
		}
	}
}

// Prepared by another account before the installation: refused, not adopted.
func TestAFolderOfAnotherAccountIsRefused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ProtoFlix")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	before := rights(t, dir)
	err := makeFolder(dir, ownedByAdmins+DataRights(ServiceSID(Service)))
	if err == nil || !strings.Contains(err.Error(), "another account") {
		t.Fatalf("got %v", err)
	}
	if rights(t, dir) != before {
		t.Error("its rights were changed all the same")
	}
	link := filepath.Join(t.TempDir(), "link")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, dir).CombinedOutput(); err != nil {
		t.Fatalf("junction: %v %s", err, out)
	}
	if err := makeFolder(link, "O:"+me(t)+UpdateRights()); err == nil || !strings.Contains(err.Error(), "link") {
		t.Errorf("a junction: %v", err)
	}
	if rights(t, dir) != before {
		t.Error("the rights went through the junction")
	}
}

func TestSettingsAreNotOverwritten(t *testing.T) {
	f := filepath.Join(t.TempDir(), "protoflix.env")
	sddl := "D:P(A;;FA;;;" + me(t) + ")"
	for _, text := range []string{"first", "second"} {
		if err := writeNew(f, text, sddl); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(f); string(b) != "first" {
		t.Errorf("got %q", b)
	}
}

func TestRightsAreReadByWindows(t *testing.T) {
	sid := ServiceSID(Service)
	for _, s := range []string{DataRights(sid), ServerRights(sid), EnvRights(sid), UpdateRights(), UpdaterServiceRights(sid)} {
		if _, err := windows.SecurityDescriptorFromString(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestFirewallIsPrivateOnly(t *testing.T) {
	for _, a := range firewallArgs("8097") {
		line := strings.Join(a, " ")
		if !strings.Contains(line, "profile=private") || !strings.Contains(line, "service=ProtoFlix") || !strings.Contains(line, "dir=in") {
			t.Errorf("rule: %s", line)
		}
	}
}

func TestServicesAbsent(t *testing.T) {
	const none = "ProtoFlixNoSuchService"
	if ok, err := Exists(none); ok || err != nil {
		t.Errorf("exists: %v %v", ok, err)
	}
	if err := Stop(context.Background(), none); err == nil {
		t.Error("stopped a service that is not there")
	}
	// One every Windows has: the reading works.
	if exe, err := ServiceExe("EventLog"); err != nil || !strings.HasSuffix(strings.ToLower(exe), "svchost.exe") {
		t.Errorf("EventLog runs %q, %v", exe, err)
	}
}

func TestCommandFileRunsTheVersion(t *testing.T) {
	l := layout(t)
	cmd := os.Getenv("ComSpec")
	b, err := os.ReadFile(cmd)
	if err != nil {
		t.Skip(err)
	}
	write(t, filepath.Join(l.App("1.5.0"), Binary), string(b)) // cmd.exe in the server's place
	if err := WriteCommand(l, "1.5.0"); err != nil {
		t.Fatal(err)
	}
	// As a shell does it: Go alone gives the file a line whose quotes cmd removes.
	c := exec.Command(cmd)
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /s /c ""` + filepath.Join(l.Programs, commandFile) + `" /c echo "two words""`}
	out, err := c.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "two words") {
		t.Errorf("%v: %s", err, out)
	}
}

func TestPasswordsAreSealed(t *testing.T) {
	for _, p := range []string{"mot de passe é", ""} {
		s, err := seal([]byte(p))
		if err != nil {
			t.Fatal(err)
		}
		if p != "" && strings.Contains(string(s), p) {
			t.Error("in clear")
		}
		if got, err := unseal(s); err != nil || string(got) != p {
			t.Errorf("%q, %v", got, err)
		}
	}
	if _, err := unseal([]byte("not sealed")); err == nil {
		t.Error("read what was not sealed")
	}
}

// The administrative share of this machine needs an administrator; a name that
// does not exist needs nothing: the call itself is right.
func TestConnectSaysWhy(t *testing.T) {
	err := connect(`\\127.0.0.1\protoflix-no-such-share`, "nobody", "x")
	if err == nil || errors.Is(err, windows.ERROR_INVALID_PARAMETER) || errors.Is(err, windows.ERROR_BAD_DEVICE) {
		t.Errorf("got %v", err)
	}
	t.Log(err)
}

func TestPageAddress(t *testing.T) {
	const usual = "http://localhost:8097/"
	for text, want := range map[string]string{
		"[InternetShortcut]\r\nURL=http://localhost:9000/\r\nIconIndex=0\r\n": "http://localhost:9000/",
		"":                                 usual,
		"URL=file:///C:/Windows/calc.exe":  usual, // only ever our page
		"URL=http://localhost.example.org": usual,
	} {
		if got := pageIn(text, usual); got != want {
			t.Errorf("%q: %s", text, got)
		}
	}
}

func TestServiceState(t *testing.T) {
	if s := ServiceState("ProtoFlixNoSuchService"); s != StateAbsent {
		t.Errorf("a service that is not there: %d", s)
	}
	if s := ServiceState("EventLog"); s != StateRunning {
		t.Errorf("Windows' event log: %d", s)
	}
}

// Windows understands the rights, and the person of this desktop is found.
func TestServiceRightsAreUnderstood(t *testing.T) {
	sid, err := person()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{ServerServiceRights(sid.String()), UpdaterServiceRights(ServiceSID(Service))} {
		if _, err := windows.SecurityDescriptorFromString(r); err != nil {
			t.Errorf("%s: %v", r, err)
		}
	}
	if sid.String() != me(t) {
		t.Logf("this desktop is another account's")
	}
}
