//go:build !linux

package library

import (
	"io/fs"
	"os"
	"runtime"
)

// makeDir makes a folder with these rights; Windows gives it those of its parent.
func makeDir(dir *os.Root, name string, perm fs.FileMode) error {
	if err := dir.Mkdir(name, perm); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = dir.Chmod(name, perm)
	}
	return nil
}
