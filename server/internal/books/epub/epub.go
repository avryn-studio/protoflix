// Package epub reads EPUB books: metadata, reading order, table of contents,
// chapters and pictures (ADR 0073).
//
// A book is written by a stranger. Everything is bounded (entries, sizes, depth),
// nothing is written to the disk, no entity or address is ever fetched, and a
// chapter leaves this package only through the sanitizer (sanitize.go). A protected
// book is recognised and refused, never opened.
package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
)

// Bounds. A novel weighs a few megabytes, an illustrated book a few hundred.
const (
	maxDirectory = 16 << 20 // bytes read to list the archive
	maxEntries   = 20000
	maxDocument  = 16 << 20 // one XHTML, OPF, NCX or CSS, decompressed
	maxResource  = 64 << 20 // one picture or font, decompressed
	maxSpine     = 5000
	maxTOC       = 5000
	maxDepth     = 256 // nested elements
	// maxBookText bounds what is read to index or search a whole book.
	maxBookText = 64 << 20
)

// Errors.
var (
	// ErrInvalid: no EPUB this package can read.
	ErrInvalid = errors.New("epub: not a readable EPUB")
	// ErrTooLarge: past one of the bounds.
	ErrTooLarge = errors.New("epub: past the size allowed")
	// ErrNotFound: no such chapter or picture.
	ErrNotFound = errors.New("epub: not found")
)

// ProtectedError: the book is locked by its seller. It is never opened.
type ProtectedError struct {
	// Scheme: adobe, apple, lcp or unknown.
	Scheme string
	// Meta is what the package says in clear: its title, its authors.
	Meta Metadata
}

func (e *ProtectedError) Error() string { return "epub: protected (" + e.Scheme + ")" }

// Author of a book.
type Author struct{ Name, SortName string }

// Metadata is what the book says of itself.
type Metadata struct {
	Title, Language, Publisher, Published, ISBN, Synopsis string
	Authors                                               []Author
	Subjects                                              []string
	Series                                                string
	SeriesIndex                                           *float64
}

type item struct {
	id, path, media string
	properties      []string
	fallback        string
	hidden          bool // an obfuscated font: left out
}

// TOCEntry is a line of the table of contents.
type TOCEntry struct {
	Title    string
	Chapter  int // place in the reading order, -1 when it leads nowhere
	Anchor   string
	Children []TOCEntry
}

// Book is an open EPUB. Its reader must stay open.
type Book struct {
	files    map[string]*zip.File
	Meta     Metadata
	items    []item
	byPath   map[string]int
	byID     map[string]int
	spine    []int // places in items
	chapter  map[string]int
	TOC      []TOCEntry
	RTL      bool
	Fixed    bool // pages laid out by the publisher
	coverRef string
	nav      string
	opf      string // the package's own path
}

// budget is a ReaderAt that gives up past a number of bytes: archive/zip reads its
// directory whole, whatever its size.
type budget struct {
	r    io.ReaderAt
	left int64
	off  bool
}

func (b *budget) ReadAt(p []byte, at int64) (int, error) {
	if !b.off {
		if b.left -= int64(len(p)); b.left < 0 {
			return 0, ErrTooLarge
		}
	}
	return b.r.ReadAt(p, at)
}

