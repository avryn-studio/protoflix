package translate

import (
	"context"
	"slices"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/platform/id"
)

// Problem marks a book's file that is a translation, among those the books give.
const Problem = "translation"

// Shelve gives the books' store with the translations on it: each one done is one more
// EPUB of its book, read, searched and marked as the others are, under the same rights.
func Shelve(s books.Store, tr Store, dir string) books.Store { return &shelved{s, tr, dir} }

type shelved struct {
	books.Store
	tr  Store
	dir string
}

func (s *shelved) Get(ctx context.Context, sc books.Scope, book id.ID) (books.Record, error) {
	r, err := s.Store.Get(ctx, sc, book)
	if err != nil {
		return r, err
	}
	l, err := s.tr.Of(ctx, book)
	if err != nil {
		return r, err
	}
	for _, t := range l {
		if t.Status != Done || !slices.ContainsFunc(r.Files, func(f books.File) bool { return f.ID == t.File }) {
			continue // its original is no longer on the shelf
		}
		r.Files = append(r.Files, books.File{ID: t.ID, Book: book, Library: r.Library, Format: books.EPUB, State: books.Ready, Problem: Problem,
			Size: t.OutSize, ModTime: t.UpdatedAt, Pages: len(t.Outline.Lengths), Outline: t.Outline, RelPath: fileName(t.ID), Root: s.dir})
	}
	if r.Progress != nil && r.Progress.File == nil {
		if r.Progress.File, err = s.tr.Reading(ctx, sc.Account, book); err != nil {
			return r, err
		}
	}
	return r, nil
}

// split tells a translation from a file of the libraries.
func (s *shelved) split(ctx context.Context, book id.ID, file *id.ID) (own, tr *id.ID, err error) {
	if file == nil {
		return nil, nil, nil
	}
	l, err := s.tr.Of(ctx, book)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range l {
		if t.ID == *file {
			return nil, file, nil
		}
	}
	return file, nil, nil
}

func (s *shelved) SetProgress(ctx context.Context, account, book id.ID, p books.Progress, allow func(books.Progress) error) (books.Progress, error) {
	file := p.File
	own, tr, err := s.split(ctx, book, file)
	if err != nil {
		return p, err
	}
	check := allow
	if allow != nil {
		reading, err := s.tr.Reading(ctx, account, book)
		if err != nil {
			return p, err
		}
		check = func(stored books.Progress) error {
			if stored.File == nil {
				stored.File = reading
			}
			return allow(stored)
		}
	}
	p.File = own
	p, err = s.Store.SetProgress(ctx, account, book, p, check)
	p.File = file
	if err != nil {
		return p, err
	}
	return p, s.tr.SetReading(ctx, account, book, tr)
}

func (s *shelved) Bookmarks(ctx context.Context, account, book id.ID) ([]books.Bookmark, error) {
	l, err := s.Store.Bookmarks(ctx, account, book)
	if err != nil {
		return l, err
	}
	in, err := s.tr.Marked(ctx, account, book)
	for i := range l {
		if t, ok := in[l[i].ID]; ok {
			l[i].File = &t
		}
	}
	return l, err
}

func (s *shelved) AddBookmark(ctx context.Context, account, book id.ID, b books.Bookmark, limit int) error {
	own, tr, err := s.split(ctx, book, b.File)
	if err != nil {
		return err
	}
	b.File = own
	if err := s.Store.AddBookmark(ctx, account, book, b, limit); err != nil || tr == nil {
		return err
	}
	return s.tr.Mark(ctx, b.ID, *tr)
}

func (s *shelved) Notes(ctx context.Context, account, book id.ID) ([]books.Note, error) {
	l, err := s.Store.Notes(ctx, account, book)
	if err != nil {
		return l, err
	}
	in, err := s.tr.Noted(ctx, account, book)
	for i := range l {
		if t, ok := in[l[i].ID]; ok {
			l[i].File = &t
		}
	}
	return l, err
}

func (s *shelved) AddNote(ctx context.Context, account, book id.ID, n books.Note, limit int) error {
	own, tr, err := s.split(ctx, book, n.File)
	if err != nil {
		return err
	}
	n.File = own
	if err := s.Store.AddNote(ctx, account, book, n, limit); err != nil || tr == nil {
		return err
	}
	return s.tr.Note(ctx, n.ID, *tr)
}

func (s *shelved) EditNote(ctx context.Context, account, book, note id.ID, color, text *string, now time.Time) (books.Note, error) {
	n, err := s.Store.EditNote(ctx, account, book, note, color, text, now)
	if err != nil || n.File != nil {
		return n, err
	}
	in, err := s.tr.Noted(ctx, account, book)
	if t, ok := in[note]; ok {
		n.File = &t
	}
	return n, err
}

// Forget removes a book: its translations go with it, files included.
func (s *shelved) Forget(ctx context.Context, book id.ID, now time.Time) error {
	l, err := s.tr.Of(ctx, book)
	if err != nil {
		return err
	}
	if err := s.Store.Forget(ctx, book, now); err != nil {
		return err
	}
	for _, t := range l {
		removeFiles(s.dir, t.ID)
	}
	return nil
}
