//go:build !linux

package readahead

import (
	"errors"
	"os"
)

// Reading ahead is for Linux, the server's platform.
func dup(*os.File) (*os.File, error) { return nil, errors.ErrUnsupported }

func device(os.FileInfo) uint64 { return 0 }

func lowerPriority() {}
