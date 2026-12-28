//go:build windows

package winapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// firewallRule names both rules: removing goes by name.
const firewallRule = "ProtoFlix"

// firewallArgs are the rules, for netsh, which is part of Windows. Tied to the
// service: the program's path changes with each version. The private profile
// only: a café's network, or a new one Windows calls public, sees nothing.
func firewallArgs(port string) [][]string {
	rule := func(protocol, port string) []string {
		return []string{"advfirewall", "firewall", "add", "rule", "name=" + firewallRule, "dir=in", "action=allow", "profile=private",
			"service=" + Service, "protocol=" + protocol, "localport=" + port}
	}
	return [][]string{rule("TCP", port), rule("UDP", "5353")} // 5353: found by the apps (mDNS)
}

func netsh(ctx context.Context, args ...string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, filepath.Join(dir, "netsh.exe"), args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("netsh: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// OpenFirewall replaces ProtoFlix's rules.
func OpenFirewall(ctx context.Context, port string) error {
	CloseFirewall(ctx)
	for _, a := range firewallArgs(port) {
		if err := netsh(ctx, a...); err != nil {
			return err
		}
	}
	return nil
}

// CloseFirewall removes ProtoFlix's rules, if any.
func CloseFirewall(ctx context.Context) {
	_ = netsh(ctx, "advfirewall", "firewall", "delete", "rule", "name="+firewallRule)
}

// addressFile, beside the programs, holds the page of the server for accounts that
// cannot read its settings.
const addressFile = "ProtoFlix.url"

// WriteAddress keeps the address of the web page (PageAddress).
func WriteAddress(l Layout, port string) error {
	if err := removeOldShortcut(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(l.Programs, addressFile), []byte("[InternetShortcut]\r\nURL=http://localhost:"+port+"/\r\nIconFile="+
		filepath.Join(l.Programs, Icon)+"\r\nIconIndex=0\r\n"), 0o644)
}

// removeOldShortcut: the first trials kept the address in the Start menu, where a
// shortcut that also starts the server now is.
func removeOldShortcut() error {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, 0)
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, addressFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

const uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\ProtoFlix`

// Announce writes ProtoFlix among the installed applications, at this version.
func Announce(l Layout, version string) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	exe := filepath.Join(l.Programs, Uninstaller)
	for name, v := range map[string]string{
		"DisplayName": "ProtoFlix", "DisplayVersion": version, "Publisher": "AVRYN", "DisplayIcon": filepath.Join(l.Programs, Icon), "InstallLocation": l.Programs,
		"UninstallString":      windows.ComposeCommandLine([]string{exe, "uninstall"}),
		"ModifyPath":           windows.ComposeCommandLine([]string{exe, "folders"}),
		"QuietUninstallString": windows.ComposeCommandLine([]string{exe, "uninstall", "/quiet"}),
		"URLInfoAbout":         "https://protoflix.club",
	} {
		if err := k.SetStringValue(name, v); err != nil {
			return err
		}
	}
	return k.SetDWordValue("NoRepair", 1) // the setup program does it
}

// Unannounce undoes Announce.
func Unannounce() error {
	err := registry.DeleteKey(registry.LOCAL_MACHINE, uninstallKey)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// commandFile runs the version in service, so that the documentation can name
// one path whatever the version.
const commandFile = "protoflix.cmd"

// WriteCommand has protoflix.cmd run this version.
func WriteCommand(l Layout, version string) error {
	// %* passes the arguments; the path is relative to the file (%~dp0), which
	// keeps its accents out of the console's code page.
	text := "@\"%~dp0" + prefix + strings.ReplaceAll(version, "%", "%%") + "\\" + Binary + "\" %*\r\n"
	tmp := filepath.Join(l.Programs, commandFile+".tmp")
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	return rename(tmp, filepath.Join(l.Programs, commandFile))
}

// CopyOver puts a copy of src at dst, moving aside a dst that runs: Windows lets
// a running program be renamed, not replaced.
func CopyOver(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && rename(tmp, dst) != nil {
		if err = setAside(dst); err == nil {
			err = rename(tmp, dst)
		}
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// CopyTools puts beside the versions the programs that keep one path whatever
// the version.
func CopyTools(l Layout, version string) error {
	for _, name := range []string{Uninstaller, Icon, Tray} {
		if err := CopyOver(filepath.Join(l.App(version), name), filepath.Join(l.Programs, name)); err != nil {
			return err
		}
	}
	return CopyOver(filepath.Join(l.App(version), Uninstaller), filepath.Join(l.Programs, Admin))
}

// setAside renames a program that runs, and has Windows remove it at its next
// start. Under its own name, a program installed again since would go.
func setAside(path string) error {
	aside := fmt.Sprintf("%s.%d.old", path, time.Now().UnixNano())
	if err := os.Rename(path, aside); err != nil {
		return err
	}
	return removeAtStart(aside)
}

func removeAtStart(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(p, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
}

// RemovePrograms removes the programs folder. The uninstaller runs from it: it
// goes at Windows' next start, with the folder if nothing came back in it.
func RemovePrograms(l Layout) error {
	entries, err := os.ReadDir(l.Programs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var left error
	for _, e := range entries {
		p := filepath.Join(l.Programs, e.Name())
		if os.RemoveAll(p) == nil {
			continue
		}
		if !strings.EqualFold(filepath.Ext(p), ".old") {
			if e.IsDir() {
				left = errors.Join(left, fmt.Errorf("%s cannot be removed: a program still uses it", p))
				continue
			}
			left = errors.Join(left, setAside(p))
		}
	}
	if os.Remove(l.Programs) != nil && left == nil {
		left = removeAtStart(l.Programs)
	}
	return left
}

// ForgetAccount removes the profile folder Windows made for the service's
// account. Windows holds it for a while after the service stopped, sometimes
// until it restarts: nothing of ProtoFlix is in it, a folder left does no harm.
func ForgetAccount() {
	sid, err := windows.UTF16PtrFromString(ServiceSID(Service))
	if err != nil {
		return
	}
	remove := windows.NewLazySystemDLL("userenv.dll").NewProc("DeleteProfileW")
	for range 10 {
		if ok, _, err := remove.Call(uintptr(unsafe.Pointer(sid)), 0, 0); ok != 0 || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}
