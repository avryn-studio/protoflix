//go:build windows

package system

import "golang.org/x/sys/windows"

// disk returns the free and total bytes of the disk holding path.
func disk(path string) (free, total int64, ok bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, false
	}
	var avail, tot, all uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &tot, &all); err != nil {
		return 0, 0, false
	}
	return int64(avail), int64(tot), true
}
