//go:build windows

package storage

import "golang.org/x/sys/windows"

// FreeBytes returns the space this process can use on the disk holding path;
// false when unknown (a missing folder, for instance).
func FreeBytes(path string) (int64, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	var avail, total, all uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &total, &all); err != nil {
		return 0, false
	}
	return int64(avail), true
}
