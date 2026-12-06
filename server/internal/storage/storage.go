// Package storage is the only way into media files (docs/architecture/domains.md).
//
// A library source is a directory chosen by the admin. Everything below it
// is read through a Root, a read-only view confined by os.Root: a path with
// "..", an absolute path or a symbolic link pointing outside the source is
// refused by the operating system interface itself, so a malicious file
// name or link in a library cannot reach the rest of the disk. Paths are
// relative, slash-separated (fs.ValidPath) and are never shown to non-admin
// clients.
//
// Media on network shares is supported: a source may live on NFS or SMB.
// What matters is telling apart "the share is down" from "the files are
// gone": see Classify and docs/architecture/flows.md §10.
package storage

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"protoflix/server/internal/platform/fsinfo"
)

// State of a library source (same values as the API and the web client).
type State string

// Source states.
const (
	Online           State = "online"
	Unavailable      State = "unavailable"       // missing root, unmounted share, not a directory
	PermissionDenied State = "permission_denied" // the server's account may not read it
	IOError          State = "io_error"          // the disk or network answers with errors
)

// ErrInvalidPath is returned for a path that can never be a library root.
var ErrInvalidPath = errors.New("storage: invalid library path")

// Stable reasons a folder cannot be a source: API contract, added to,
// never renamed; clients translate them.
const (
	ReasonRelativePath  = "relative_path"
	ReasonWholeDrive    = "whole_drive"
	ReasonSystemFolder  = "system_folder"
	ReasonDataDirectory = "data_directory"
)

// PathError is an invalid path with its stable reason.
type PathError struct {
	Code   string
	Detail string
}

func (e *PathError) Error() string { return ErrInvalidPath.Error() + ": " + e.Detail }

// Is makes a PathError an ErrInvalidPath.
func (e *PathError) Is(target error) bool { return target == ErrInvalidPath }

// forbiddenUnix are system areas that must never be served as a library.
var forbiddenUnix = []string{"/proc", "/sys", "/dev", "/etc", "/boot", "/run", "/bin", "/sbin", "/lib", "/lib32",
	"/lib64", "/usr/bin", "/usr/sbin", "/usr/lib", "/var/lib", "/var/run", "/root"}

// NormalizeRoot validates a library root chosen by the admin and returns
// its clean absolute form. It rejects relative paths, filesystem roots,
// system directories and any overlap with the server's own data directory
// (which holds the database and the secrets key).
func NormalizeRoot(path, dataDir string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", &PathError{ReasonRelativePath, "an absolute path is required"}
	}
	clean := filepath.Clean(path)
	if err := checkRootPath(clean, dataDir); err != nil {
		return "", err
	}
	// A link must not lead where the path itself could not go.
	if real, err := filepath.EvalSymlinks(clean); err == nil && real != clean {
		if err := checkRootPath(real, dataDir); err != nil {
			return "", err
		}
	}
	return clean, nil
}

func checkRootPath(clean, dataDir string) error {
	if clean == filepath.VolumeName(clean)+string(filepath.Separator) || clean == "/" {
		return &PathError{ReasonWholeDrive, "a whole drive cannot be a library"}
	}
	if runtime.GOOS == "windows" {
		if sys := os.Getenv("SystemRoot"); sys != "" && Overlaps(clean, sys) {
			return &PathError{ReasonSystemFolder, "system directory"}
		}
	} else {
		for _, f := range forbiddenUnix {
			if sameOrUnder(clean, f) {
				return &PathError{ReasonSystemFolder, "system directory " + f}
			}
		}
	}
	if dataDir != "" {
		abs, err := filepath.Abs(dataDir)
		if err == nil {
			if real, err := filepath.EvalSymlinks(abs); err == nil {
				if Overlaps(clean, real) {
					return &PathError{ReasonDataDirectory, "overlaps the server's data directory"}
				}
			}
			if Overlaps(clean, abs) {
				return &PathError{ReasonDataDirectory, "overlaps the server's data directory"}
			}
		}
	}
	return nil
}

// BrowseAllowed reports whether the folder browser may list a path: not a
// system area, not the server's data. Unlike a root, a drive or a parent of
// the data directory can be walked through.
func BrowseAllowed(path, dataDir string) bool {
	clean := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		if sys := os.Getenv("SystemRoot"); sys != "" && sameOrUnder(clean, sys) {
			return false
		}
	} else {
		for _, f := range forbiddenUnix {
			if sameOrUnder(clean, f) {
				return false
			}
		}
	}
	if dataDir != "" {
		if abs, err := filepath.Abs(dataDir); err == nil && sameOrUnder(clean, abs) {
			return false
		}
	}
	return true
}

