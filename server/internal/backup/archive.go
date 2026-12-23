package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ecdh"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	manifestName  = "manifest.json"
	dataPrefix    = "data/"
	maxManifest   = 1 << 20
	archiveFormat = 1
)

// ErrNewArchive: the content follows rules this program does not know.
var ErrNewArchive = errors.New("this backup's content was made by a newer ProtoFlix: update this one first")

// Manifest opens the archive: what made it, before its files.
type Manifest struct {
	Format        int       `json:"format"`
	CreatedAt     time.Time `json:"created_at"`
	ServerVersion string    `json:"server_version"`
	SchemaVersion int64     `json:"schema_version"`
	Platform      string    `json:"platform"`
}

// Source is what goes in a backup: the data folder, less what is excluded.
type Source struct {
	DataDir string
	// Database is the name of the database file in DataDir; Snapshot the
	// consistent copy that goes under this name.
	Database string
	Snapshot string
	// Required are files of DataDir (slash paths) a backup is worthless without.
	Required []string
	// Exclude says a path of DataDir (slash, relative) stays out, with all it holds.
	Exclude func(rel string, dir bool) bool
}

// Written says what went in an archive.
type Written struct {
	Files   int
	Skipped []string // relative paths that could not be read
}

// WriteArchive writes the sealed archive of src into w, as a stream.
func WriteArchive(ctx context.Context, w io.Writer, pub *ecdh.PublicKey, m Manifest, src Source) (Written, error) {
	var out Written
	sealed, err := Seal(w, pub)
	if err != nil {
		return out, err
	}
	zw, err := gzip.NewWriterLevel(sealed, gzip.BestSpeed)
	if err != nil {
		return out, err
	}
	tw := tar.NewWriter(zw)

	m.Format, m.Platform = archiveFormat, runtime.GOOS+"/"+runtime.GOARCH
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return out, err
	}
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: manifestName, Size: int64(len(mb)), Mode: 0o600, ModTime: m.CreatedAt}); err != nil {
		return out, err
	}
	if _, err := tw.Write(mb); err != nil {
		return out, err
	}
	if _, err := addFile(ctx, tw, src.Snapshot, src.Database); err != nil {
		return out, fmt.Errorf("database copy: %w", err)
	}
	out.Files++
	for _, rel := range src.Required {
		if _, err := addFile(ctx, tw, filepath.Join(src.DataDir, filepath.FromSlash(rel)), rel); err != nil {
			return out, fmt.Errorf("%s: %w", rel, err)
		}
		out.Files++
	}

	err = filepath.WalkDir(src.DataDir, func(p string, d fs.DirEntry, werr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == src.DataDir {
			return werr
		}
		r, err := filepath.Rel(src.DataDir, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(r)
		if d != nil && (rel == src.Database || slices.Contains(src.Required, rel) || src.Exclude != nil && src.Exclude(rel, d.IsDir())) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if werr != nil {
			if !errors.Is(werr, fs.ErrNotExist) { // gone meanwhile: nothing to keep
				out.Skipped = append(out.Skipped, rel)
			}
			return nil
		}
		switch {
		case d.IsDir():
			info, err := d.Info()
			if err != nil {
				return nil
			}
			return tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: dataPrefix + rel + "/", Mode: int64(info.Mode().Perm()), ModTime: info.ModTime()})
		case !d.Type().IsRegular():
			return nil // a socket, a link: nothing that can be put back
		}
		started, err := addFile(ctx, tw, p, rel)
		switch {
		case err == nil:
			out.Files++
		case started:
			return fmt.Errorf("%s: %w", rel, err) // half a file is in the archive: it is lost
		case !errors.Is(err, fs.ErrNotExist):
			out.Skipped = append(out.Skipped, rel)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if err := tw.Close(); err != nil {
		return out, err
	}
	if err := zw.Close(); err != nil {
		return out, err
	}
	return out, sealed.Close()
}

// addFile copies one file. started says the archive already holds its header:
// an error then is one of the whole archive.
func addFile(ctx context.Context, tw *tar.Writer, from, rel string) (started bool, err error) {
	f, err := os.Open(from)
	if err != nil {
		return false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("not a regular file")
	}
	h := &tar.Header{Typeflag: tar.TypeReg, Name: dataPrefix + rel, Size: info.Size(), Mode: int64(info.Mode().Perm()), ModTime: info.ModTime()}
	if err := tw.WriteHeader(h); err != nil {
		return true, err
	}
	// Its size when opened: what is appended meanwhile stays for the next
	// backup, and a file that shrank is an error, not a file full of zeros.
	n, err := io.Copy(tw, io.LimitReader(&ctxReader{ctx, f}, info.Size()))
	if err == nil && n < info.Size() {
		err = errors.New("the file shrank while it was read")
	}
	return true, err
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// ReadArchive opens the sealed archive r with key, to its last byte. With a
// folder (dir, which must exist and be empty), its files are put there; with
// "", it is only checked. A damaged end shows only at the end: nothing in dir
// may be used unless err is nil.
func ReadArchive(ctx context.Context, r io.Reader, key *ecdh.PrivateKey, dir string) (Manifest, int, error) {
	var m Manifest
	plain, err := Open(&ctxReader{ctx, r}, key)
	if err != nil {
		return m, 0, err
	}
	zr, err := gzip.NewReader(plain)
	if err != nil {
		return m, 0, readFault(err)
	}
	var root *os.Root
	if dir != "" {
		if root, err = os.OpenRoot(dir); err != nil {
			return m, 0, err
		}
		defer root.Close()
	}
	tr := tar.NewReader(zr)
	files := 0
	for first := true; ; first = false {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			if first {
				return m, 0, ErrDamaged
			}
			break
		}
		if err != nil {
			return m, files, readFault(err)
		}
		if first {
			if h.Name != manifestName || h.Size > maxManifest {
				return m, 0, ErrDamaged
			}
			b, err := io.ReadAll(tr)
			if err != nil {
				return m, 0, readFault(err)
			}
			if json.Unmarshal(b, &m) != nil {
				return m, 0, ErrDamaged
			}
			if m.Format != archiveFormat {
				return m, 0, ErrNewArchive
			}
			continue
		}
		rel, ok := strings.CutPrefix(h.Name, dataPrefix)
		rel = strings.TrimSuffix(rel, "/")
		// Whoever knows the public key can make an archive: its names are not
		// trusted (os.Root holds them too).
		if !ok || rel == "" || path.Clean(rel) != rel || !filepath.IsLocal(filepath.FromSlash(rel)) {
			return m, files, fmt.Errorf("%w: a file has a forbidden name", ErrDamaged)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if root != nil {
				if err := root.MkdirAll(filepath.FromSlash(rel), 0o700|fs.FileMode(h.Mode)&0o777); err != nil {
					return m, files, err
				}
			}
		case tar.TypeReg:
			if err := extractFile(root, rel, h, tr); err != nil {
				return m, files, readFault(err)
			}
			files++
		default:
			return m, files, fmt.Errorf("%w: a file of a forbidden kind", ErrDamaged)
		}
	}
	// The tar ends before the file does: read the rest, so that a cut or an
	// altered end is seen.
	if _, err := io.Copy(io.Discard, zr); err != nil {
		return m, files, readFault(err)
	}
	if n, err := io.Copy(io.Discard, plain); err != nil {
		return m, files, readFault(err)
	} else if n > 0 {
		return m, files, ErrDamaged
	}
	return m, files, nil
}

func extractFile(root *os.Root, rel string, h *tar.Header, r io.Reader) error {
	if root == nil {
		_, err := io.Copy(io.Discard, r)
		return err
	}
	name := filepath.FromSlash(rel)
	if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.FileMode(h.Mode)&0o777|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return root.Chtimes(name, h.ModTime, h.ModTime)
}

// readFault tells a damaged archive from a disk that fails.
func readFault(err error) error {
	if errors.Is(err, gzip.ErrHeader) || errors.Is(err, gzip.ErrChecksum) || errors.Is(err, tar.ErrHeader) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrDamaged
	}
	return err
}
