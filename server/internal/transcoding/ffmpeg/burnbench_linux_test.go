package ffmpeg

import (
	"syscall"
	"time"
)

// childCPU: the processor time of the finished child processes.
func childCPU() time.Duration {
	var r syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_CHILDREN, &r)
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}
