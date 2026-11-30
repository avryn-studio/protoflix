package downloads

import (
	"os"

	"golang.org/x/sys/unix"
)

// writeBack starts the chunk at off on its way to the disk, then waits for
// the one before (prev, sent a chunk ago) and drops it from the cache. It
// returns the chunk now in flight. Best effort: a refusal only leaves the
// pages to the kernel, as before.
func writeBack(f *os.File, off, n, prev int64) int64 {
	fd := int(f.Fd())
	_ = unix.SyncFileRange(fd, off, n, unix.SYNC_FILE_RANGE_WRITE)
	if prev >= 0 {
		_ = unix.SyncFileRange(fd, prev, n, unix.SYNC_FILE_RANGE_WAIT_BEFORE|unix.SYNC_FILE_RANGE_WRITE|unix.SYNC_FILE_RANGE_WAIT_AFTER)
		_ = unix.Fadvise(fd, prev, n, unix.FADV_DONTNEED)
	}
	return off
}
