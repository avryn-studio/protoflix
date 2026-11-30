package ffmpeg

import (
	"os"

	"golang.org/x/sys/unix"
)

// dropCache tells the kernel these pages of f will not be read again here.
func dropCache(f *os.File, off, n int64) {
	_ = unix.Fadvise(int(f.Fd()), off, n, unix.FADV_DONTNEED)
}