// Overlaps reports whether a and b are the same directory or one contains
// the other. Comparison ignores case where the filesystem usually does.
func Overlaps(a, b string) bool { return sameOrUnder(a, b) || sameOrUnder(b, a) }

func sameOrUnder(p, dir string) bool {
	p, dir = filepath.Clean(p), filepath.Clean(dir)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p, dir = strings.ToLower(p), strings.ToLower(dir)
	}
	if p == dir {
		return true
	}
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return strings.HasPrefix(p, dir)
}

// Classify maps an error met at a source root to a source state.
func Classify(err error) State {
	switch {
	case err == nil:
		return Online
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), errors.Is(err, errNotDir):
		return Unavailable
	case errors.Is(err, fs.ErrPermission):
		return PermissionDenied
	}
	return IOError
}

var errNotDir = errors.New("not a directory")

// Check is the result of probing a root.
type Check struct {
	State      State
	Filesystem fsinfo.Info
	// Sampled counts the entries read at the top level (at most 50): it
	// proves the directory is readable and lets the caller notice a share
	// that answers but is suddenly empty.
	Sampled int
	Err     error // the underlying error when State is not Online (admin only)
}

// Probe checks that a root exists, is a directory and can be listed.
func Probe(root string) Check {
	st, err := os.Stat(root)
	if err == nil && !st.IsDir() {
		err = fmt.Errorf("%s: %w", root, errNotDir)
	}
	if err != nil {
		return Check{State: Classify(err), Err: err}
	}
	c := Check{State: Online}
	if info, err := fsinfo.Detect(root); err == nil {
		c.Filesystem = info
	} else {
		c.Filesystem = fsinfo.Info{Kind: fsinfo.Uncertain}
	}
	f, err := os.Open(root)
	if err != nil {
		return Check{State: Classify(err), Err: err, Filesystem: c.Filesystem}
	}
	defer f.Close()
	names, err := f.Readdirnames(50)
	if err != nil && !errors.Is(err, io.EOF) {
		return Check{State: Classify(err), Err: err, Filesystem: c.Filesystem}
	}
	c.Sampled = len(names)
	return c
}

// Root is a read-only, confined view of a library source.
type Root struct {
	path string
	r    *os.Root
}

// OpenRoot opens the source at path (already validated by NormalizeRoot).
func OpenRoot(path string) (*Root, error) {
	r, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	return &Root{path: path, r: r}, nil
}

// Path returns the absolute root path (admin views only).
func (r *Root) Path() string { return r.path }

// Close releases the root handle.
func (r *Root) Close() error { return r.r.Close() }

// FS returns a read-only fs.FS confined to the root, for fs.WalkDir.
func (r *Root) FS() fs.FS { return r.r.FS() }

// ErrBadRelPath is returned for a relative path that is not a clean,
// slash-separated path inside the root.
var ErrBadRelPath = errors.New("storage: invalid relative path")

// Stat returns information about rel (slash-separated, relative).
func (r *Root) Stat(rel string) (fs.FileInfo, error) {
	if !fs.ValidPath(rel) {
		return nil, ErrBadRelPath
	}
	return r.r.Stat(filepath.FromSlash(rel))
}

// Remove deletes rel, confined to the root.
func (r *Root) Remove(rel string) error {
	if !fs.ValidPath(rel) || rel == "." {
		return ErrBadRelPath
	}
	return r.r.Remove(filepath.FromSlash(rel))
}

// ErrNotRegular: the path exists, and is not a file.
var ErrNotRegular = errors.New("storage: not a regular file")

// Open opens rel for reading only.
func (r *Root) Open(rel string) (*os.File, error) {
	if !fs.ValidPath(rel) || rel == "." {
		return nil, ErrBadRelPath
	}
	// Opening anything but a file could block for ever (a pipe under a link). The check is made
	// on what was opened, without waiting: checked first then opened by name, the file could be
	// replaced by a pipe in between (audit V1, 3.2). On a regular file the flag changes nothing.
	f, err := r.r.OpenFile(filepath.FromSlash(rel), os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !st.Mode().IsRegular() {
		f.Close()
		return nil, ErrNotRegular
	}
	return f, nil
}
