//go:build !linux

package ffmpeg

import "os"

// dropCache: elsewhere the pages are left to the system.
func dropCache(*os.File, int64, int64) {}
