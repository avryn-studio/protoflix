package books

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"protoflix/server/internal/books/epub"
	"protoflix/server/internal/books/pdfinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// ParserVersion: files read by an older one are read again at the next scan.
const ParserVersion = 1*100 + epub.SanitizerVersion

// Counters of an indexing.
type Counters struct {
	Read       int `json:"read"`
	Protected  int `json:"protected"`
	Unreadable int `json:"unreadable"`
	Errors     int `json:"errors"`
}

// Claim takes the books among the files a scan just recorded.
func (s *Service) Claim(ctx context.Context, source id.ID) (int, error) {
	return s.store.Claim(ctx, source, ParserVersion, s.now())
}

// Index reads the pending books of a source.
func (s *Service) Index(ctx context.Context, source id.ID, progress func(done int)) (Counters, error) {
	var c Counters
	after := id.Nil
	for {
		files, err := s.store.PendingFiles(ctx, source, after, 50)
		if err == nil && len(files) == 0 {
			s.sweepCovers(ctx)
		}
		if err != nil || len(files) == 0 {
			return c, err
		}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return c, err
			}
			after = f.ID
			switch state, err := s.indexFile(ctx, f); {
			case errors.Is(err, errIO):
				c.Errors++ // still pending: read again after the next scan
				s.o.Logger.WarnContext(ctx, "book not read", slog.String("file_id", id.Encode(id.File, f.ID)), slog.Any("error", err))
				continue
			case err != nil:
				return c, err
			case state == Protected:
				c.Protected++
			case state == Unreadable:
				c.Unreadable++
			}
			c.Read++
			if progress != nil {
				progress(c.Read)
			}
			if c.Read%20 == 0 {
				s.o.Changed(f.Library)
			}
		}
	}
}

// sweepCovers removes the covers kept for files that are gone: a private space emptied or an account
// deleted leaves none in the cache (audit 2026-12).
func (s *Service) sweepCovers(ctx context.Context) {
	dir := filepath.Join(s.o.CacheDir, "books")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // no cover yet
	}
	for some := range slices.Chunk(entries, 500) {
		ids := make([]id.ID, 0, len(some))
		for _, e := range some {
			raw, err := hex.DecodeString(strings.TrimSuffix(e.Name(), ".jpg"))
			if err != nil {
				continue // one being written
			}
			if file, err := id.FromBytes(raw); err == nil {
				ids = append(ids, file)
			}
		}
		gone, err := s.store.Gone(ctx, ids)
		if err != nil {
			s.o.Logger.WarnContext(ctx, "book covers not swept", slog.Any("error", err))
			return
		}
		for _, file := range gone {
			_ = os.Remove(s.coverPath(file))
		}
	}
}

func (s *Service) reread(ctx context.Context, book id.ID) {
	files, err := s.store.FilesOf(ctx, book)
	if err != nil {
		return
	}
	for _, f := range files {
		if _, err := s.indexFile(ctx, f); err != nil {
			s.o.Logger.WarnContext(ctx, "book not read again", slog.Any("error", err))
		}
	}
}

// found is what was read of a file.
type found struct {
	meta  epub.Metadata
	rank  int
	cover []byte
}

func (s *Service) indexFile(ctx context.Context, f File) (state string, err error) {
	s.closeFile(f.ID)
	root, err := storage.OpenRoot(f.Root)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errIO, err)
	}
	defer root.Close()
	file, err := root.Open(f.RelPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errIO, err)
	}
	defer file.Close()
	got, err := s.read(&f, file)
	if err != nil {
		return "", err
	}
	s.beside(root, f, &got)
	if got.meta.Title == "" {
		got.meta.Title, got.rank = titleOf(f.RelPath), 0
	}
	f.CoverAt = 0
	if len(got.cover) > 0 {
		if img, err := s.shrink(ctx, got.cover); err == nil && s.cacheCover(f.ID, img) == nil {
			f.CoverAt = s.now().UnixMilli()
		}
	}
	if f.Book, err = s.attach(ctx, f, got); err != nil {
		return "", err
	}
	return f.State, s.store.SaveFile(ctx, f, ParserVersion)
}

// ioFault tells a disk that fails from a file that is broken.
func ioFault(err error) bool {
	_, ok := errors.AsType[*fs.PathError](err)
	return ok
}

