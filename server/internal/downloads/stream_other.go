//go:build !linux

package downloads

import "os"

// writeBack: elsewhere the pages are left to the system.
func writeBack(_ *os.File, off, _, _ int64) int64 { return off }
