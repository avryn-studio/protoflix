package main

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/brandart"
	"protoflix/server/internal/platform/winapp"
)

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	registerClass   = user32.NewProc("RegisterClassExW")
	createWindow    = user32.NewProc("CreateWindowExW")
	defWindowProc   = user32.NewProc("DefWindowProcW")
	destroyWindow   = user32.NewProc("DestroyWindow")
	getMessage      = user32.NewProc("GetMessageW")
	dispatchMessage = user32.NewProc("DispatchMessageW")
	postMessage     = user32.NewProc("PostMessageW")
	postQuit        = user32.NewProc("PostQuitMessage")
	setTimer        = user32.NewProc("SetTimer")
	setForeground   = user32.NewProc("SetForegroundWindow")
	registerMessage = user32.NewProc("RegisterWindowMessageW")
	createMenu      = user32.NewProc("CreatePopupMenu")
	appendMenu      = user32.NewProc("AppendMenuW")
	destroyMenu     = user32.NewProc("DestroyMenu")
	setDefaultItem  = user32.NewProc("SetMenuDefaultItem")
	trackMenu       = user32.NewProc("TrackPopupMenuEx")
	createIcon      = user32.NewProc("CreateIconFromResourceEx")
	destroyIcon     = user32.NewProc("DestroyIcon")
	metricsForDpi   = user32.NewProc("GetSystemMetricsForDpi")
	getDpi          = user32.NewProc("GetDpiForWindow")
	notifyIcon      = shell32.NewProc("Shell_NotifyIconW")
)

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmDpiChanged  = 0x02E0
	wmDisplay     = 0x007E
	wmTimer       = 0x0113
	wmContextMenu = 0x007B
	wmIcon        = 0x8001 // WM_APP + 1: what the icon says
	ninSelect     = 0x0400
	ninKeySelect  = 0x0401

	every = 3000 // ms between two looks at the service
)

// iconData is NOTIFYICONDATAW.
type iconData struct {
	size             uint32
	hwnd             windows.HWND
	id, flags, call  uint32
	icon             windows.Handle
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	version          uint32
	infoTitle        [64]uint16
	infoFlags        uint32
	guid             windows.GUID
	balloon          windows.Handle
}

type wndClass struct {
	size, style         uint32
	proc                uintptr
	clsExtra, wndExtra  int32
	instance            windows.Handle
	icon, cursor, brush windows.Handle
	menu, name          *uint16
	iconSmall           windows.Handle
}

type message struct {
	hwnd    windows.HWND
	message uint32
	w, l    uintptr
	time    uint32
	x, y    int32
	_       uint32
}

type tray struct {
	h        host
	replaced func() bool
	again    bool // leaves its place to the program that replaced it

	hwnd    windows.HWND
	data    iconData
	icons   [2]windows.Handle // the server runs, or not
	size    int
	now     winapp.State
	shown   bool
	missing int
	remade  uint32 // the message of a new taskbar
	busy    atomic.Bool
	leaving time.Time // asked to quit: goes once the server is stopped, unless that takes past this
}

// theTray is the only one: Windows calls back without saying which.
var theTray *tray

func (t *tray) run() error {
	runtime.LockOSThread()
	theTray = t
	darkMenus()
	r, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))
	t.remade = uint32(r)
	class := utf16(winapp.TrayClass)
	wc := wndClass{proc: windows.NewCallback(windowProc), name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && err != windows.ERROR_CLASS_ALREADY_EXISTS { // the tests make several
		return err
	}
	// A window never shown, and not one "for messages only": those are not told of
	// a new taskbar.
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(utf16("ProtoFlix"))), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if h == 0 {
		return err
	}
	t.hwnd = windows.HWND(h)
	t.data = iconData{hwnd: t.hwnd, id: 1, call: wmIcon}
	t.data.size = uint32(unsafe.Sizeof(t.data))
	t.draw()
	t.now = t.h.state()
	t.show()
	_, _, _ = setTimer.Call(h, 1, every, 0)
	var m message
	for {
		if r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return nil
		}
		_, _, _ = dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// draw makes both icons, at the size of this screen.
