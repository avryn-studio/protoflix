//go:build windows

package appbox

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// onServiceDesktop moves this process to an invisible desktop of its own, open
// to its account only, as Windows makes for a service.
func onServiceDesktop() error {
	runtime.LockOSThread()
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + me.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	const all = 0x10000000 // GENERIC_ALL
	st, _, err := user32.NewProc("CreateWindowStationW").Call(0, 0, all, uintptr(unsafe.Pointer(&sa)))
	if st == 0 {
		return fmt.Errorf("window station: %w", err)
	}
	if r, _, err := user32.NewProc("SetProcessWindowStation").Call(st); r == 0 {
		return fmt.Errorf("join it: %w", err)
	}
	name, _ := windows.UTF16PtrFromString("default")
	d, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, all, uintptr(unsafe.Pointer(&sa)))
	if d == 0 {
		return fmt.Errorf("desktop: %w", err)
	}
	if r, _, err := user32.NewProc("SetThreadDesktop").Call(d); r == 0 {
		return fmt.Errorf("join the desktop: %w", err)
	}
	return nil
}

// fromService is the server run as a service: it starts a program that uses
// user32.dll in a container, with and without the desktop opened to it. Joining
// a desktop once started is not enough, programs started later would not follow:
// a first process makes it, a second is started there.
func fromService(step string) {
	check := func(err error) {
		if err != nil {
			fmt.Println("service:", err)
			os.Exit(1)
		}
	}
	self, err := os.Executable()
	check(err)
	if step == "make" {
		check(onServiceDesktop())
		station, _, _ := procGetStation.Call()
		desktop, err := windows.UTF16PtrFromString(objectName(windows.Handle(station)) + `\default`)
		check(err)
		line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{self, "from-service", "run"}))
		check(err)
		out := windows.Handle(os.Stdout.Fd())
		check(windows.SetHandleInformation(out, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT))
		si := windows.StartupInfo{Desktop: desktop, Flags: windows.STARTF_USESTDHANDLES, StdOutput: out, StdErr: out}
		si.Cb = uint32(unsafe.Sizeof(si))
		var pi windows.ProcessInformation
		check(windows.CreateProcess(nil, line, nil, nil, true, windows.DETACHED_PROCESS, nil, nil, &si, &pi))
		_, err = windows.WaitForSingleObject(pi.Process, 60_000)
		check(err)
		return
	}
	station, _, err := procGetStation.Call()
	if station == 0 {
		check(err)
	}
	fmt.Println("station", objectName(windows.Handle(station)))
	run := func(strict bool) {
		p, err := Start(Spec{Name: testBox, Strict: strict, Program: self, Args: []string{"in-box", "window"},
			Env: []string{"SystemRoot=" + os.Getenv("SystemRoot")}, Stdout: windows.Handle(os.Stdout.Fd())})
		check(err)
		code, err := p.Wait(0)
		check(err)
		fmt.Printf("strict %v exit 0x%x\n", strict, uint32(code))
	}
	fmt.Println("-- closed")
	run(false)
	run(true)
	fmt.Println("-- open")
	check(Register(testBox))
	run(false)
	run(true)
}

// Found by the first real installation: FFmpeg ended with 0xc0000142 there.
func TestDesktopOfAService(t *testing.T) {
	out, err := exec.Command(os.Args[0], "from-service", "make").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Logf("%s", out)
	closed, open, _ := strings.Cut(string(out), "-- open")
	if strings.Contains(closed, "user32 ready") {
		t.Error("the desktop was open already: this test no longer shows anything")
	}
	if strings.Count(open, "user32 ready") != 2 {
		t.Errorf("a program with windows does not start in its container")
	}
}
