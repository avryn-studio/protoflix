//go:build windows

package sharedfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// While a file is replaced, opening it fails with ERROR_ACCESS_DENIED (its
// old self is deleted, pending) or ERROR_SHARING_VIOLATION: for well under
// a millisecond on the tower. Tried again every 5 ms, for 100 ms at most: a
// file truly refused costs that much more.
const (
	tries = 20
	pause = 5 * time.Millisecond
)

func busy(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

// Open opens a file for reading, sharing read, write and delete: the file
// can be replaced while it is read, the reader keeping the old one.
func Open(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	for i := 0; ; i++ {
		h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			return os.NewFile(uintptr(h), path), nil
		}
		if !busy(err) || i+1 >= tries {
			return nil, &os.PathError{Op: "open", Path: path, Err: err}
		}
		time.Sleep(pause)
	}
}

// ReadFile reads a whole file, opened as Open does.
func ReadFile(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// Stat describes a file, tried again while it is being replaced.
func Stat(path string) (os.FileInfo, error) {
	for i := 0; ; i++ {
		fi, err := os.Stat(path)
		if err == nil || !busy(err) || i+1 >= tries {
			return fi, err
		}
		time.Sleep(pause)
	}
}

// fileRenameInfoEx and its flags (SetFileInformationByHandle, Windows 10
// 1809 and later).
const (
	fileRenameInfoEx      = 22
	renameReplaceIfExists = 0x1
	renamePOSIXSemantics  = 0x2
)

// Rename moves src over dst, replacing it even while dst is open (shared for
// delete), with POSIX semantics; os.Rename (MoveFileEx) where the system or
// the volume does not have them.
func Rename(src, dst string) error {
	if err := posixRename(src, dst); err == nil {
		return nil
	}
	for i := 0; ; i++ {
		err := os.Rename(src, dst)
		if err == nil || !busy(err) || i+1 >= tries {
			return err
		}
		time.Sleep(pause)
	}
}

func posixRename(src, dst string) error {
	abs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	name, err := windows.UTF16FromString(abs)
	if err != nil {
		return err
	}
	name = name[:len(name)-1]
	p, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.DELETE|windows.SYNCHRONIZE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	// FILE_RENAME_INFO: Flags (a DWORD here), RootDirectory (a handle, 8-byte
	// aligned), FileNameLength in bytes, then the name.
	const head = 8 + 8 + 4
	buf := make([]byte, head+2*len(name)+2)
	*(*uint32)(unsafe.Pointer(&buf[0])) = renameReplaceIfExists | renamePOSIXSemantics
	*(*uint32)(unsafe.Pointer(&buf[16])) = uint32(2 * len(name))
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(&buf[head])), len(name)), name)
	return windows.SetFileInformationByHandle(h, fileRenameInfoEx, &buf[0], uint32(len(buf)))
}
