package winapp

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxExtracted = 4 << 30
	maxEntries   = 50000
)

// Place puts the version held by archive (a setup program: a program followed
// by a zip) in its folder of l, and returns the folder. It is whole or not
// there: the files go to a folder beside it, which then takes its name. check
// is asked about that folder before.
//
// A folder of this version already there is replaced: it is a former try, never
// the version in service, which the caller refuses first.
func Place(l Layout, archive, version string, check func(dir string) error) (string, error) {
	if version == "" || strings.ContainsAny(version, `/\:*?"<>|`) || strings.Contains(version, "..") {
		return "", fmt.Errorf("version %q", version)
	}
	dst := l.App(version)
	next := dst + ".new"
	if err := os.RemoveAll(next); err != nil {
		return "", err
	}
	err := extract(archive, next)
	if err == nil && check != nil {
		err = check(next)
	}
	if err == nil {
		err = os.RemoveAll(dst)
	}
	if err == nil {
		err = rename(next, dst)
	}
	if err != nil {
		_ = os.RemoveAll(next)
		return "", err
	}
	return dst, nil
}

// rename tries again for a while: an antivirus holds the files just written.
func rename(from, to string) error {
	var err error
	for wait := 50 * time.Millisecond; wait < 5*time.Second; wait *= 2 {
		if err = os.Rename(from, to); err == nil || errors.Is(err, fs.ErrNotExist) {
			return err
		}
		time.Sleep(wait)
	}
	return err
}

// extract unpacks plain files and folders, and nothing outside dst.
func extract(archive, dst string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("the archive of this version: %w", err)
	}
	defer z.Close()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer root.Close()
	if len(z.File) > maxEntries {
		return errors.New("the archive of this version holds too many files")
	}
	var total int64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		// A colon names a hidden stream of a file on NTFS, or a drive.
		if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) {
			return fmt.Errorf("the archive holds a bad name: %q", f.Name)
		}
		switch {
		case f.Mode().IsDir():
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
			continue
		case !f.Mode().IsRegular():
			return fmt.Errorf("the archive holds %q, neither a file nor a folder", f.Name)
		}
		if dir := path.Dir(name); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		n, err := extractFile(root, name, f, maxExtracted-total)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		total += n
	}
	return nil
}

func extractFile(root *os.Root, name string, f *zip.File, room int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, room+1))
	if err == nil && n > room {
		err = errors.New("the archive is too large")
	}
	// On the disk before the service is pointed at it: a power cut right after
	// would leave empty files under a right name.
	if serr := out.Sync(); err == nil {
		err = serr
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}

// Prune removes the folders of versions but those kept, and leftovers of an
// interrupted placement. What cannot go, because a program still runs from it,
// stays for next time.
func Prune(l Layout, keep ...string) {
	entries, err := os.ReadDir(l.Programs)
	if err != nil {
		return
	}
next:
	for _, e := range entries {
		if !e.IsDir() || len(e.Name()) <= len(prefix) || !strings.EqualFold(e.Name()[:len(prefix)], prefix) {
			continue
		}
		dir := filepath.Join(l.Programs, e.Name())
		for _, k := range keep {
			if k != "" && samePath(dir, k) {
				continue next
			}
		}
		// The program first: while it runs, Windows refuses, and the folder
		// stays whole.
		if err := os.Remove(filepath.Join(dir, Binary)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}

// Pack writes a setup program: stub, then dir as a zip, readable as one archive.
func Pack(out, stub, dir string) (err error) {
	head, err := os.ReadFile(stub)
	if err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(out)
		}
	}()
	if _, err := f.Write(head); err != nil {
		return err
	}
	z := zip.NewWriter(f)
	z.SetOffset(int64(len(head)))
	// WalkDir goes in the order of names: the same files give the same archive.
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a plain file", p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Deflate})
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
	if err != nil {
		return err
	}
	return z.Close()
}
