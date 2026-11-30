package repo

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Limits of an archive: what it can make a server read, write and keep.
const (
	MaxArchive  = 512 << 20
	MaxUnpacked = 2 << 30
	MaxFiles    = 4096
	maxPathLen  = 255
)

// ManifestName is the manifest's place in an archive. The program goes in binDir,
// the only folder a confined module can read; a described module's graph beside
// the manifest (ADR 0038), and the images of the surfaces in assetsDir, which the
// server reads (ADR 0030).
const (
	ManifestName = "manifest.json"
	GraphName    = "graph.json"
	binDir       = "bin"
	assetsDir    = "assets"
)

// ErrArchive is a refused archive.
var ErrArchive = errors.New("repo: refused archive")

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrArchive, fmt.Sprintf(format, a...))
}

// validEntry takes only what a module is made of, as a plain relative path.
func validEntry(name string) bool {
	if name == "" || len(name) > maxPathLen || strings.ContainsAny(name, "\\\x00") || path.IsAbs(name) ||
		path.Clean(name) != name || !filepath.IsLocal(filepath.FromSlash(name)) {
		return false
	}
	return name == ManifestName || name == GraphName || strings.HasPrefix(name, binDir+"/") || strings.HasPrefix(name, assetsDir+"/")
}

// Unpack writes an archive to dest, an empty folder. Links, devices, paths
// leaving the folder and duplicates are refused; no mode, owner or date comes
// from the archive. A refused archive may leave files: the caller drops dest.
func Unpack(r io.Reader, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return refuse("not a gzip file")
	}
	defer gz.Close()
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	var total int64
	entries := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return refuse("broken: %v", err)
		}
		// Folders too: without files, they would cost time and nothing else.
		if entries++; entries > 2*MaxFiles {
			return refuse("more than %d entries", 2*MaxFiles)
		}
		name := strings.TrimSuffix(h.Name, "/")
		if h.Typeflag == tar.TypeDir {
			// Folders come from the files in them.
			if name != binDir && name != assetsDir && !validEntry(name) {
				return refuse("path %q", h.Name)
			}
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return refuse("%q is not a plain file", h.Name)
		}
		if !validEntry(name) {
			return refuse("path %q", h.Name)
		}
		if seen[name] {
			return refuse("%q appears twice", h.Name)
		}
		seen[name] = true
		if len(seen) > MaxFiles {
			return refuse("more than %d files", MaxFiles)
		}
		if total += h.Size; h.Size < 0 || total > MaxUnpacked {
			return refuse("more than %d bytes once unpacked", int64(MaxUnpacked))
		}
		if dir := path.Dir(name); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		mode := fs.FileMode(0o644)
		if strings.HasPrefix(name, binDir+"/") {
			mode = 0o755 // the program, or something it starts
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = io.CopyN(f, tr, h.Size)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return refuse("%q: %v", h.Name, err)
		}
	}
	if !seen[ManifestName] {
		return refuse("no %s", ManifestName)
	}
	return nil
}

