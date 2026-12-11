package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrImportExists is returned when no free name was found for an import.
var ErrImportExists = errors.New("storage: no free name for the imported file")

// SafeName turns a name from the network (URL, provider, header) into a
// plain file name: no separators, no control or reserved characters, no
// leading dot, at most 180 bytes. It returns "" when nothing usable is left.
func SafeName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r < 32 || r == 127 || unicode.Is(unicode.Cf, r):
			return -1
		case strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	name = strings.TrimRight(name, ". ")
	if len(name) > 180 {
		ext := filepath.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		cut := 180 - len(ext)
		for cut > 0 && !utf8Start(name[cut]) {
			cut--
		}
		name = strings.TrimRight(name[:cut], ". ") + ext
	}
	// Windows reserves these device names whatever the extension ("con.tar.gz").
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimSpace(base)
	if reserved[base] || (len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && strings.ContainsAny(base[3:], "0123456789¹²³")) {
		name = "_" + name
	}
	return name
}

var reserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true, "CLOCK$": true}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// Import places the finished file src (outside every library) at the top
// of the library source root, under name or "name (2)"…: never overwriting
// a file. On the same file system it is a hard link, atomic; across file
// systems, or where links do not exist, the file is copied to a ".part" name
// (ignored by the scanner) inside the root, then linked or renamed. It
// returns the name used. src is removed on success.
func Import(root, src, name string) (string, error) { return ImportInto(root, "", src, name) }

// ImportInto is Import into a folder of the root (slash-separated, created
// if need be): each segment goes through SafeName, so that no part of it can
// leave the root. It returns the path used, relative to the root.
func ImportInto(root, dir, src, name string) (string, error) {
	name = SafeName(name)
	if name == "" {
		return "", fmt.Errorf("%w: empty file name", ErrBadRelPath)
	}
	var segs []string
	for _, seg := range strings.Split(dir, "/") {
		if seg = SafeName(seg); seg != "" {
			segs = append(segs, seg)
		}
	}
	dir = strings.Join(segs, "/")
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer r.Close()
	if dir != "" {
		if err := mkdirLikeParent(r, segs); err != nil {
			return "", err
		}
		// The link below is made by path, outside the root: no folder on the
		// way may be a link, wherever it points.
		for i := range segs {
			st, err := r.Lstat(strings.Join(segs[:i+1], "/"))
			if err != nil {
				return "", err
			}
			if !st.IsDir() {
				return "", fmt.Errorf("%w: %s is not a plain folder", ErrBadRelPath, strings.Join(segs[:i+1], "/"))
			}
		}
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n <= 99; n++ {
		final := name
		if n > 1 {
			final = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		if dir != "" {
			final = dir + "/" + final
		}
		if _, err := r.Lstat(final); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		// Same file system: a hard link fails if the name was taken since the
		// check, where a rename would replace that file.
		err := os.Link(src, filepath.Join(r.Name(), final))
		if err == nil {
			_ = os.Remove(src)
			return final, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err := copyInto(r, src, final); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", err
		}
		_ = os.Remove(src)
		return final, nil
	}
	return "", ErrImportExists
}

// mkdirLikeParent creates the missing folders of segs, each with its parent's
// permissions: a library shared by a group (setgid, group-writable) stays
// usable by that group, whatever the server's umask.
func mkdirLikeParent(r *os.Root, segs []string) error {
	for i := range segs {
		dir := strings.Join(segs[:i+1], "/")
		if _, err := r.Lstat(dir); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent := "."
		if i > 0 {
			parent = strings.Join(segs[:i], "/")
		}
		st, err := r.Stat(parent)
		if err != nil {
			return err
		}
		mode := st.Mode() & (os.ModePerm | os.ModeSetgid)
		if err := r.Mkdir(dir, mode.Perm()); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		// The kernel already gives a folder made in a setgid parent its
		// setgid bit; only the umask may have taken permissions away.
		if st, err := r.Stat(dir); err == nil && st.Mode()&(os.ModePerm|os.ModeSetgid) == mode {
			continue
		}
		// Best effort: the folder is the server's and usable as it is. Under
		// systemd's RestrictSUIDSGID=, a chmod naming the setgid bit is
		// refused (EPERM) whoever owns the folder: that must not throw away
		// a file already downloaded (1.2.0 on the Pixel, 2026-12-11).
		if err := r.Chmod(dir, mode); err != nil && !errors.Is(err, os.ErrPermission) {
			return err
		}
	}
	return nil
}

// copyInto copies src to final through a ".part" file inside r.
func copyInto(r *os.Root, src, final string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	part := final + ".part"
	out, err := r.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			out.Close()
			_ = r.Remove(part)
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	if err = r.Link(part, final); err == nil {
		_ = r.Remove(part)
		return nil
	}
	if errors.Is(err, os.ErrExist) {
		_ = r.Remove(part)
		return os.ErrExist
	}
	// No links on this file system: the check is then the guard.
	if _, serr := r.Lstat(final); serr == nil {
		_ = r.Remove(part)
		return os.ErrExist
	}
	err = r.Rename(part, final)
	if err != nil {
		_ = r.Remove(part)
	}
	return err
}
