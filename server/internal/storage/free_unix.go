//go:build !windows

package storage

import "syscall"

// FreeBytes returns the space an unprivileged process can use on the disk
// holding path; false when unknown (a missing folder, for instance).
func FreeBytes(path string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}