func (t *tray) draw() bool {
	const smallIcon = 49 // SM_CXSMICON
	dpi, _, _ := getDpi.Call(uintptr(t.hwnd))
	n, _, _ := metricsForDpi.Call(smallIcon, dpi)
	if n == 0 {
		n = 16
	}
	if int(n) == t.size {
		return false
	}
	t.size = int(n)
	for i, b := range drawings(t.size) {
		if t.icons[i] != 0 {
			_, _, _ = destroyIcon.Call(uintptr(t.icons[i]))
		}
		r, _, _ := createIcon.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, n, n, 0)
		t.icons[i] = windows.Handle(r)
	}
	return true
}

// drawings are the two icons for a size, as PNG: the mark in its red, and in a
// grey seen on a dark taskbar as on a light one.
func drawings(size int) [2][]byte {
	return [2][]byte{brandart.IconImage(size, brandart.Accent), brandart.IconImage(size, brandart.Hex(0x8a8a91))}
}

func (t *tray) tip() string {
	switch t.now {
	case winapp.StateRunning:
		return tr("ProtoFlix est en marche", "ProtoFlix is running")
	case winapp.StateStarting:
		return tr("ProtoFlix démarre…", "ProtoFlix is starting…")
	case winapp.StateStopping:
		return tr("ProtoFlix s'arrête…", "ProtoFlix is stopping…")
	}
	return tr("ProtoFlix est arrêté", "ProtoFlix is stopped")
}

// show puts the icon there, or says what changed.
func (t *tray) show() {
	const add, modify, setVersion = 0, 1, 4
	const hasMessage, hasIcon, hasTip, showTip = 1, 2, 4, 0x80
	t.data.flags = hasMessage | hasIcon | hasTip | showTip
	t.data.icon = t.icons[0]
	if t.now == winapp.StateStopped || t.now == winapp.StateAbsent {
		t.data.icon = t.icons[1]
	}
	clear(t.data.tip[:])
	u, _ := windows.UTF16FromString(t.tip())
	copy(t.data.tip[:len(t.data.tip)-1], u)
	if t.shown {
		if r, _, _ := notifyIcon.Call(modify, uintptr(unsafe.Pointer(&t.data))); r != 0 {
			return
		}
	}
	// Refused while the taskbar starts, at sign-in: the next look tries again.
	r, _, _ := notifyIcon.Call(add, uintptr(unsafe.Pointer(&t.data)))
	if t.shown = r != 0; t.shown {
		t.data.version = 4
		_, _, _ = notifyIcon.Call(setVersion, uintptr(unsafe.Pointer(&t.data)))
	}
}

// look follows the service, and leaves when there is nothing left to follow.
func (t *tray) look() {
	if t.replaced != nil && t.replaced() {
		t.again = true
		t.close()
		return
	}
	now := t.h.state()
	if now != winapp.StateAbsent {
		t.missing = 0
	} else if t.missing++; t.missing >= 3 { // uninstalled
		t.close()
		return
	}
	if now != t.now || !t.shown {
		t.now = now
		t.show()
	}
	if now == winapp.StateStopped && time.Now().Before(t.leaving) {
		t.close()
	}
}

// control does not hold the icon while the server stops. One order at a time.
func (t *tray) control(what string) {
	if !t.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer t.busy.Store(false)
		t.h.control(what)
	}()
}

// quit stops the server, and the icon goes once it is stopped (look). Refused by
// Windows, both stay.
func (t *tray) quit() {
	t.leaving = time.Now().Add(2 * time.Minute)
	t.control(winapp.SetupStop)
}

func (t *tray) close() { _, _, _ = postMessage.Call(uintptr(t.hwnd), wmClose, 0, 0) }

// item is a line of the menu; one without a text separates.
type item struct {
	text string
	do   func() // nil: only says
	main bool   // what a click on the icon does
}

