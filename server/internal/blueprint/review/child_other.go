//go:build !linux

package review

// capMemory has no cap to set here: the collector's limit alone holds.
func capMemory(uint64) {}
