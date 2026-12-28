//go:build windows

// Command protoflix-setup installs ProtoFlix as a server on Windows, and removes
// it (ADR 0075). What is given out is this program followed by the archive of a
// version (protoflix-release windows-setup); alone, it only uninstalls.
//
//	protoflix-<version>-windows-amd64-setup.exe [/quiet]
//	uninstall.exe uninstall [/quiet] [/purge]
//	uninstall.exe folders
//	uninstall.exe start | stop | restart
//
// It is a window (window_windows.go, pages_windows.go); "folders" is the page of
// the folders and NAS, from the Start menu. /quiet has none and asks nothing, for an administrator's script; it ends with 0, 1 when it
// failed, 2 when it was refused. /purge erases the data too.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/winapp"
)

// Exit codes.
const (
	exitOK      = 0
	exitError   = 1
	exitRefused = 2
)

// refused is an error that changed nothing.
type refused struct{ msg string }

func (r refused) Error() string { return r.msg }

type options struct {
	uninstall, folders, quiet, purge bool
	service                          string // start, stop or restart the server, without a window
}

func parse(args []string) (options, error) {
	var o options
	for _, a := range args {
		switch strings.ToLower(a) {
		case "install":
		case "uninstall":
			o.uninstall = true
		case winapp.SetupFolders:
			o.folders = true
		case winapp.SetupStart, winapp.SetupStop, winapp.SetupRestart:
			o.service = strings.ToLower(a)
		case "/quiet", "-quiet", "--quiet", "/q":
			o.quiet = true
		case "/purge", "-purge", "--purge":
			o.purge = true
		default:
			return o, refused{fmt.Sprintf(tr("option inconnue : %s", "unknown option: %s"), a)}
		}
	}
	if o.purge && !o.uninstall {
		return o, refused{tr("/purge ne va qu'avec uninstall", "/purge goes with uninstall only")}
	}
	return o, nil
}

func main() {
	o, err := parse(os.Args[1:])
	if o.quiet || err != nil {
		console()
	}
	if err == nil && !windows.GetCurrentProcessToken().IsElevated() {
		if !o.quiet {
			os.Exit(elevate())
		}
		err = refused{tr("À lancer dans un PowerShell ouvert en administrateur.", "Run this in an administrator's PowerShell.")}
	}
	if err == nil {
		err = here(o.service == "")
	}
	if o.service != "" {
		os.Exit(command(o, err))
	}
	if o.quiet || err != nil && len(os.Args) > 1 && !o.uninstall && !o.folders {
		if err == nil {
			err = quiet(context.Background(), o)
		}
		os.Exit(end(err))
	}
	l, lerr := winapp.Installed()
	if err == nil {
		err = lerr
	}
	var first func(*pages)
	if err != nil {
		first = func(p *pages) { p.fail(err) }
	}
	code, err := start(machine{l}, o, first)
	if err != nil {
		os.Exit(end(err))
	}
	os.Exit(code)
}

// console writes to the terminal this program was started from: a program with a
// window has none of its own.
func console() {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 {
		if t, err := windows.GetFileType(h); err == nil && t != windows.FILE_TYPE_UNKNOWN {
			return // sent to a file or a pipe
		}
	}
	const parent = ^uintptr(0)
	if ok, _, _ := attachConsole.Call(parent); ok == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
}

func end(err error) int {
	if err == nil {
		return exitOK
	}
	fmt.Fprintln(os.Stderr, "\n"+err.Error())
	var r refused
	if errors.As(err, &r) {
		return exitRefused
	}
	return exitError
}

// here says whether this PC and this moment suit.
func here(replace bool) error {
	if v := windows.RtlGetVersion(); v.BuildNumber < oldestBuild {
		return refused{tr("ProtoFlix demande Windows 10 version 1809 ou plus récent.", "ProtoFlix needs Windows 10 version 1809 or later.")}
	}
	return alone(replace)
}

// quiet does it all without a window, and says each step.
func quiet(ctx context.Context, o options) error {
	l, err := winapp.Installed()
	if err != nil {
		return err
	}
	m := machine{l}
	if o.uninstall {
		if err := m.uninstall(o.purge, func(int) {}); err != nil {
			return err
		}
		fmt.Println(tr("ProtoFlix est désinstallé.", "ProtoFlix is uninstalled."))
		return nil
	}
	p, err := m.look()
	if err != nil {
		return err
	}
	fmt.Printf("ProtoFlix %s\n", p.version)
	out, err := m.install(p, func(step int) {
		fmt.Println("- " + []string{tr("Dossiers et droits", "Folders and rights"), tr("Fichiers", "Files"), tr("Démarrage", "Starting"), tr("Pare-feu et raccourcis", "Firewall and shortcuts")}[step])
	})
	if err != nil {
		return err
	}
	fmt.Println(tr("ProtoFlix est en marche : ", "ProtoFlix is running: ") + m.address())
	if out.code != "" {
		fmt.Println(tr("Code pour créer le premier compte : ", "Code to create the first account: ") + out.code)
	}
	if out.firewall != nil {
		fmt.Println(tr("Pare-feu non ouvert : ", "Firewall not opened: ") + out.firewall.Error())
	} else if out.publicHere {
		fmt.Println(tr("Le réseau de ce PC est « public » : les autres appareils ne verront pas ProtoFlix.", "This PC's network is \"public\": other devices will not see ProtoFlix."))
	}
	return nil
}

// oldestBuild: 1809, the first with all that isolates the engines.
const oldestBuild = 17763

// elevate starts this program again with the rights of an administrator, which
// Windows asks for. Refused, nothing was changed and there is nothing to say.
func elevate() int {
	exe, err := os.Executable()
	if err != nil {
		return end(err)
	}
	err = windows.ShellExecute(0, utf16("runas"), utf16(exe), utf16(windows.ComposeCommandLine(os.Args[1:])), nil, windows.SW_SHOWNORMAL)
	if err != nil {
		return exitRefused
	}
	return exitOK
}

// lockName is held by the setup at work.
var lockName = `Global\ProtoFlixSetup`

// alone refuses a second setup at the same time. A window left open with nothing
// under way gives its place, when replace is set: it refuses to close otherwise.
func alone(replace bool) error {
	for closed := false; ; closed = true {
		// Kept until this program ends.
		h, err := windows.CreateMutex(nil, false, utf16(lockName))
		if err == nil {
			return nil
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		if closed || !replace || !winapp.CloseWindow(windowClass, 3*time.Second) {
			return refused{tr("Une autre fenêtre de ProtoFlix est en plein travail. Attendez qu'elle ait fini, puis recommencez.",
				"Another ProtoFlix window is at work. Wait until it is done, then start again.")}
		}
		time.Sleep(500 * time.Millisecond) // its window goes just before it does
	}
}

// command starts or stops the server for the icon beside the clock, which shows
// what comes of it. Only a failure has something to say.
func command(o options, err error) int {
	if err == nil {
		l, lerr := winapp.Installed()
		if err = lerr; err == nil {
			err = machine{l}.control(o.service)
		}
	}
	if err != nil && !o.quiet {
		_, _ = windows.MessageBox(0, utf16(err.Error()), utf16("ProtoFlix"), windows.MB_ICONWARNING|windows.MB_SETFOREGROUND)
	}
	return end(err)
}

// french is a variable for the tests.
var french = winapp.French()

func tr(fr, en string) string {
	if french {
		return fr
	}
	return en
}
