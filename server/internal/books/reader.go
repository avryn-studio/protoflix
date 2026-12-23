package books

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	_ "image/gif" // a cover may be one
	"image/jpeg"
	_ "image/png" // same
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/books/epub"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// ---------- open books ----------

const (
	maxOpen  = 8
	openIdle = 2 * time.Minute
)

// openBook keeps an EPUB's structure between two chapters. Its file is closed once idle:
// a disk can be unplugged, a file replaced.
type openBook struct {
	key   string
	file  *os.File
	book  *epub.Book
	users int
	gone  bool // closed by the last user
	last  time.Time
}

func openKey(f File) string {
	return hex.EncodeToString(f.ID.Bytes()) + ":" + f.ModTime.String() + ":" + hex.EncodeToString([]byte(f.RelPath))
}

func (s *Service) acquire(f File) (*openBook, error) {
	key := openKey(f)
	s.mu.Lock()
	if o := s.open[key]; o != nil {
		o.users++
		s.mu.Unlock()
		return o, nil
	}
	s.mu.Unlock()
	file, err := openFile(f)
	if err != nil {
		return nil, err
	}
	st, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, ErrUnavailable
	}
	b, err := epub.Open(file, st.Size())
	if err != nil {
		file.Close()
		return nil, readError(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.open[key]; o != nil { // opened meanwhile
		file.Close()
		o.users++
		return o, nil
	}
	o := &openBook{key: key, file: file, book: b, users: 1}
	s.open[key] = o
	for len(s.open) > maxOpen {
		var oldest *openBook
		for _, x := range s.open {
			if x.users == 0 && (oldest == nil || x.last.Before(oldest.last)) {
				oldest = x
			}
		}
		if oldest == nil {
			break
		}
		s.drop(oldest)
	}
	return o, nil
}

// drop forgets an open book; mu is held.
func (s *Service) drop(o *openBook) {
	delete(s.open, o.key)
	o.gone = true
	if o.users == 0 {
		o.file.Close()
	}
}

func (s *Service) release(o *openBook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o.users--
	o.last = time.Now()
	if o.users > 0 {
		return
	}
	if o.gone {
		o.file.Close()
		return
	}
	at := o.last
	time.AfterFunc(openIdle, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !o.gone && o.users == 0 && o.last.Equal(at) {
			s.drop(o)
		}
	})
}

func (s *Service) closeFile(file id.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, o := range s.open {
		if strings.HasPrefix(key, hex.EncodeToString(file.Bytes())+":") {
			s.drop(o)
		}
	}
}

// Close closes every open book.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.open {
		s.drop(o)
	}
}

func readError(err error) error {
	if _, ok := errors.AsType[*epub.ProtectedError](err); ok {
		return ErrProtected
	}
	switch {
	case errors.Is(err, epub.ErrNotFound):
		return ErrNotFound
	case ioFault(err):
		return ErrUnavailable
	case errors.Is(err, epub.ErrInvalid), errors.Is(err, epub.ErrTooLarge):
		return ErrUnreadable
	}
	return err
}

