package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"protoflix/server/internal/storage"
)

// Folder keeps backups in a folder of this machine: a plugged disk, a mounted
// share.
type Folder struct {
	Path string
	// Mark names the file that says the right disk is there. Without it, a
	// disk not plugged in leaves an empty mount point, and the backups would go
	// on the system's disk, unnoticed.
	Mark string
}

// CheckFolder validates a path chosen by the administrator: absolute, neither a
// system folder nor the server's own data, whose loss it is there for. A whole
// drive is fine, except the system's root.
func CheckFolder(p, dataDir string) (string, error) {
	p = strings.TrimSpace(p)
	clean, err := storage.NormalizeRoot(p, dataDir)
	var pe *storage.PathError
	if errors.As(err, &pe) && pe.Code == storage.ReasonWholeDrive && runtime.GOOS == "windows" {
		clean, err = filepath.Clean(p), nil
		if abs, aerr := filepath.Abs(dataDir); aerr == nil && strings.EqualFold(filepath.VolumeName(abs), filepath.VolumeName(clean)) {
			err = errors.New("the drive that holds the server's data")
		}
	}
	if err != nil {
		return "", fault(FolderInvalid, err)
	}
	return clean, nil
}

func (f *Folder) marker() string { return filepath.Join(f.Path, ".protoflix-backup-"+f.Mark) }

// Prepare writes the marker: it also tells whether the folder can be written.
func (f *Folder) Prepare(context.Context) error {
	st, err := os.Stat(f.Path)
	if err != nil {
		return diskFault(err, FolderMissing)
	}
	if !st.IsDir() {
		return fault(FolderInvalid, errors.New("not a folder"))
	}
	if err := os.WriteFile(f.marker(), []byte("ProtoFlix keeps encrypted backups here. This file tells it that the right disk is plugged in.\n"), 0o600); err != nil {
		return diskFault(err, WriteFailed)
	}
	return nil
}

func (f *Folder) mounted() error {
	if _, err := os.Stat(f.marker()); errors.Is(err, fs.ErrNotExist) {
		return fault(FolderNotMounted, errors.New("the marker file is not there"))
	} else if err != nil {
		return diskFault(err, FolderMissing)
	}
	return nil
}

// Put copies the archive under a partial name, reads it back, then renames it.
func (f *Folder) Put(ctx context.Context, a Archive) (err error) {
	if err := f.mounted(); err != nil {
		return err
	}
	if free, ok := storage.FreeBytes(f.Path); ok && free < a.Size {
		return fault(DestinationFull, fmt.Errorf("%d bytes free, %d needed", free, a.Size))
	}
	// What an interrupted backup of this server left.
	if old, _ := filepath.Glob(filepath.Join(f.Path, a.Name[:strings.LastIndexByte(a.Name, '-')]+"-*"+Extension+".partial")); old != nil {
		for _, p := range old {
			_ = os.Remove(p)
		}
	}
	final := filepath.Join(f.Path, a.Name)
	partial := final + ".partial"
	defer func() {
		if err != nil {
			_ = os.Remove(partial)
		}
	}()
	in, err := os.Open(a.Path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return diskFault(err, WriteFailed)
	}
	_, err = io.Copy(out, &ctxReader{ctx, in})
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return diskFault(err, WriteFailed)
	}
	sum, size, err := hashFile(ctx, partial)
	if err != nil {
		return diskFault(err, VerifyFailed)
	}
	if size != a.Size || sum != a.SHA256 {
		return fault(VerifyFailed, errors.New("the copy read back differs"))
	}
	if err := os.Rename(partial, final); err != nil {
		return diskFault(err, WriteFailed)
	}
	if d, derr := os.Open(f.Path); derr == nil { // the new name survives a power cut
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// List reads the folder.
func (f *Folder) List(_ context.Context, prefix string) ([]Copy, error) {
	entries, err := os.ReadDir(f.Path)
	if err != nil {
		return nil, diskFault(err, FolderMissing)
	}
	var all []Copy
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			all = append(all, Copy{Name: e.Name(), Size: info.Size()})
		}
	}
	return ours(all, prefix), nil
}

// Remove deletes a backup, and nothing else.
func (f *Folder) Remove(_ context.Context, name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%q is not a backup", name)
	}
	return diskFault(os.Remove(filepath.Join(f.Path, name)), WriteFailed)
}

// Get opens a backup.
func (f *Folder) Get(_ context.Context, name string) (io.ReadCloser, error) {
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("%q is not a backup", name)
	}
	return os.Open(filepath.Join(f.Path, name))
}

func hashFile(ctx context.Context, p string) (sum [32]byte, size int64, err error) {
	f, err := os.Open(p)
	if err != nil {
		return sum, 0, err
	}
	defer f.Close()
	h := sha256.New()
	size, err = io.Copy(h, &ctxReader{ctx, f})
	return [32]byte(h.Sum(nil)), size, err
}