func (s *Service) read(f *File, r *os.File) (got found, err error) {
	f.State, f.Problem, f.Pages, f.Outline = Ready, "", 0, Outline{}
	unreadable := func(err error) (found, error) {
		if ioFault(err) {
			return got, fmt.Errorf("%w: %w", errIO, err)
		}
		f.State, f.Problem = Unreadable, "invalid"
		if errors.Is(err, epub.ErrTooLarge) {
			f.Problem = "too_large"
		}
		return got, nil
	}
	st, err := r.Stat()
	if err != nil {
		return got, fmt.Errorf("%w: %w", errIO, err)
	}
	if f.Format == PDF {
		info, err := pdfinfo.Read(r, st.Size())
		if p, ok := errors.AsType[*pdfinfo.ProtectedError](err); ok {
			f.State, f.Problem = Protected, p.Scheme
			return got, nil
		}
		if err != nil {
			return unreadable(err)
		}
		f.Pages = info.Pages
		if info.Encrypted {
			f.Problem = "password"
		}
		if !junkTitle(info.Title, f.RelPath) {
			got.meta.Title, got.rank = info.Title, 1
			if info.Author != "" {
				got.meta.Authors = splitAuthors(info.Author)
			}
		}
		got.cover = info.Cover
		return got, nil
	}
	b, err := epub.Open(r, st.Size())
	if p, ok := errors.AsType[*epub.ProtectedError](err); ok {
		f.State, f.Problem = Protected, p.Scheme
		if p.Meta.Title != "" {
			got.meta, got.rank = p.Meta, 1
		}
		return got, nil
	}
	if err != nil {
		return unreadable(err)
	}
	o, err := b.Outline()
	if err != nil {
		return unreadable(err)
	}
	f.Pages = b.Chapters()
	f.Outline = Outline{Lengths: o.Lengths, TOC: o.TOC, RTL: b.RTL, Fixed: b.Fixed}
	got.meta, got.rank = b.Meta, 2
	if got.cover, err = b.Cover(); err != nil {
		got.cover = nil
	}
	return got, nil
}

// beside reads what Calibre leaves next to a book: its OPF and its cover. A folder of
// several works has none, or one that would be wrong for all but one.
func (s *Service) beside(root *storage.Root, f File, got *found) {
	dir := path.Dir(f.RelPath)
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return
	}
	stems, cover, opf := map[string]bool{}, "", ""
	stem := strings.TrimSuffix(path.Base(f.RelPath), path.Ext(f.RelPath))
	for _, e := range entries {
		low := strings.ToLower(e.Name())
		switch {
		case FormatOf(low) != "":
			stems[strings.TrimSuffix(low, path.Ext(low))] = true
		case low == "metadata.opf" || low == strings.ToLower(stem)+".opf":
			opf = e.Name()
		case low == "cover.jpg" || low == strings.ToLower(stem)+".jpg":
			cover = e.Name()
		}
	}
	if len(stems) > 1 {
		if strings.EqualFold(opf, "metadata.opf") {
			opf = ""
		}
		if strings.EqualFold(cover, "cover.jpg") {
			cover = ""
		}
	}
	if opf != "" {
		if r, err := root.Open(path.Join(dir, opf)); err == nil {
			m, err := epub.ParseOPF(r)
			r.Close()
			if err == nil && m.Title != "" {
				got.meta, got.rank = m, 2
			}
		}
	}
	if cover != "" {
		if r, err := root.Open(path.Join(dir, cover)); err == nil {
			data, err := io.ReadAll(io.LimitReader(r, maxPicture+1))
			r.Close()
			if err == nil && len(data) <= maxPicture && bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
				got.cover = data
			}
		}
	}
}

// titleOf makes a title of a file's name.
func titleOf(rel string) string {
	t := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	if !strings.Contains(t, " ") {
		t = strings.NewReplacer("_", " ", ".", " ").Replace(t)
	}
	if t = clean(t); t == "" {
		t = path.Base(rel)
	}
	if utf8.RuneCountInString(t) > 300 {
		t = string([]rune(t)[:300])
	}
	return t
}

// junkTitle: programs write anything in a PDF's title.
func junkTitle(t, rel string) bool {
	low := strings.ToLower(t)
	if len([]rune(t)) < 2 || strings.HasPrefix(low, "microsoft word") || strings.HasPrefix(low, "untitled") || strings.HasPrefix(low, "sans titre") || strings.HasPrefix(low, "document") {
		return true
	}
	switch path.Ext(low) {
	case ".doc", ".docx", ".pdf", ".indd", ".qxd", ".tex", ".dvi", ".rtf", ".odt", ".html", ".htm", ".ps":
		return true
	}
	return Fold(t) == Fold(titleOf(rel)) && !strings.Contains(t, " ")
}