func (t *tray) menu() []item {
	list := []item{{text: tr("Ouvrir ProtoFlix", "Open ProtoFlix"), do: t.h.open, main: true}}
	switch t.now {
	case winapp.StateRunning:
	case winapp.StateStopped, winapp.StateAbsent:
		list = []item{{text: t.tip()}, {text: tr("Démarrer le serveur", "Start the server"), do: func() { t.control(winapp.SetupStart) }, main: true}}
	default:
		list = []item{{text: t.tip()}}
	}
	list = append(list, item{text: tr("Dossiers et NAS…", "Folders and NAS…"), do: func() { t.h.setup(winapp.SetupFolders) }}, item{})
	if t.now == winapp.StateRunning {
		list = append(list,
			item{text: tr("Redémarrer le serveur", "Restart the server"), do: func() { t.control(winapp.SetupRestart) }},
			item{text: tr("Arrêter le serveur", "Stop the server"), do: func() { t.control(winapp.SetupStop) }}, item{},
			item{text: tr("Masquer l'icône (le serveur continue)", "Hide the icon (the server goes on)"), do: t.close},
			item{text: tr("Quitter ProtoFlix (arrête le serveur)", "Quit ProtoFlix (stops the server)"), do: t.quit})
		return list
	}
	leave := t.quit
	if t.now == winapp.StateStopped || t.now == winapp.StateAbsent {
		leave = t.close
	}
	return append(list, item{text: tr("Quitter ProtoFlix", "Quit ProtoFlix"), do: leave})
}

func (t *tray) popup(x, y int32) {
	m, _, _ := createMenu.Call()
	if m == 0 {
		return
	}
	defer destroyMenu.Call(m)
	list := t.menu()
	for i, it := range list {
		const grayed, separator = 0x1, 0x800
		flags := uintptr(0)
		switch {
		case it.text == "":
			flags = separator
		case it.do == nil:
			flags = grayed
		}
		_, _, _ = appendMenu.Call(m, flags, uintptr(i+1), uintptr(unsafe.Pointer(utf16(it.text))))
		if it.main {
			_, _, _ = setDefaultItem.Call(m, uintptr(i+1), 0)
		}
	}
	// In front, or the menu stays when one clicks elsewhere.
	_, _, _ = setForeground.Call(uintptr(t.hwnd))
	const returnCommand, rightButton, bottomAlign = 0x100, 0x2, 0x20
	r, _, _ := trackMenu.Call(m, returnCommand|rightButton|bottomAlign, uintptr(x), uintptr(y), uintptr(t.hwnd), 0)
	if i := int(r) - 1; i >= 0 && i < len(list) && list[i].do != nil {
		list[i].do()
	}
}

func windowProc(h windows.HWND, msg uint32, wp, lp uintptr) uintptr {
	t := theTray
	switch msg {
	case wmIcon:
		x, y := int32(int16(wp)), int32(int16(wp>>16))
		switch uint32(lp & 0xffff) {
		case wmContextMenu:
			t.popup(x, y)
		case ninSelect, ninKeySelect:
			if t.now == winapp.StateRunning {
				t.h.open()
			} else {
				t.popup(x, y)
			}
		}
		return 0
	case wmTimer:
		t.look()
		return 0
	case wmDpiChanged, wmDisplay:
		if t.draw() {
			t.show()
		}
		return 0
	case wmClose:
		_, _, _ = destroyWindow.Call(uintptr(h))
		return 0
	case wmDestroy:
		const remove = 2
		_, _, _ = notifyIcon.Call(remove, uintptr(unsafe.Pointer(&t.data)))
		_, _, _ = postQuit.Call(0)
		return 0
	}
	if t.remade != 0 && msg == t.remade { // the taskbar started again
		t.shown = false
		t.show()
		return 0
	}
	r, _, _ := defWindowProc.Call(uintptr(h), uintptr(msg), wp, lp)
	return r
}

// darkMenus has the menu follow Windows' dark mode, as those of Windows do. The
// function has a number and no name, since Windows 10 1903; without it, or if it
// went away, the menu is light.
func darkMenus() {
	if windows.RtlGetVersion().BuildNumber < 18362 {
		return
	}
	lib, err := windows.LoadLibraryEx("uxtheme.dll", 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return
	}
	const setPreferredAppMode, allowDark = 135, 1
	if f, err := windows.GetProcAddressByOrdinal(lib, setPreferredAppMode); err == nil {
		_, _, _ = syscall.SyscallN(f, allowDark)
	}
}

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil { // a NUL inside: nothing of ours has one
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

func tr(fr, en string) string {
	if winapp.French() {
		return fr
	}
	return en
}
