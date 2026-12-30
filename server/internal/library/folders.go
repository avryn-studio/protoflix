package library

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/fsinfo"
	"protoflix/server/internal/storage"
)

// Why a folder cannot be removed from the folder choice (Listing.RemoveProblem).
const (
	RemoveNotEmpty  = "not_empty"
	RemoveInUse     = "in_use"    // a library's folder, or one that holds it
	RemoveProtected = "protected" // a disk, a system area, the server's data, a link
)

// maxFolderName is what the usual systems of files take, in bytes.
const maxFolderName = 255

// Errors of making and removing folders.
var (
	ErrFolderName      = &Error{"validation_failed", 422, "name: not a folder name this server can use"}
	ErrFolderExists    = &Error{"folder_exists", 409, "a file or a folder already has this name"}
	ErrFolderReadOnly  = &Error{"folder_read_only", 409, "the server may not write here (mounted read-only for it)"}
	ErrFolderDenied    = &Error{"permission_denied", 403, "the server's account may not write in this folder"}
	ErrFolderNotEmpty  = &Error{"folder_not_empty", 409, "only an empty folder can be removed"}
	ErrFolderInUse     = &Error{"folder_in_use", 409, "a library uses this folder"}
	ErrFolderProtected = &Error{"forbidden", 403, "this folder cannot be removed from here"}
	ErrFolderFailed    = &Error{"folder_failed", 409, "the disk refused the change"}
)

// MakeFolder makes a folder in one the folder choice shows, and returns its path (admin).
func (s *Service) MakeFolder(ctx context.Context, p identity.Principal, parent, name string) (string, error) {
	if !p.IsAdmin() {
		return "", ErrForbidden
	}
	name = strings.TrimSpace(name)
	if !folderNameOK(name) {
		return "", ErrFolderName
	}
	clean, real, err := s.shownFolder(parent)
	if err != nil {
		return "", err
	}
	if !storage.BrowseAllowed(filepath.Join(clean, name), s.dataDir) || !storage.BrowseAllowed(filepath.Join(real, name), s.dataDir) {
		return "", ErrBrowseRefused
	}
	dir, err := os.OpenRoot(real)
	if err != nil {
		return "", folderError(err)
	}
	defer dir.Close()
	// As open as the folder it is in, for whoever files films there by hand.
	perm := fs.FileMode(0o755)
	if st, err := dir.Stat("."); err == nil {
		perm = st.Mode().Perm() | 0o700
	}
	if err := makeDir(dir, name, perm); err != nil {
		return "", folderError(err)
	}
	path := filepath.Join(clean, name)
	s.log.Info("folder made from the folder choice", "path", path, "account", p.AccountID)
	return path, nil
}

// RemoveFolder removes an empty folder that no library uses (admin). It never
// removes a file.
func (s *Service) RemoveFolder(ctx context.Context, p identity.Principal, path string) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	clean, real, err := s.shownFolder(path)
	if err != nil {
		return err
	}
	sources, err := s.store.AllSources(ctx)
	if err != nil {
		return err
	}
	switch s.removeProblem(clean, real, sources) {
	case RemoveNotEmpty:
		return ErrFolderNotEmpty
	case RemoveInUse:
		return ErrFolderInUse
	case RemoveProtected:
		return ErrFolderProtected
	}
	dir, err := os.OpenRoot(filepath.Dir(real))
	if err != nil {
		return folderError(err)
	}
	defer dir.Close()
	// The system refuses a folder that got something meanwhile.
	if err := dir.Remove(filepath.Base(real)); err != nil {
		if !emptyFolder(real) && !errors.Is(err, fs.ErrPermission) && !errors.Is(err, fs.ErrNotExist) {
			return ErrFolderNotEmpty
		}
		return folderError(err)
	}
	s.log.Info("empty folder removed from the folder choice", "path", clean, "account", p.AccountID)
	return nil
}

// shownFolder checks a path the folder choice may show, and gives where it
// really is. The accounts' private spaces are nobody's to arrange from here.
func (s *Service) shownFolder(path string) (clean, real string, err error) {
	if !filepath.IsAbs(path) {
		return "", "", ErrBadBrowsePath
	}
	clean = filepath.Clean(path)
	real, err = storage.RealPath(clean)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "", "", ErrBrowseDenied
	case err != nil:
		return "", "", ErrBrowseMissing
	}
	for _, x := range []string{clean, real} {
		if !storage.BrowseAllowed(x, s.dataDir) || s.privateDir != "" && !storage.BrowseAllowed(x, s.privateDir) {
			return "", "", ErrBrowseRefused
		}
	}
	return clean, real, nil
}

// removeProblem says why a folder is not to be removed, "" when it may be.
func (s *Service) removeProblem(clean, real string, sources []Source) string {
	// The place itself, not where a link leads.
	if st, err := os.Lstat(clean); err != nil || !st.IsDir() {
		return RemoveProtected
	}
	for _, x := range []string{clean, real} {
		if _, err := storage.NormalizeRoot(x, s.dataDir); err != nil {
			return RemoveProtected // a drive, a system folder, one that holds the server's data
		}
		if s.privateDir != "" && storage.Overlaps(x, s.privateDir) {
			return RemoveProtected
		}
		for _, src := range sources {
			if holds(x, src.Root) {
				return RemoveInUse
			}
			if r, err := storage.RealPath(src.Root); err == nil && holds(x, r) {
				return RemoveInUse
			}
		}
	}
	if !emptyFolder(real) {
		return RemoveNotEmpty
	}
	// Where the choice starts: disks, shares, the usual places. Last, as asking
	// for the disks costs more than the rest.
	for _, r := range append(s.placeRoots(), browseRoots(s.dataDir)...) {
		if holds(clean, r.path) || holds(real, r.path) {
			return RemoveProtected
		}
	}
	return ""
}

// holds: path is dir, or above it.
func holds(path, dir string) bool {
	if !storage.Overlaps(path, dir) {
		return false
	}
	// Overlapping, the shorter one holds the other.
	return len(filepath.Clean(path)) <= len(filepath.Clean(dir))
}

// emptyFolder: read, and nothing in it, hidden files included.
func emptyFolder(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	names, err := f.Readdirnames(1)
	return len(names) == 0 && errors.Is(err, io.EOF)
}

// folderNameOK: one name, not a path, that the folder choice will show.
func folderNameOK(name string) bool {
	if name == "" || len(name) > maxFolderName || skipBrowse(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, `/\`) {
		return false
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	return runtime.GOOS != "windows" || !strings.ContainsAny(name, `<>:"|?*`) && !strings.HasSuffix(name, ".")
}

func folderError(err error) error {
	switch {
	case errors.Is(err, fs.ErrExist):
		return ErrFolderExists
	case errors.Is(err, syscall.EROFS):
		return ErrFolderReadOnly
	case errors.Is(err, fs.ErrPermission):
		return ErrFolderDenied
	case errors.Is(err, fs.ErrNotExist):
		return ErrBrowseMissing
	}
	return ErrFolderFailed
}

// folderWrite is writeCheck for the folder in view, to make one in it. No line
// to run for a folder that cannot be a library's: it would open a whole disk.
func (s *Service) folderWrite(path string) WriteCheck {
	kind := fsinfo.Uncertain
	if info, err := fsinfo.Detect(path); err == nil {
		kind = info.Kind
	}
	w := writeCheck(path, kind)
	if _, err := storage.NormalizeRoot(path, s.dataDir); err != nil {
		w.Fix = ""
	}
	return w
}