func splitAuthors(s string) []epub.Author {
	var out []epub.Author
	for _, a := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '&' }) {
		if a = clean(a); a != "" && len(out) < 20 {
			out = append(out, epub.Author{Name: a})
		}
	}
	return out
}

func keyOf(m epub.Metadata, rel string) string {
	if len(m.Authors) == 0 {
		return "file:" + strings.ToLower(strings.TrimSuffix(rel, path.Ext(rel)))
	}
	lang, _, _ := strings.Cut(strings.ToLower(m.Language), "-")
	key := Fold(m.Title) + "|" + author(m.Authors[0].Name, "").Key + "|" + lang
	if m.SeriesIndex != nil {
		// The volumes of a comic often share one title: each is a book of its own.
		key += "|" + strconv.FormatFloat(*m.SeriesIndex, 'f', -1, 64)
	}
	return key
}

// attach finds the book a file belongs to, or makes it, and brings it what the file
// says when it says better.
func (s *Service) attach(ctx context.Context, f File, got found) (id.ID, error) {
	key := keyOf(got.meta, f.RelPath)
	book, err := s.store.BookBeside(ctx, f)
	if errors.Is(err, ErrNotFound) {
		book, err = s.store.BookByKey(ctx, f.Library, key)
	}
	if errors.Is(err, ErrNotFound) && f.Book != id.Nil {
		// A file replaced: its book follows it, with where one was, unless others share it.
		shared, serr := s.store.Shared(ctx, f.Book, f.ID)
		if serr != nil {
			return id.Nil, serr
		}
		if !shared {
			book, err = f.Book, nil
		}
	}
	now := s.now()
	if errors.Is(err, ErrNotFound) {
		r := Record{ID: id.New(), Library: f.Library, MatchKey: key, AddedAt: now, UpdatedAt: now}
		r.apply(got)
		return r.ID, s.store.Save(ctx, r, true)
	}
	if err != nil {
		return id.Nil, err
	}
	r, err := s.store.Record(ctx, book)
	if err != nil {
		return id.Nil, err
	}
	if got.rank >= r.MetaRank || book == f.Book {
		if key != r.MatchKey {
			if _, err := s.store.BookByKey(ctx, f.Library, key); errors.Is(err, ErrNotFound) {
				r.MatchKey = key
			}
		}
		if got.rank >= r.MetaRank {
			r.apply(got)
			r.UpdatedAt = now
		}
		return book, s.store.Save(ctx, r, false)
	}
	return book, nil
}

// apply takes what a file says, but for what was corrected by hand.
func (r *Record) apply(got found) {
	free := func(field string) bool { return !slices.Contains(r.Locked, field) }
	m := got.meta
	r.MetaRank = got.rank
	if free("title") {
		r.Title = m.Title
	}
	if free("authors") {
		r.Authors = nil
		for _, a := range m.Authors {
			if x := author(a.Name, a.SortName); !slices.ContainsFunc(r.Authors, func(o Author) bool { return o.Key == x.Key }) {
				r.Authors = append(r.Authors, x)
			}
		}
	}
	if free("series") {
		r.Series, r.SeriesIndex = m.Series, m.SeriesIndex
	}
	if free("language") {
		r.Language = m.Language
	}
	if free("publisher") {
		r.Publisher = m.Publisher
	}
	if free("published") {
		if r.Published = m.Published; !validDate(r.Published) {
			r.Published = r.Published[:min(4, len(r.Published))]
		}
	}
	if free("isbn") {
		r.ISBN = m.ISBN
	}
	if free("synopsis") {
		r.Synopsis = m.Synopsis
	}
	if free("subjects") {
		r.Subjects = m.Subjects
	}
}

// CheckFile says whether a file sent is the book its name says. A protected one is: it
// is kept, and shown as such.
func CheckFile(name, file string) (known bool, err error) {
	format := FormatOf(name)
	if format == "" {
		return false, nil
	}
	r, err := os.Open(file)
	if err != nil {
		return true, err
	}
	defer r.Close()
	st, err := r.Stat()
	if err != nil {
		return true, err
	}
	if format == PDF {
		_, err = pdfinfo.Read(r, st.Size())
	} else {
		_, err = epub.Open(r, st.Size())
	}
	if _, locked := errors.AsType[*pdfinfo.ProtectedError](err); locked {
		return true, nil
	}
	if _, locked := errors.AsType[*epub.ProtectedError](err); locked {
		return true, nil
	}
	return true, err
}