// TreeDigest sums a module's files: their paths, sizes and contents. Anything
// that is not a plain file or a folder is an error, never followed.
func TreeDigest(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("repo: %s is not a plain file", d.Name())
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(files)
	sum := sha256.New()
	buf := make([]byte, 256<<10)
	for _, name := range files {
		if err := addFile(sum, filepath.Join(dir, filepath.FromSlash(name)), name, buf); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func addFile(sum hash.Hash, full, name string, buf []byte) error {
	f, err := os.Open(full)
	if err != nil {
		return err
	}
	defer f.Close()
	one := sha256.New()
	n, err := io.CopyBuffer(one, f, buf)
	if err != nil {
		return err
	}
	// One line per file: a name cannot hold a newline here (validEntry and Pack
	// say what a name is), so two trees cannot give the same text.
	_, err = fmt.Fprintf(sum, "%s\x00%d\x00%x\n", name, n, one.Sum(nil))
	return err
}

// Pack writes dir as an archive, always the same way: the same files give the
// same bytes, so a build can be compared.
func Pack(dir string, w io.Writer) error {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !d.Type().IsRegular() || !validEntry(name) || strings.ContainsAny(name, "\n") {
			return refuse("%q cannot be part of a module", name)
		}
		names = append(names, name)
		return nil
	})
	if err != nil {
		return err
	}
	if !slices.Contains(names, ManifestName) {
		return refuse("no %s", ManifestName)
	}
	slices.Sort(names)
	bw := bufio.NewWriter(w)
	gz := gzip.NewWriter(bw)
	tw := tar.NewWriter(gz)
	for _, name := range names {
		if err := packFile(tw, filepath.Join(dir, filepath.FromSlash(name)), name); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return bw.Flush()
}

func packFile(tw *tar.Writer, full, name string) error {
	f, err := os.Open(full)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	mode := int64(0o755)
	if name == ManifestName {
		mode = 0o644
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: info.Size()}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

// Names of a signed bundle's parts.
const (
	bundleRoot    = "root.json"
	bundleRelease = "release.json"
	bundleArchive = "module.tar.gz"
)

// Bundle is what a file install reads: a release with what proves it, for a
// server that cannot reach the repository.
type Bundle struct {
	Root, Release []byte
	// ArchivePath is a temporary file, the caller's to remove.
	ArchivePath string
	// Unsigned means the file is a plain archive, with nothing to verify.
	Unsigned bool
}

// WriteBundle writes a signed bundle.
func WriteBundle(w io.Writer, root, release []byte, archivePath string) error {
	tw := tar.NewWriter(w)
	for _, part := range []struct {
		name string
		b    []byte
	}{{bundleRoot, root}, {bundleRelease, release}} {
		if err := tw.WriteHeader(&tar.Header{Name: part.name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(part.b))}); err != nil {
			return err
		}
		if _, err := tw.Write(part.b); err != nil {
			return err
		}
	}
	if err := packFile(tw, archivePath, bundleArchive); err != nil {
		return err
	}
	return tw.Close()
}

// ReadBundle reads a file given to the server: a signed bundle, or a plain
// archive. Parts are bounded as they are read. The archive goes to a new file
// in tempDir.
func ReadBundle(path, tempDir string) (*Bundle, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, 2)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, refuse("too short")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if head[0] == 0x1f && head[1] == 0x8b { // gzip: a plain archive
		tmp, err := copyToTemp(f, tempDir)
		if err != nil {
			return nil, err
		}
		return &Bundle{ArchivePath: tmp, Unsigned: true}, nil
	}
	b := &Bundle{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			b.remove()
			return nil, refuse("not a module file: %v", err)
		}
		if h.Typeflag != tar.TypeReg {
			b.remove()
			return nil, refuse("%q is not a plain file", h.Name)
		}
		switch {
		case h.Name == bundleRoot && b.Root == nil:
			b.Root, err = readPart(tr, MaxRoot)
		case h.Name == bundleRelease && b.Release == nil:
			b.Release, err = readPart(tr, MaxRelease)
		case h.Name == bundleArchive && b.ArchivePath == "":
			b.ArchivePath, err = copyToTemp(tr, tempDir)
		default:
			err = refuse("unexpected part %q", h.Name)
		}
		if err != nil {
			b.remove()
			return nil, err
		}
	}
	if b.Root == nil || b.Release == nil || b.ArchivePath == "" {
		b.remove()
		return nil, refuse("a part is missing")
	}
	return b, nil
}

func (b *Bundle) remove() {
	if b.ArchivePath != "" {
		_ = os.Remove(b.ArchivePath)
	}
}

func readPart(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, refuse("a part is too large")
	}
	return b, nil
}

func copyToTemp(r io.Reader, dir string) (string, error) {
	f, err := os.CreateTemp(dir, "archive-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(r, MaxArchive+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > MaxArchive {
		err = refuse("the archive is larger than %d bytes", int64(MaxArchive))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// FileDigest sums a file.
func FileDigest(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(sum.Sum(nil)), n, nil
}
