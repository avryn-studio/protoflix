//go:build !linux

package guardian

import (
	"io/fs"
	"os"
)

// On other systems (Windows, the development machine) the guardian reads at
// normal priority, with its rate cap only.
func lowerPriority() {}

func dropCache(*os.File, int64, int64) {}

// ctimeOf: no inode change time here, so a content change without a new
// size or date is always taken for a corruption.
func ctimeOf(fs.FileInfo) int64 { return 0 }
