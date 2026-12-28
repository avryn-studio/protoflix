package mediaexec

import (
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

// engineLimits bound an engine's memory to half of the machine's, as under
// Linux (limits_linux.go), through its job. Not with a card of Nvidia, whose
// driver takes large areas of its own. Windows cannot bound the size of a file.
func engineLimits(_ string, cuda bool) []string {
	m := memoryStatus{length: uint32(unsafe.Sizeof(memoryStatus{}))}
	if r, _, _ := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&m))); cuda || r == 0 {
		return nil
	}
	return []string{"--mem", strconv.FormatUint(max(m.total>>20/2, 1024), 10)}
}

var globalMemoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// memoryStatus is MEMORYSTATUSEX.
type memoryStatus struct {
	length, load                                                                 uint32
	total, free, totalPage, freePage, totalVirtual, freeVirtual, extendedVirtual uint64
}
