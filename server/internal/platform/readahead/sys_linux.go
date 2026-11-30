//go:build linux

package readahead

import (
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

// dup gives a descriptor of the same open file: same position, own lifetime.
func dup(f *os.File) (*os.File, error) {
	rc, err := f.SyscallConn()
	if err != nil {
		return nil, err
	}
	nfd, derr := -1, error(nil)
	if err := rc.Control(func(fd uintptr) { nfd, derr = unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, 0) }); err != nil {
		return nil, err
	}
	if derr != nil {
		return nil, derr
	}
	return os.NewFile(uintptr(nfd), f.Name()), nil
}

// device is the filesystem's device: one worker per device.
func device(st os.FileInfo) uint64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(s.Dev)
	}
	return 0
}

// lowerPriority puts the calling worker's thread, for good, at the lowest
// disk priority of the best-effort class: the real reads go first. The thread
// ends with the worker.
func lowerPriority() {
	runtime.LockOSThread()
	const whoProcess, classBestEffort, lowest = 1, 2, 7
	_, _, _ = unix.Syscall(unix.SYS_IOPRIO_SET, whoProcess, 0, classBestEffort<<13|lowest)
}
