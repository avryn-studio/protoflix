//go:build windows

package appbox

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procGetStation    = user32.NewProc("GetProcessWindowStation")
	procGetDesktop    = user32.NewProc("GetThreadDesktop")
	procGetObjectInfo = user32.NewProc("GetUserObjectInformationW")
	desktopMu         sync.Mutex
)

// What joining takes: not the clipboard, the screen nor the keyboard. Only this
// service's programs live on its desktop, and the server shows no window there.
// Reading and writing the desktop is the least user32.dll starts with; hidden
// windows and their classes are for the graphics drivers. Constants of winuser.h.
const (
	stationRights windows.ACCESS_MASK = 0x0002 | 0x0020          // WINSTA_READATTRIBUTES, WINSTA_ACCESSGLOBALATOMS
	desktopRights windows.ACCESS_MASK = 0x0001 | 0x0002 | 0x0080 // DESKTOP_READOBJECTS, _CREATEWINDOW, _WRITEOBJECTS

	uoiName = 2
)

// openDesktop lets a container join the invisible desktop of a service.
//
// A program that uses user32.dll (FFmpeg does, through its libraries) joins its
// parent's desktop at its start, and ends with 0xc0000142 when it may not. The
// desktop of the person at the screen is open to every container; the one
// Windows makes for a service is open to the service's account only.
func openDesktop(sid *windows.SID) error {
	desktopMu.Lock()
	defer desktopMu.Unlock()
	station, _, err := procGetStation.Call()
	if station == 0 {
		return fmt.Errorf("this process has no window station: %w", err)
	}
	if strings.EqualFold(objectName(windows.Handle(station)), "WinSta0") {
		return nil
	}
	desktop, _, err := procGetDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	if desktop == 0 {
		return fmt.Errorf("this process has no desktop: %w", err)
	}
	for _, o := range []struct {
		h      windows.Handle
		rights windows.ACCESS_MASK
	}{{windows.Handle(station), stationRights}, {windows.Handle(desktop), desktopRights}} {
		if err := openWindowObject(o.h, sid, o.rights); err != nil {
			return fmt.Errorf("open the service's desktop to a container: %w", err)
		}
	}
	return nil
}

func openWindowObject(h windows.Handle, sid *windows.SID, rights windows.ACCESS_MASK) error {
	sd, err := windows.GetSecurityInfo(h, windows.SE_WINDOW_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if allows(acl, sid, rights) {
		return nil
	}
	acl, err = windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{AccessPermissions: rights, AccessMode: windows.GRANT_ACCESS,
		Inheritance: windows.NO_INHERITANCE, Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID,
			TrusteeType: windows.TRUSTEE_IS_UNKNOWN, TrusteeValue: windows.TrusteeValueFromSID(sid)}}}, acl)
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(h, windows.SE_WINDOW_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func objectName(h windows.Handle) string {
	var buf [256]uint16
	var n uint32
	if r, _, _ := procGetObjectInfo.Call(uintptr(h), uoiName, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}
