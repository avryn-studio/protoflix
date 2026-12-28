package storage

import (
	"errors"
	"io/fs"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

// Writable asks the system whether this account may add files and folders in a
// folder, without writing: it opens the folder with that right, and closes it.
func Writable(root string) error {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return err
	}
	const addFile, addFolder = 2, 4 // FILE_ADD_FILE, FILE_ADD_SUBDIRECTORY
	h, err := windows.CreateFile(p, addFile|addFolder, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	switch {
	case err == nil:
		return windows.CloseHandle(h)
	case errors.Is(err, fs.ErrPermission), errors.Is(err, fs.ErrNotExist):
		return &os.PathError{Op: "write in", Path: root, Err: err}
	case errors.Is(err, windows.ERROR_WRITE_PROTECT):
		return &os.PathError{Op: "write in", Path: root, Err: syscall.EROFS}
	}
	return nil // a system of files that does not answer this: writing will tell
}
