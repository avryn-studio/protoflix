package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The calls of Windows the window needs, and that x/sys does not have.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")

	registerClass    = user32.NewProc("RegisterClassExW")
	createWindow     = user32.NewProc("CreateWindowExW")
	defWindowProc    = user32.NewProc("DefWindowProcW")
	destroyWindow    = user32.NewProc("DestroyWindow")
	showWindow       = user32.NewProc("ShowWindow")
	setForeground    = user32.NewProc("SetForegroundWindow")
	getMessage       = user32.NewProc("GetMessageW")
	isDialogMessage  = user32.NewProc("IsDialogMessageW")
	translateMessage = user32.NewProc("TranslateMessage")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	postMessage      = user32.NewProc("PostMessageW")
	sendMessage      = user32.NewProc("SendMessageW")
	postQuit         = user32.NewProc("PostQuitMessage")
	beginPaint       = user32.NewProc("BeginPaint")
	endPaint         = user32.NewProc("EndPaint")
	invalidateRect   = user32.NewProc("InvalidateRect")
	redrawWindow     = user32.NewProc("RedrawWindow")
	isVisible        = user32.NewProc("IsWindowVisible")
	setTimer         = user32.NewProc("SetTimer")
	killTimer        = user32.NewProc("KillTimer")
	setWindowPos     = user32.NewProc("SetWindowPos")
	adjustRect       = user32.NewProc("AdjustWindowRectExForDpi")
	getDpi           = user32.NewProc("GetDpiForWindow")
	getSystemDpi     = user32.NewProc("GetDpiForSystem")
	setDpiAwareness  = user32.NewProc("SetProcessDpiAwarenessContext")
	loadCursor       = user32.NewProc("LoadCursorW")
	loadImage        = user32.NewProc("LoadImageW")
	setFocus         = user32.NewProc("SetFocus")
	getFocus         = user32.NewProc("GetFocus")
	setText          = user32.NewProc("SetWindowTextW")
	getText          = user32.NewProc("GetWindowTextW")
	getTextLength    = user32.NewProc("GetWindowTextLengthW")
	systemParameters = user32.NewProc("SystemParametersInfoW")
	openClipboard    = user32.NewProc("OpenClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	setClipboard     = user32.NewProc("SetClipboardData")
	closeClipboard   = user32.NewProc("CloseClipboard")
	createDC         = gdi32.NewProc("CreateCompatibleDC")
	deleteDC         = gdi32.NewProc("DeleteDC")
	createDIB        = gdi32.NewProc("CreateDIBSection")
	selectObject     = gdi32.NewProc("SelectObject")
	deleteObject     = gdi32.NewProc("DeleteObject")
	bitBlt           = gdi32.NewProc("BitBlt")
	createFont       = gdi32.NewProc("CreateFontW")
	addFont          = gdi32.NewProc("AddFontMemResourceEx")
	textOut          = gdi32.NewProc("TextOutW")
	textExtent       = gdi32.NewProc("GetTextExtentPoint32W")
	setTextColor     = gdi32.NewProc("SetTextColor")
	setBkColor       = gdi32.NewProc("SetBkColor")
	setBkMode        = gdi32.NewProc("SetBkMode")
	setExtra         = gdi32.NewProc("SetTextCharacterExtra")
	createBrush      = gdi32.NewProc("CreateSolidBrush")
	gdiFlush         = gdi32.NewProc("GdiFlush")
	setAttribute     = dwmapi.NewProc("DwmSetWindowAttribute")
	getModule        = kernel32.NewProc("GetModuleHandleW")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	attachConsole    = kernel32.NewProc("AttachConsole")
	initControls     = comctl32.NewProc("InitCommonControlsEx")
	coCreate         = ole32.NewProc("CoCreateInstance")
)

const (
	wmDestroy        = 0x0002
	wmActivate       = 0x0006
	wmSetRedraw      = 0x000B
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmQueryEnd       = 0x0011
	wmEraseBkgnd     = 0x0014
	wmSetFont        = 0x0030
	wmDrawItem       = 0x002B
	wmNotify         = 0x004E
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmMouseWheel     = 0x020A
	wmCtlColorEdit   = 0x0133
	wmCtlColorStatic = 0x0138
	wmDpiChanged     = 0x02E0
	wmPrintClient    = 0x0318
	wmUser           = 0x0400
	dmGetDefID       = wmUser
	wmCall           = 0x8000 // WM_APP: run what do() left

	wsChild       = 0x40000000
	wsVisible     = 0x10000000
	wsTabStop     = 0x00010000
	wsGroup       = 0x00020000
	wsClipChild   = 0x02000000
	wsFrame       = 0x00C00000 | 0x00080000 | 0x00020000 // caption, system menu, minimise
	bsRadio       = 0x0009
	bsCheck       = 0x0003
	bmGetCheck    = 0x00F0
	bmSetCheck    = 0x00F1
	bnClicked     = 0
	enSetFocus    = 0x0100
	enKillFocus   = 0x0200
	esPassword    = 0x0020
	esAutoHScroll = 0x0080
	emSetCue      = 0x1501
	emLimitText   = 0x00C5
	ssOwnerDraw   = 0x000D
	ssNoPrefix    = 0x0080

	nmCustomDraw    = ^uint32(11) // -12
	drawPrepaint    = 1
	drawSkipDefault = 4
	stateSelected   = 0x0001
	stateDisabled   = 0x0004
	stateHot        = 0x0040
)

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

