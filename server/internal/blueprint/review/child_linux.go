package review

import "golang.org/x/sys/unix"

// capMemory caps what the trial's child may write to: past it, it fails alone.
func capMemory(mib uint64) {
	v := mib << 20
	_ = unix.Setrlimit(unix.RLIMIT_DATA, &unix.Rlimit{Cur: v, Max: v})
}