func openFile(f File) (*os.File, error) {
	root, err := storage.OpenRoot(f.Root)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer root.Close()
	file, err := root.Open(f.RelPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	return file, nil
}

func removeFile(f File) error {
	root, err := storage.OpenRoot(f.Root)
	if err != nil {
		return ErrUnavailable
	}
	defer root.Close()
	if err := root.Remove(f.RelPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Service) epub(ctx context.Context, p identity.Principal, book, file id.ID) (*openBook, File, error) {
	f, err := s.file(ctx, p, book, file)
	if err != nil {
		return nil, f, err
	}
	if f.Format != EPUB {
		return nil, f, ErrNotFound
	}
	o, err := s.acquire(f)
	return o, f, err
}

// Chapter gives a cleaned chapter of an EPUB.
func (s *Service) Chapter(ctx context.Context, p identity.Principal, book, file id.ID, n int) (epub.Chapter, error) {
	o, _, err := s.epub(ctx, p, book, file)
	if err != nil {
		return epub.Chapter{}, err
	}
	defer s.release(o)
	done, err := s.reading(ctx)
	if err != nil {
		return epub.Chapter{}, err
	}
	defer done()
	c, err := o.book.Chapter(n)
	if err != nil {
		return c, readError(err)
	}
	return c, nil
}

// Resource gives a picture or a font of an EPUB.
func (s *Service) Resource(ctx context.Context, p identity.Principal, book, file id.ID, n int) ([]byte, string, error) {
	o, _, err := s.epub(ctx, p, book, file)
	if err != nil {
		return nil, "", err
	}
	defer s.release(o)
	done, err := s.reading(ctx)
	if err != nil {
		return nil, "", err
	}
	defer done()
	data, t, err := o.book.Resource(n)
	if err != nil {
		return nil, "", readError(err)
	}
	return data, t, nil
}

// maxHits of a search in a book.
const maxHits = 200

// Search finds a text in an EPUB.
func (s *Service) Search(ctx context.Context, p identity.Principal, book, file id.ID, q string) ([]epub.Hit, bool, error) {
	if q = clean(q); utf8.RuneCountInString(q) < 2 || utf8.RuneCountInString(q) > 200 {
		return nil, false, invalid("q: 2 to 200 characters")
	}
	o, _, err := s.epub(ctx, p, book, file)
	if err != nil {
		return nil, false, err
	}
	defer s.release(o)
	if !s.heavyWork(ctx) {
		return nil, false, ctx.Err()
	}
	defer func() { <-s.heavy }()
	hits, more, err := o.book.Search(ctx, q, maxHits)
	if err != nil {
		return nil, false, readError(err)
	}
	return hits, more, nil
}

func (s *Service) heavyWork(ctx context.Context) bool {
	select {
	case s.heavy <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// reading takes a place among those that open a chapter or a picture: each may weigh
// tens of megabytes once decompressed, and a page asks for many at once.
func (s *Service) reading(ctx context.Context) (done func(), err error) {
	select {
	case s.reads <- struct{}{}:
		return func() { <-s.reads }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Content describes an EPUB's file for its reader.
func (s *Service) Content(ctx context.Context, p identity.Principal, book, file id.ID) (File, error) {
	return s.file(ctx, p, book, file)
}

// OpenFile gives a file as it is, for a PDF or an application. The caller closes it.
func (s *Service) OpenFile(ctx context.Context, p identity.Principal, book, file id.ID) (*os.File, File, error) {
	f, err := s.file(ctx, p, book, file)
	if err != nil {
		return nil, f, err
	}
	r, err := openFile(f)
	return r, f, err
}

// ---------- covers ----------

const (
	maxPicture  = 32 << 20
	maxPixels   = 40_000_000
	coverWidth  = 480
	coverHeight = 960
)

// shrink checks a picture and makes the small JPEG that is shown: what a book or a
// browser sends is never served as it came. WebP, which Go does not decode, is refused.
func (s *Service) shrink(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) > maxPicture {
		return nil, ErrBadPicture
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 16 || cfg.Height < 16 || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrBadPicture
	}
	if !s.heavyWork(ctx) {
		return nil, ctx.Err()
	}
	defer func() { <-s.heavy }()
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBadPicture
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, resized(src), &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// resized averages up to 16 points of the source per point: enough for a cover.
func resized(src image.Image) image.Image {
	b := src.Bounds()
	scale := min(1, float64(coverWidth)/float64(b.Dx()), float64(coverHeight)/float64(b.Dy()))
	w, h := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
	n := 4
	if scale == 1 {
		n = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var r, g, bl uint32
			for j := range n {
				for i := range n {
					sx := b.Min.X + min(b.Dx()-1, (x*n+i)*b.Dx()/(w*n))
					sy := b.Min.Y + min(b.Dy()-1, (y*n+j)*b.Dy()/(h*n))
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, bl = r+cr+0xFFFF-ca, g+cg+0xFFFF-ca, bl+cb+0xFFFF-ca // over white
				}
			}
			d := uint32(n * n * 257)
			dst.SetRGBA(x, y, color.RGBA{uint8(r / d), uint8(g / d), uint8(bl / d), 255})
		}
	}
	return dst
}

func (s *Service) coverPath(file id.ID) string {
	return filepath.Join(s.o.CacheDir, "books", hex.EncodeToString(file.Bytes())+".jpg")
}

func (s *Service) cacheCover(file id.ID, img []byte) error {
	name := s.coverPath(file)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	// A name of its own: two requests may make the same cover at once.
	tmp, err := os.CreateTemp(filepath.Dir(name), "cover-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(img)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), name)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// Cover gives a book's cover.
func (s *Service) Cover(ctx context.Context, p identity.Principal, book id.ID) ([]byte, error) {
	r, err := s.Get(ctx, p, book)
	if err != nil {
		return nil, err
	}
	switch r.CoverSource {
	case "":
		return nil, ErrNotFound
	case "manual", "page":
		_, img, err := s.store.Cover(ctx, book)
		return img, err
	}
	for _, f := range r.Files {
		if f.CoverAt == 0 {
			continue
		}
		if img, err := os.ReadFile(s.coverPath(f.ID)); err == nil {
			return img, nil
		}
		// The cache was emptied: made again from the file.
		if img, err := s.remakeCover(ctx, f); err == nil {
			return img, nil
		}
	}
	return nil, ErrNotFound
}

// remakeCover reads a file's cover again, and nothing else: looking at a cover changes
// nothing of the book.
func (s *Service) remakeCover(ctx context.Context, f File) ([]byte, error) {
	done, err := s.reading(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	root, err := storage.OpenRoot(f.Root)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer root.Close()
	file, err := root.Open(f.RelPath)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer file.Close()
	got, err := s.read(&f, file)
	if err != nil {
		return nil, err
	}
	s.beside(root, f, &got)
	img, err := s.shrink(ctx, got.cover)
	if err != nil {
		return nil, err
	}
	if err := s.cacheCover(f.ID, img); err != nil {
		s.o.Logger.WarnContext(ctx, "book cover not kept", slog.Any("error", err))
	}
	return img, nil
}

// SetCover replaces the cover. source: manual, or page for the first page of a PDF as
// the browser of someone who may edit it drew it, never over another cover.
func (s *Service) SetCover(ctx context.Context, p identity.Principal, book id.ID, source string, data []byte) (Record, error) {
	r, err := s.editable(ctx, p, book)
	if err != nil {
		return r, err
	}
	if source != "manual" && source != "page" {
		return r, invalid("source: manual or page")
	}
	if source == "page" && r.CoverSource != "" {
		return r, nil
	}
	if t := http.DetectContentType(data); t != "image/jpeg" && t != "image/png" && t != "image/gif" {
		return r, ErrBadPicture
	}
	img, err := s.shrink(ctx, data)
	if err != nil {
		return r, err
	}
	if err := s.store.SetCover(ctx, book, source, img, s.now()); err != nil {
		return r, err
	}
	s.o.Changed(r.Library)
	return s.Get(ctx, p, book)
}

// ResetCover gives back the file's own cover.
func (s *Service) ResetCover(ctx context.Context, p identity.Principal, book id.ID) (Record, error) {
	r, err := s.editable(ctx, p, book)
	if err != nil {
		return r, err
	}
	if err := s.store.DeleteCover(ctx, book, "manual"); err != nil {
		return r, err
	}
	s.o.Changed(r.Library)
	return s.Get(ctx, p, book)
}