type paintStruct struct {
	hdc     windows.Handle
	erase   int32
	rect    windows.Rect
	restore int32
	update  int32
	_       [32]byte
}

type drawItem struct {
	kind, id, item, action, state uint32
	hwnd                          windows.HWND
	hdc                           windows.Handle
	rect                          windows.Rect
	data                          uintptr
}

type customDraw struct {
	from  windows.HWND
	id    uintptr
	code  uint32
	_     uint32 // the header is a structure of its own
	stage uint32
	hdc   windows.Handle
	rect  windows.Rect
	item  uintptr
	state uint32
	data  uintptr
}

type bitmapInfo struct {
	size         uint32
	w, h         int32
	planes, bits uint16
	compression  uint32
	image        uint32
	xppm, yppm   int32
	used, prized uint32
	colors       [1]uint32
}

// send sends a message to a window. What its arguments point to stays in place.
//
//go:uintptrescapes
func send(h windows.HWND, msg uint32, w, l uintptr) uintptr {
	r, _, _ := sendMessage.Call(uintptr(h), uintptr(msg), w, l)
	return r
}

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil { // a NUL inside: nothing of ours has one
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

func colorRef(r, g, b uint8) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

// clipboard is a variable so that tests leave the real one alone.
var clipboard = copyText

// copyText puts a text on the clipboard.
func copyText(h windows.HWND, s string) bool {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return false
	}
	if ok, _, _ := openClipboard.Call(uintptr(h)); ok == 0 {
		return false
	}
	defer closeClipboard.Call()
	_, _, _ = emptyClipboard.Call()
	const movable, unicode = 2, 13
	mem, _, _ := globalAlloc.Call(movable, uintptr(len(u)*2))
	if mem == 0 {
		return false
	}
	p, _, _ := globalLock.Call(mem)
	copy(unsafe.Slice((*uint16)(pointer(p)), len(u)), u)
	_, _, _ = globalUnlock.Call(mem)
	done, _, _ := setClipboard.Call(unicode, mem) // Windows' from now on
	return done != 0
}

// pointer is an address given by Windows, outside Go's memory.
func pointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// method calls the n-th function of a COM object.
//
//go:uintptrescapes
func method(object unsafe.Pointer, n int, args ...uintptr) uintptr {
	table := *(*unsafe.Pointer)(object)
	f := *(*uintptr)(unsafe.Add(table, uintptr(n)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(f, append([]uintptr{uintptr(object)}, args...)...)
	return r
}

var (
	classFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iFileOpenDialog     = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
)

// pickFolder is Windows' own window to choose a folder, "" when none is chosen.
func pickFolder(owner windows.HWND, title, button string) string {
	const (
		inProcess                                   = 1
		release, show, setOptions, getOptions       = 2, 3, 9, 10
		setTitle, setOkLabel, getResult, itemPath   = 17, 18, 20, 5
		pickFolders, fileSystem, noAdd, fileSysPath = 0x20, 0x40, 0x2000000, 0x80058000
	)
	var d unsafe.Pointer
	if hr, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&classFileOpenDialog)), 0, inProcess, uintptr(unsafe.Pointer(&iFileOpenDialog)), uintptr(unsafe.Pointer(&d))); hr != 0 {
		return ""
	}
	defer method(d, release)
	var options uint32
	method(d, getOptions, uintptr(unsafe.Pointer(&options)))
	method(d, setOptions, uintptr(options|pickFolders|fileSystem|noAdd))
	method(d, setTitle, uintptr(unsafe.Pointer(utf16(title))))
	method(d, setOkLabel, uintptr(unsafe.Pointer(utf16(button))))
	if method(d, show, uintptr(owner)) != 0 {
		return ""
	}
	var item unsafe.Pointer
	if method(d, getResult, uintptr(unsafe.Pointer(&item))) != 0 {
		return ""
	}
	defer method(item, release)
	var name *uint16
	if method(item, itemPath, fileSysPath, uintptr(unsafe.Pointer(&name))) != 0 {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name)
}
