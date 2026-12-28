//go:build windows

package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// RealPath is where a path leads once its links are followed.
//
// filepath.EvalSymlinks reads every folder on the way, so it fails for a folder
// opened to the service inside one that is not, like C:\Users\name\Videos.
// Windows itself lets such a path through: it is asked then.
func RealPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrPermission) {
		return real, err
	}
	return finalPath(path)
}

func finalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	long := abs
	if rest, ok := strings.CutPrefix(abs, `\\`); ok && !strings.HasPrefix(rest, `?\`) {
		long = `\\?\UNC\` + rest
	} else if !ok {
		long = `\\?\` + abs // past 260 characters
	}
	name, err := windows.UTF16PtrFromString(long)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", &os.PathError{Op: "open", Path: path, Err: err}
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 512)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", &os.PathError{Op: "name", Path: path, Err: err}
		}
		if int(n) < len(buf) {
			break
		}
		buf = make([]uint16, n+1)
	}
	real := windows.UTF16ToString(buf)
	if rest, ok := strings.CutPrefix(real, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(real, `\\?\`), nil
}