// Open reads the book's structure.
func Open(r io.ReaderAt, size int64) (*Book, error) {
	bd := &budget{r: r, left: maxDirectory}
	zr, err := zip.NewReader(bd, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		if errors.Is(err, ErrTooLarge) {
			return nil, ErrTooLarge
		}
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	bd.off = true
	if len(zr.File) > maxEntries {
		return nil, ErrTooLarge
	}
	b := &Book{files: make(map[string]*zip.File, len(zr.File)), byPath: map[string]int{}, byID: map[string]int{}, chapter: map[string]int{}}
	for _, f := range zr.File {
		// Names are only keys here, nothing is extracted; one that climbs out is ignored all the same.
		if f.FileInfo().IsDir() || strings.Contains(f.Name, "\\") || !safePath(f.Name) {
			continue
		}
		if _, dup := b.files[f.Name]; !dup {
			b.files[f.Name] = f
		}
	}
	opf, err := b.packagePath()
	if err != nil {
		return nil, err
	}
	b.opf = opf
	hidden, err := b.protection()
	if locked, ok := errors.AsType[*ProtectedError](err); ok {
		// The package itself is never encrypted: the book keeps its name.
		if data, err := b.read(opf, maxDocument); err == nil {
			locked.Meta, _ = ParseOPF(bytes.NewReader(data))
		}
	}
	if err != nil {
		return nil, err
	}
	if err := b.readPackage(opf, hidden); err != nil {
		return nil, err
	}
	b.readTOC()
	return b, nil
}

func safePath(p string) bool {
	return p != "" && !strings.HasPrefix(p, "/") && path.Clean(p) == p && p != ".." && !strings.HasPrefix(p, "../")
}

// read decompresses one entry, at most limit bytes whatever its header says.
func (b *Book) read(name string, limit int64) ([]byte, error) {
	f := b.files[name]
	if f == nil {
		return nil, ErrNotFound
	}
	if f.UncompressedSize64 > uint64(limit) {
		return nil, ErrTooLarge
	}
	if f.Flags&1 != 0 {
		return nil, &ProtectedError{Scheme: "unknown"} // a ZIP password
	}
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return data, nil
}

// resolve turns an address of the document at base into a path of the archive and a
// fragment. ok is false for anything that is not in the book.
func (b *Book) resolve(base, ref string) (p, fragment string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || strings.HasPrefix(u.Path, "/") {
		return "", "", false
	}
	if u.Path == "" {
		return base, u.Fragment, true
	}
	p = path.Join(path.Dir(base), u.Path)
	if !safePath(p) {
		return "", "", false
	}
	if b.files[p] == nil {
		// Some books name their files percent-encoded.
		if q := path.Join(path.Dir(base), u.EscapedPath()); safePath(q) && b.files[q] != nil {
			p = q
		}
	}
	return p, u.Fragment, true
}

// Chapters is the length of the reading order.
func (b *Book) Chapters() int { return len(b.spine) }

// pictures and fonts a reader may ask for, by their bytes' declared type.
var resourceTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true, "image/svg+xml": true, "image/avif": true,
	"font/ttf": true, "font/otf": true, "font/woff": true, "font/woff2": true,
}

var fontAliases = map[string]string{
	"application/vnd.ms-opentype": "font/otf", "application/font-sfnt": "font/ttf", "application/x-font-ttf": "font/ttf",
	"application/x-font-truetype": "font/ttf", "application/x-font-opentype": "font/otf", "application/font-woff": "font/woff",
	"application/font-woff2": "font/woff2", "application/x-font-otf": "font/otf", "application/x-font-woff": "font/woff", "image/jpg": "image/jpeg",
}

func (it item) resourceType() string {
	t := strings.ToLower(strings.TrimSpace(it.media))
	if a := fontAliases[t]; a != "" {
		t = a
	}
	if resourceTypes[t] {
		return t
	}
	return ""
}

// Resource returns a picture or a font of the book by its number in the chapters.
func (b *Book) Resource(n int) ([]byte, string, error) {
	if n < 0 || n >= len(b.items) || b.items[n].hidden {
		return nil, "", ErrNotFound
	}
	t := b.items[n].resourceType()
	if t == "" {
		return nil, "", ErrNotFound
	}
	data, err := b.read(b.items[n].path, maxResource)
	return data, t, err
}

// resourceAt gives the number of the picture or font at a path, -1 if there is none.
func (b *Book) resourceAt(p string) int {
	n, ok := b.byPath[p]
	if !ok || b.items[n].hidden || b.items[n].resourceType() == "" || b.files[p] == nil {
		return -1
	}
	return n
}

// Cover returns the cover's bytes: the one declared, else the first picture of the
// first pages.
func (b *Book) Cover() ([]byte, error) {
	if b.coverRef != "" {
		if data, err := b.read(b.coverRef, maxResource); err == nil {
			return data, nil
		}
	}
	for n := 0; n < min(3, len(b.spine)); n++ {
		c, err := b.clean(n, true)
		if err != nil {
			continue
		}
		for _, r := range c.Pictures {
			if data, t, err := b.Resource(r); err == nil && t != "image/svg+xml" {
				return data, nil
			}
		}
	}
	return nil, ErrNotFound
}
