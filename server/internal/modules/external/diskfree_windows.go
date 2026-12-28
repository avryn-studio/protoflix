//go:build windows && amd64

package external

import "golang.org/x/sys/windows"

// diskFree gives the bytes free to this account, and the volume's size.
func diskFree(path string) (free, total uint64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	err = windows.GetDiskFreeSpaceEx(p, &free, &total, nil)
	return free, total, err
}
