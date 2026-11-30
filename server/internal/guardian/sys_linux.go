//go:build linux

package guardian

import (
	"io/fs"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// ioprio_set arguments (include/uapi/linux/ioprio.h).
const (
	ioprioWhoProcess = 1
	ioprioClassIdle  = 3
	ioprioClassShift = 13
)

// lowerPriority puts the calling thread in the idle I/O class and at nice
// 19: on Linux both apply to a thread (who 0 = the caller). Best effort.
func lowerPriority() {
	_, _, _ = unix.Syscall(unix.SYS_IOPRIO_SET, ioprioWhoProcess, 0, ioprioClassIdle<<ioprioClassShift)
	_ = unix.Setpriority(unix.PRIO_PROCESS, 0, 19)
}

// dropCache tells the kernel these pages will not be read again, so the
// guardian does not push out what someone is watching.
func dropCache(f *os.File, off, n int64) {
	_ = unix.Fadvise(int(f.Fd()), off, n, unix.FADV_DONTNEED)
}

// ctimeOf returns the inode change time in nanoseconds.
func ctimeOf(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctim.Sec*1e9 + st.Ctim.Nsec
	}
	return 0
}
