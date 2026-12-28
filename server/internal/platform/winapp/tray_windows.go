//go:build windows

package winapp

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// The icon beside the clock (cmd/protoflix-tray), and what it and the setup
// program say to one another.

// TrayClass names the window of the icon.
const TrayClass = "ProtoFlixTray"

// What the setup program is asked, as its argument.
const (
	SetupFolders = "folders"
	SetupStart   = "start"
	SetupStop    = "stop"
	SetupRestart = "restart"
)

// TrayOpen has the icon's program start the server if need be, then open its page:
// what the shortcuts of the desktop and of the Start menu do.
const TrayOpen = "open"

// State is what a service is doing.
type State int

const (
	StateAbsent State = iota
	StateStopped
	StateStarting
	StateRunning
	StateStopping
)

// ServiceState asks Windows, which tells anyone signed in.
func ServiceState(name string) State {
	out := StateStopped
	err := withService(name, windows.SERVICE_QUERY_STATUS, func(s *mgr.Service) error {
		st, err := s.Query()
		if err != nil {
			return err
		}
		switch st.State {
		case svc.Running:
			out = StateRunning
		case svc.StartPending, svc.ContinuePending:
			out = StateStarting
		case svc.StopPending, svc.PausePending:
			out = StateStopping
		}
		return nil
	})
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) || errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return StateAbsent
	}
	return out
}

// PageAddress is the page of the server on this PC, for an account that cannot
// read its settings (WriteAddress).
func PageAddress(programs string) string {
	const usual = "http://localhost:" + DefaultPort + "/"
	b, err := os.ReadFile(filepath.Join(programs, addressFile))
	if err != nil {
		return usual
	}
	return pageIn(string(b), usual)
}

func pageIn(text, usual string) string {
	for _, line := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "URL="); ok {
			if u, err := url.Parse(v); err == nil && u.Scheme == "http" && u.Hostname() == "localhost" {
				return v
			}
		}
	}
	return usual
}

const runKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`

// AnnounceTray has every session start the icon. Each person can refuse it in
// Windows' own list of programs started at sign-in.
func AnnounceTray(l Layout) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("ProtoFlix", windows.ComposeCommandLine([]string{filepath.Join(l.Programs, Tray)}))
}

// UnannounceTray undoes AnnounceTray.
func UnannounceTray() error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue("ProtoFlix"); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	findWindow  = user32.NewProc("FindWindowW")
	postMessage = user32.NewProc("PostMessageW")
	shellWindow = user32.NewProc("GetShellWindow")
)

// CloseWindow closes the window of this class in this session, and says whether
// it is gone. One of another session is out of reach: the icon there sees by
// itself that it was replaced or removed.
func CloseWindow(class string, within time.Duration) bool {
	name, err := windows.UTF16PtrFromString(class)
	if err != nil {
		return false
	}
	for end := time.Now().Add(within); ; time.Sleep(50 * time.Millisecond) {
		h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(name)), 0)
		if h == 0 {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		const wmClose = 0x0010
		_, _, _ = postMessage.Call(h, wmClose, 0, 0)
	}
}

// French says whether Windows speaks French here. Everybody else reads English.
var French = sync.OnceValue(func() bool {
	langs, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	return err == nil && len(langs) > 0 && strings.HasPrefix(strings.ToLower(langs[0]), "fr")
})
