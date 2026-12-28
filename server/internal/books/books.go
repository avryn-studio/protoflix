// Package books is the reading of books: EPUB and PDF files of the libraries, their
// records, where each account stands and its bookmarks (ADR 0073).
//
// Books are no media items: nothing of playback, metadata providers or links between
// servers knows of them, so nothing there can leak or break one. Their files are those
// of the scanner. Rights are those of the libraries: what an account may not see does
// not exist for it, a book of unknown age is hidden under an age limit, and a private
// space is its owner's alone.
package books

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"protoflix/server/internal/books/epub"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Error is a refusal with a stable code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

// Refusals.
var (
	ErrNotFound    = &Error{"not_found", 404, "book not found"}
	ErrForbidden   = &Error{"forbidden", 403, "not allowed"}
	ErrProtected   = &Error{"book_protected", 409, "this book is locked by its seller: ProtoFlix cannot open it"}
	ErrUnreadable  = &Error{"book_unreadable", 422, "this file cannot be read as a book"}
	ErrUnavailable = &Error{"source_unavailable", 503, "the disk or share holding this file does not answer"}
	ErrBadPicture  = &Error{"validation_failed", 422, "a JPEG, PNG or GIF picture is required, of a reasonable size"}
	ErrNeedConfirm = &Error{"confirmation_required", 428, "deleting needs X-Confirm-Delete: item"}
	ErrTooMany     = &Error{"too_many_bookmarks", 409, "too many bookmarks in this book"}
	ErrTooManyNote = &Error{"too_many_notes", 409, "too many highlights in this book"}
)

func invalid(msg string) error { return &Error{"validation_failed", 422, msg} }

// Formats.
const (
	EPUB = "epub"
	PDF  = "pdf"
)

// FormatOf gives the format of a file by its name, "" when it is no book.
func FormatOf(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".epub":
		return EPUB
	case ".pdf":
		return PDF
	}
	return ""
}

// States of a file.
const (
	Pending    = "pending"
	Ready      = "ready"
	Protected  = "protected"
	Unreadable = "unreadable"
)

// Author of a book.
type Author struct {
	Name     string
	SortName string
	Key      string
}

// File is one of a book's files.
type File struct {
	ID       id.ID
	Book     id.ID
	Library  id.ID
	Format   string
	State    string
	Problem  string
	Size     int64
	ModTime  time.Time
	Pages    int
	Outline  Outline
	CoverAt  int64
	RelPath  string
	Root     string
	Presence string
}

// Outline is what is kept of an EPUB's structure.
type Outline struct {
	Lengths []int        `json:"lengths,omitempty"`
	TOC     []epub.Place `json:"toc,omitempty"`
	RTL     bool         `json:"rtl,omitempty"`
	Fixed   bool         `json:"fixed,omitempty"`
}

// Record is what is known of a book.
type Record struct {
	ID          id.ID
	Library     id.ID
	MatchKey    string
	MetaRank    int
	Title       string
	Authors     []Author
	Series      string
	SeriesIndex *float64
	Language    string
	Publisher   string
	Published   string
	ISBN        string
	Synopsis    string
	Subjects    []string
	AgeMin      *int
	Locked      []string
	AddedAt     time.Time
	UpdatedAt   time.Time

	Files    []File
	Progress *Progress
	// CoverSource and CoverVersion: manual, page or file; "" when there is none.
	CoverSource  string
	CoverVersion int64
}

// Progress is where an account stands in a book.
type Progress struct {
	File      *id.ID
	Place     int // chapter or page, from 0
	Offset    int // in the chapter's text, UTF-16 units
	Percent   float64
	Finished  bool
	UpdatedAt time.Time
}

// ReadDay is the time read on a day.
type ReadDay struct {
	Day     string
	Seconds int
}

// ReadingTime is what an account read lately.
type ReadingTime struct {
	Days     []ReadDay // those with something read, oldest first
	Finished int       // books finished since Since
	Goal     int       // minutes a day; 0: none
}

// Bookmark is a place an account marked.
type Bookmark struct {
	ID        id.ID
	File      *id.ID
	Place     int
	Offset    int
	Percent   float64
	Label     string
	CreatedAt time.Time
}

// Note is a passage an account highlighted, with what it wrote about it, if anything.
type Note struct {
	ID        id.ID
	File      *id.ID
	Place     int
	Offset    int
	Length    int // UTF-16 units, as Offset
	Percent   float64
	Color     string // one of NoteColors
	Quote     string
	Text      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NoteColors are those of a highlight.
var NoteColors = []string{"yellow", "green", "blue", "pink"}

// Scope is what an account may see.
type Scope struct {
	Account   id.ID
	Libraries []id.ID
	AgeLimit  int64 // 99: none
}

// Query of a list.
type Query struct {
	Sort    string // title, added, author, series
	Author  string
	Series  string
	Library *id.ID
	Text    string
	// State keeps the books being read, finished, or never opened.
	State  string
	Limit  int
	Offset int
}

// Group is an author or a series, with its number of books.
type Group struct {
	Key, Name string
	Author    string // of a series
	Books     int
	Finished  int
	Covers    []id.ID // the first books
}

// Store keeps the books.
type Store interface {
	// Claim takes the books among the files of a source: they wait to be read here, and
	// neither the video analysis nor the identification sees them.
	Claim(ctx context.Context, source id.ID, version int, now time.Time) (int, error)
	// PendingFiles lists files to read, past the id given, oldest id first.
	PendingFiles(ctx context.Context, source, after id.ID, limit int) ([]File, error)
	// FilesOf reads files of a book, whatever their state (jobs and corrections).
	FilesOf(ctx context.Context, book id.ID) ([]File, error)
	// SaveFile records what was read of a file, and its book when it has one.
	SaveFile(ctx context.Context, f File, version int) error
	// BookBeside finds the book of another file of the same folder and name.
	BookBeside(ctx context.Context, f File) (id.ID, error)
	// Gone tells which of these files are no longer known.
	Gone(ctx context.Context, files []id.ID) ([]id.ID, error)
	BookByKey(ctx context.Context, library id.ID, key string) (id.ID, error)
	// Shared says whether files other than this one belong to the book.
	Shared(ctx context.Context, book, file id.ID) (bool, error)
	// Record reads a book without any check of rights: jobs and corrections.
	Record(ctx context.Context, book id.ID) (Record, error)
	Save(ctx context.Context, r Record, create bool) error

	Get(ctx context.Context, s Scope, book id.ID) (Record, error)
	List(ctx context.Context, s Scope, q Query) ([]Record, int, error)
	Reading(ctx context.Context, s Scope, limit int) ([]Record, error)
	Authors(ctx context.Context, s Scope, q Query) ([]Group, int, error)
	Series(ctx context.Context, s Scope, q Query) ([]Group, int, error)

	// SetProgress keeps a place, and gives it back as kept: dated after the one it
	// replaces. allow, when given, sees that one first and may refuse.
	SetProgress(ctx context.Context, account, book id.ID, p Progress, allow func(stored Progress) error) (Progress, error)
	ClearProgress(ctx context.Context, account, book id.ID) error
	AddTime(ctx context.Context, account, book id.ID, d ReadDay) error
	// ReadingTime adds up the days from one on; of one book, or of all.
	ReadingTime(ctx context.Context, account id.ID, book *id.ID, from string, finishedSince time.Time) (ReadingTime, error)
	SetGoal(ctx context.Context, account id.ID, minutes int) error
	Bookmarks(ctx context.Context, account, book id.ID) ([]Bookmark, error)
	AddBookmark(ctx context.Context, account, book id.ID, b Bookmark, limit int) error
	DeleteBookmark(ctx context.Context, account, book, bookmark id.ID) error
	Notes(ctx context.Context, account, book id.ID) ([]Note, error)
	AddNote(ctx context.Context, account, book id.ID, n Note, limit int) error
	// EditNote changes what is given of one, and gives it back.
	EditNote(ctx context.Context, account, book, note id.ID, color, text *string, now time.Time) (Note, error)
	DeleteNote(ctx context.Context, account, book, note id.ID) error

	Cover(ctx context.Context, book id.ID) (source string, image []byte, err error)
	SetCover(ctx context.Context, book id.ID, source string, image []byte, now time.Time) error
	DeleteCover(ctx context.Context, book id.ID, source string) error

	// Forget removes a book and marks its files deleted.
	Forget(ctx context.Context, book id.ID, now time.Time) error
}

// Options of a Service.
type Options struct {
	// Visible lists the libraries an account may read.
	Visible func(ctx context.Context, p identity.Principal) ([]id.ID, error)
	// Private is an account's own library, if it has one.
	Private func(ctx context.Context, p identity.Principal) (id.ID, bool)
	// Changed tells the clients that a library changed.
	Changed  func(library id.ID)
	CacheDir string
	Now      func() time.Time
	Logger   *slog.Logger
}

// Service reads books.
type Service struct {
	store Store
	o     Options

	mu   sync.Mutex
	open map[string]*openBook
	// heavy bounds what decodes pictures or reads a whole book at once.
	heavy chan struct{}
	// reads bounds the chapters and pictures opened at once.
	reads chan struct{}
}

// New returns a Service.
func New(store Store, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Changed == nil {
		o.Changed = func(id.ID) {}
	}
	return &Service{store: store, o: o, open: map[string]*openBook{}, heavy: make(chan struct{}, 2), reads: make(chan struct{}, 4)}
}

func (s *Service) now() time.Time { return s.o.Now().UTC().Truncate(time.Millisecond) }

func ageLimit(limit string) int64 {
	switch limit {
	case "all":
		return 0
	case "10":
		return 10
	case "12":
		return 12
	case "16":
		return 16
	}
	return 99
}

// scope of an account: every library it may read, its own included.
func (s *Service) scope(ctx context.Context, p identity.Principal) (Scope, error) {
	libs, err := s.o.Visible(ctx, p)
	return Scope{Account: p.AccountID, Libraries: libs, AgeLimit: ageLimit(string(p.Policy.AgeLimit))}, err
}

// shelf is the scope of the lists: the account's own space stays apart, unless it is
// the library asked for.
func (s *Service) shelf(ctx context.Context, p identity.Principal, library *id.ID) (Scope, error) {
	sc, err := s.scope(ctx, p)
	if err != nil {
		return sc, err
	}
	if library != nil {
		if !slices.Contains(sc.Libraries, *library) {
			return sc, ErrNotFound
		}
		sc.Libraries = []id.ID{*library}
		return sc, nil
	}
	if s.o.Private != nil {
		if own, ok := s.o.Private(ctx, p); ok {
			sc.Libraries = slices.DeleteFunc(slices.Clone(sc.Libraries), func(l id.ID) bool { return l == own })
		}
	}
	return sc, nil
}

// List lists books, and says how many there are.
func (s *Service) List(ctx context.Context, p identity.Principal, q Query) ([]Record, int, error) {
	if q.Sort == "" {
		q.Sort = "title"
	}
	if !slices.Contains([]string{"title", "added", "author", "series"}, q.Sort) {
		return nil, 0, invalid("sort: title, added, author or series")
	}
	if !slices.Contains([]string{"", "reading", "finished", "unread"}, q.State) {
		return nil, 0, invalid("state: reading, finished or unread")
	}
	if utf8.RuneCountInString(q.Text) > 200 {
		return nil, 0, invalid("q: 200 characters at most")
	}
	if q.Limit <= 0 {
		q.Limit = 60
	}
	sc, err := s.shelf(ctx, p, q.Library)
	if err != nil {
		return nil, 0, err
	}
	return s.store.List(ctx, sc, q)
}

// Reading lists the books being read, the latest first.
func (s *Service) Reading(ctx context.Context, p identity.Principal, limit int) ([]Record, error) {
	if limit <= 0 {
		limit = 20
	}
	sc, err := s.shelf(ctx, p, nil)
	if err != nil {
		return nil, err
	}
	return s.store.Reading(ctx, sc, limit)
}

// Authors lists the authors.
func (s *Service) Authors(ctx context.Context, p identity.Principal, q Query) ([]Group, int, error) {
	return s.groups(ctx, p, q, s.store.Authors)
}

// Series lists the series.
func (s *Service) Series(ctx context.Context, p identity.Principal, q Query) ([]Group, int, error) {
	return s.groups(ctx, p, q, s.store.Series)
}

func (s *Service) groups(ctx context.Context, p identity.Principal, q Query, list func(context.Context, Scope, Query) ([]Group, int, error)) ([]Group, int, error) {
	if q.Limit <= 0 {
		q.Limit = 100
	}
	sc, err := s.shelf(ctx, p, q.Library)
	if err != nil {
		return nil, 0, err
	}
	return list(ctx, sc, q)
}

// Get reads a book the account may see.
func (s *Service) Get(ctx context.Context, p identity.Principal, book id.ID) (Record, error) {
	sc, err := s.scope(ctx, p)
	if err != nil {
		return Record{}, err
	}
	return s.store.Get(ctx, sc, book)
}

// MayEdit says who corrects a book: an administrator, or the owner of the space.
func (s *Service) MayEdit(ctx context.Context, p identity.Principal, r Record) bool {
	return p.IsAdmin() || s.IsOwn(ctx, p, r)
}

// IsOwn says whether a book is of the account's own space.
func (s *Service) IsOwn(ctx context.Context, p identity.Principal, r Record) bool {
	if s.o.Private == nil {
		return false
	}
	own, ok := s.o.Private(ctx, p)
	return ok && own == r.Library
}

func (s *Service) editable(ctx context.Context, p identity.Principal, book id.ID) (Record, error) {
	r, err := s.Get(ctx, p, book)
	if err != nil {
		return r, err
	}
	if !s.MayEdit(ctx, p, r) {
		return r, ErrForbidden
	}
	return r, nil
}

// file gives a readable file of a book, checked against the account's rights.
func (s *Service) file(ctx context.Context, p identity.Principal, book, file id.ID) (File, error) {
	r, err := s.Get(ctx, p, book)
	if err != nil {
		return File{}, err
	}
	for _, f := range r.Files {
		if f.ID != file {
			continue
		}
		switch f.State {
		case Ready:
			return f, nil
		case Protected:
			return f, ErrProtected
		case Unreadable:
			return f, ErrUnreadable
		}
	}
	return File{}, ErrNotFound
}

// ---------- where an account stands ----------

const maxBookmarks = 500

func checkPlace(place, offset int, percent float64) error {
	if place < 0 || place > 1<<30 || offset < 0 || offset > 1<<30 || math.IsNaN(percent) || percent < 0 || percent > 1 {
		return invalid("place and offset are whole numbers from 0, percent between 0 and 1")
	}
	return nil
}

// FurtherError refuses a place: the account read further meanwhile, on another device.
type FurtherError struct{ At Progress }

func (e *FurtherError) Error() string     { return "this book was read further on another device" }
func (e *FurtherError) ErrorCode() string { return "book_further" }
func (e *FurtherError) HTTPStatus() int   { return 409 }

// beyond says whether p is further in the book than o. Places compare within one file
// only; from an edition to another, how much of the book was read does.
func (p Progress) beyond(o Progress) bool {
	if p.Finished != o.Finished {
		return p.Finished
	}
	if p.File != nil && o.File != nil && *p.File == *o.File {
		return p.Place > o.Place || p.Place == o.Place && p.Offset > o.Offset
	}
	return p.Percent > o.Percent+0.001
}

// SetProgress keeps where the account stands. The last page read wins, whatever the
// device: what clients did before they told what they knew, see MoveProgress.
func (s *Service) SetProgress(ctx context.Context, p identity.Principal, book id.ID, pr Progress) (Progress, error) {
	return s.setProgress(ctx, p, book, pr, nil)
}

// MoveProgress keeps where the account stands, unless another device went further since
// the place this one knew (its date; zero: it knew of none). Then nothing changes, and a
// FurtherError tells that place: the reader is asked, never moved back unawares.
func (s *Service) MoveProgress(ctx context.Context, p identity.Principal, book id.ID, pr Progress, known time.Time) (Progress, error) {
	return s.setProgress(ctx, p, book, pr, func(stored Progress) error {
		if !stored.UpdatedAt.Equal(known) && stored.beyond(pr) {
			return &FurtherError{stored}
		}
		return nil
	})
}

func (s *Service) setProgress(ctx context.Context, p identity.Principal, book id.ID, pr Progress, allow func(Progress) error) (Progress, error) {
	if err := checkPlace(pr.Place, pr.Offset, pr.Percent); err != nil {
		return pr, err
	}
	r, err := s.Get(ctx, p, book)
	if err != nil {
		return pr, err
	}
	if pr.File != nil && !slices.ContainsFunc(r.Files, func(f File) bool { return f.ID == *pr.File }) {
		return pr, ErrNotFound
	}
	pr.UpdatedAt = s.now()
	return s.store.SetProgress(ctx, p.AccountID, book, pr, allow)
}

// ClearProgress forgets it: the book is as never opened.
func (s *Service) ClearProgress(ctx context.Context, p identity.Principal, book id.ID) error {
	if _, err := s.Get(ctx, p, book); err != nil {
		return err
	}
	return s.store.ClearProgress(ctx, p.AccountID, book)
}

// AddTime adds to what the account read of a book on a day of its own clock. Told apart
// from the place, which another device may have moved on meanwhile.
func (s *Service) AddTime(ctx context.Context, p identity.Principal, book id.ID, d ReadDay) error {
	// The day is the reader's: at most a day away from ours.
	day, err := time.Parse(time.DateOnly, d.Day)
	if err != nil || day.Sub(s.now()).Abs() > 50*time.Hour {
		return invalid("day: the reader's day, YYYY-MM-DD")
	}
	if d.Seconds < 1 || d.Seconds > 3600 {
		return invalid("seconds: from 1 to 3600")
	}
	if _, err := s.Get(ctx, p, book); err != nil {
		return err
	}
	return s.store.AddTime(ctx, p.AccountID, book, d)
}

// ReadingTime is what the account read over the last year, of one book or of all, and
// the books it finished since the first of January.
func (s *Service) ReadingTime(ctx context.Context, p identity.Principal, book *id.ID) (ReadingTime, error) {
	if book != nil {
		if _, err := s.Get(ctx, p, *book); err != nil {
			return ReadingTime{}, err
		}
	}
	now := s.now()
	from := now.AddDate(-1, 0, -7).Format(time.DateOnly)
	if book != nil {
		from = "" // all it took
	}
	return s.store.ReadingTime(ctx, p.AccountID, book, from, time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location()))
}

// SetGoal keeps the minutes a day the account means to read; 0 forgets it.
func (s *Service) SetGoal(ctx context.Context, p identity.Principal, minutes int) error {
	if minutes < 0 || minutes > 600 {
		return invalid("minutes: from 0 to 600")
	}
	return s.store.SetGoal(ctx, p.AccountID, minutes)
}

// Bookmarks of the account in a book, in reading order.
func (s *Service) Bookmarks(ctx context.Context, p identity.Principal, book id.ID) ([]Bookmark, error) {
	if _, err := s.Get(ctx, p, book); err != nil {
		return nil, err
	}
	return s.store.Bookmarks(ctx, p.AccountID, book)
}

// AddBookmark marks a place.
func (s *Service) AddBookmark(ctx context.Context, p identity.Principal, book id.ID, b Bookmark) (Bookmark, error) {
	if err := checkPlace(b.Place, b.Offset, b.Percent); err != nil {
		return b, err
	}
	if b.Label = clean(b.Label); utf8.RuneCountInString(b.Label) > 300 {
		return b, invalid("label: 300 characters at most")
	}
	r, err := s.Get(ctx, p, book)
	if err != nil {
		return b, err
	}
	if b.File != nil && !slices.ContainsFunc(r.Files, func(f File) bool { return f.ID == *b.File }) {
		return b, ErrNotFound
	}
	b.ID, b.CreatedAt = id.New(), s.now()
	return b, s.store.AddBookmark(ctx, p.AccountID, book, b, maxBookmarks)
}

// DeleteBookmark removes one of the account's.
func (s *Service) DeleteBookmark(ctx context.Context, p identity.Principal, book, bookmark id.ID) error {
	return s.store.DeleteBookmark(ctx, p.AccountID, book, bookmark)
}

// ---------- highlights and notes ----------

const (
	maxNotes    = 2000 // in a book
	maxNoteText = 10_000
	maxQuote    = 4000
	maxPassage  = 100_000
)

// noteText keeps the lines of a note, without the characters no one typed.
func noteText(s string) (string, error) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > maxNoteText {
		return "", invalid("note: 10000 characters at most")
	}
	return s, nil
}

func checkColor(c string) error {
	if !slices.Contains(NoteColors, c) {
		return invalid("color: yellow, green, blue or pink")
	}
	return nil
}

// Notes of the account in a book, in reading order.
func (s *Service) Notes(ctx context.Context, p identity.Principal, book id.ID) ([]Note, error) {
	if _, err := s.Get(ctx, p, book); err != nil {
		return nil, err
	}
	return s.store.Notes(ctx, p.AccountID, book)
}

// AddNote highlights a passage.
func (s *Service) AddNote(ctx context.Context, p identity.Principal, book id.ID, n Note) (Note, error) {
	if err := checkPlace(n.Place, n.Offset, n.Percent); err != nil {
		return n, err
	}
	if n.Length < 1 || n.Length > maxPassage {
		return n, invalid("length: from 1 to 100000")
	}
	if err := checkColor(n.Color); err != nil {
		return n, err
	}
	if n.Quote = clean(n.Quote); n.Quote == "" || utf8.RuneCountInString(n.Quote) > maxQuote {
		return n, invalid("quote: from 1 to 4000 characters")
	}
	var err error
	if n.Text, err = noteText(n.Text); err != nil {
		return n, err
	}
	r, err := s.Get(ctx, p, book)
	if err != nil {
		return n, err
	}
	if n.File != nil && !slices.ContainsFunc(r.Files, func(f File) bool { return f.ID == *n.File }) {
		return n, ErrNotFound
	}
	n.ID, n.CreatedAt = id.New(), s.now()
	n.UpdatedAt = n.CreatedAt
	return n, s.store.AddNote(ctx, p.AccountID, book, n, maxNotes)
}

// EditNote changes the colour of one of the account's, or what it says.
func (s *Service) EditNote(ctx context.Context, p identity.Principal, book, note id.ID, color, text *string) (Note, error) {
	if color != nil {
		if err := checkColor(*color); err != nil {
			return Note{}, err
		}
	}
	if text != nil {
		v, err := noteText(*text)
		if err != nil {
			return Note{}, err
		}
		text = &v
	}
	if _, err := s.Get(ctx, p, book); err != nil {
		return Note{}, err
	}
	return s.store.EditNote(ctx, p.AccountID, book, note, color, text, s.now())
}

// DeleteNote removes one of the account's.
func (s *Service) DeleteNote(ctx context.Context, p identity.Principal, book, note id.ID) error {
	return s.store.DeleteNote(ctx, p.AccountID, book, note)
}

// ---------- corrections ----------

// Edit is a correction: what is nil is left alone.
type Edit struct {
	Title       *string   `json:"title"`
	Authors     *[]string `json:"authors"`
	Series      *string   `json:"series"`
	SeriesIndex *float64  `json:"series_index"`
	Language    *string   `json:"language"`
	Publisher   *string   `json:"publisher"`
	Published   *string   `json:"published"`
	ISBN        *string   `json:"isbn"`
	Synopsis    *string   `json:"synopsis"`
	Subjects    *[]string `json:"subjects"`
	// AgeRating: all, 10, 12, 16, 18, or unknown.
	AgeRating *string `json:"age_rating"`
	// Reset gives fields back to what the file says.
	Reset []string `json:"reset"`
}

// Fields a correction may lock.
var fields = []string{"title", "authors", "series", "language", "publisher", "published", "isbn", "synopsis", "subjects"}

func clean(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

// Edit corrects a book. What is corrected no longer follows its files.
func (s *Service) Edit(ctx context.Context, p identity.Principal, book id.ID, e Edit) (Record, error) {
	if _, err := s.editable(ctx, p, book); err != nil {
		return Record{}, err
	}
	r, err := s.store.Record(ctx, book)
	if err != nil {
		return Record{}, err
	}
	lock := func(f string) {
		if !slices.Contains(r.Locked, f) {
			r.Locked = append(r.Locked, f)
		}
	}
	text := func(field string, in *string, out *string, limit int) error {
		if in == nil {
			return nil
		}
		v := clean(*in)
		if utf8.RuneCountInString(v) > limit {
			return invalid(field + ": too long")
		}
		*out = v
		lock(field)
		return nil
	}
	if e.Title != nil && clean(*e.Title) == "" {
		return r, invalid("title: required")
	}
	for _, x := range []struct {
		field string
		in    *string
		out   *string
		limit int
	}{{"title", e.Title, &r.Title, 300}, {"series", e.Series, &r.Series, 300}, {"language", e.Language, &r.Language, 35},
		{"publisher", e.Publisher, &r.Publisher, 300}, {"published", e.Published, &r.Published, 10}, {"isbn", e.ISBN, &r.ISBN, 20}} {
		if err := text(x.field, x.in, x.out, x.limit); err != nil {
			return r, err
		}
	}
	if e.Published != nil && r.Published != "" && !validDate(r.Published) {
		return r, invalid("published: YYYY, YYYY-MM or YYYY-MM-DD")
	}
	if e.Synopsis != nil {
		v := strings.TrimSpace(strings.Map(func(c rune) rune {
			if unicode.IsControl(c) && c != '\n' {
				return -1
			}
			return c
		}, *e.Synopsis))
		if utf8.RuneCountInString(v) > 10000 {
			return r, invalid("synopsis: too long")
		}
		r.Synopsis = v
		lock("synopsis")
	}
	if e.Authors != nil {
		if len(*e.Authors) > 20 {
			return r, invalid("authors: 20 at most")
		}
		r.Authors = nil
		for _, n := range *e.Authors {
			if n = clean(n); n != "" && utf8.RuneCountInString(n) <= 300 {
				if a := author(n, ""); !slices.ContainsFunc(r.Authors, func(o Author) bool { return o.Key == a.Key }) {
					r.Authors = append(r.Authors, a)
				}
			}
		}
		lock("authors")
	}
	if e.Subjects != nil {
		if len(*e.Subjects) > 30 {
			return r, invalid("subjects: 30 at most")
		}
		r.Subjects = nil
		for _, n := range *e.Subjects {
			if n = clean(n); n != "" && utf8.RuneCountInString(n) <= 80 {
				r.Subjects = append(r.Subjects, n)
			}
		}
		lock("subjects")
	}
	if e.SeriesIndex != nil {
		if math.IsNaN(*e.SeriesIndex) || *e.SeriesIndex < 0 || *e.SeriesIndex > 100000 {
			return r, invalid("series_index: a number from 0")
		}
		r.SeriesIndex = e.SeriesIndex
		lock("series")
	} else if e.Series != nil {
		r.SeriesIndex = nil
	}
	if e.AgeRating != nil {
		switch v := *e.AgeRating; v {
		case "unknown":
			r.AgeMin = nil
		case "all", "10", "12", "16", "18":
			n := map[string]int{"10": 10, "12": 12, "16": 16, "18": 18}[v]
			r.AgeMin = &n
		default:
			return r, invalid("age_rating: all, 10, 12, 16, 18 or unknown")
		}
	}
	for _, f := range e.Reset {
		if !slices.Contains(fields, f) {
			return r, invalid("reset: unknown field " + f)
		}
	}
	r.Locked = slices.DeleteFunc(r.Locked, func(f string) bool { return slices.Contains(e.Reset, f) })
	r.UpdatedAt = s.now()
	if err := s.store.Save(ctx, r, false); err != nil {
		return r, err
	}
	if len(e.Reset) > 0 {
		s.reread(ctx, book)
	}
	s.o.Changed(r.Library)
	return s.Get(ctx, p, book)
}

func validDate(s string) bool {
	for _, layout := range []string{"2006", "2006-01", "2006-01-02"} {
		if _, err := time.Parse(layout, s); err == nil {
			return true
		}
	}
	return false
}

// ---------- names ----------

// Fold gives a text without accents, capitals nor punctuation: keys and searches.
func Fold(s string) string {
	var out strings.Builder
	gap := false
	for _, r := range norm.NFKD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if gap && out.Len() > 0 {
				out.WriteByte(' ')
			}
			gap = false
			switch r = unicode.ToLower(r); r {
			case 'œ':
				out.WriteString("oe")
			case 'æ':
				out.WriteString("ae")
			case 'ß':
				out.WriteString("ss")
			case 'ø':
				out.WriteByte('o')
			case 'ł':
				out.WriteByte('l')
			default:
				out.WriteRune(r)
			}
		default:
			gap = true
		}
	}
	return out.String()
}

var articles = []string{"le ", "la ", "les ", "l ", "un ", "une ", "the ", "a ", "an "}

// SortTitle orders titles without their first article.
func SortTitle(s string) string {
	f := Fold(s)
	for _, a := range articles {
		if rest, ok := strings.CutPrefix(f, a); ok && rest != "" {
			return rest
		}
	}
	if f == "" {
		return strings.ToLower(s)
	}
	return f
}

// author reads a name as files write it: « Jules Verne », or « Verne, Jules ».
func author(name, sort string) Author {
	name = clean(name)
	if last, first, ok := strings.Cut(name, ", "); ok && !strings.Contains(first, ",") && len(strings.Fields(first)) <= 3 && !strings.HasPrefix(strings.ToLower(first), "jr") {
		if sort == "" {
			sort = name
		}
		name = first + " " + last
	}
	if sort = clean(sort); sort == "" || !strings.Contains(sort, ",") {
		if w := strings.Fields(name); len(w) > 1 {
			sort = w[len(w)-1] + ", " + strings.Join(w[:len(w)-1], " ")
		} else {
			sort = name
		}
	}
	key := Fold(name)
	if key == "" {
		key = strings.ToLower(name)
	}
	return Author{Name: name, SortName: sort, Key: key}
}

// SearchText is what a book is found by.
func (r Record) SearchText() string {
	parts := []string{Fold(r.Title), Fold(r.Series), strings.ToLower(r.ISBN)}
	for _, a := range r.Authors {
		parts = append(parts, a.Key)
	}
	return strings.Join(parts, " | ")
}

// SeriesKey groups the books of a series.
func (r Record) SeriesKey() string { return Fold(r.Series) }

// EncodeOutline writes the outline for the store.
func EncodeOutline(o Outline) string {
	b, err := json.Marshal(o)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// ---------- removal, from a private space only ----------

// Delete removes a book of the account's own space, files included.
func (s *Service) Delete(ctx context.Context, p identity.Principal, book id.ID, confirm string) error {
	r, err := s.Get(ctx, p, book)
	if err != nil {
		return err
	}
	if !s.IsOwn(ctx, p, r) {
		return ErrForbidden
	}
	if confirm != "item" {
		return ErrNeedConfirm
	}
	files, err := s.store.FilesOf(ctx, book)
	if err != nil {
		return err
	}
	for _, f := range files {
		s.closeFile(f.ID)
		if err := removeFile(f); err != nil {
			return err
		}
		_ = os.Remove(s.coverPath(f.ID)) // nothing of a private book stays behind; else swept, see sweepCovers
	}
	if err := s.store.Forget(ctx, book, s.now()); err != nil {
		return err
	}
	s.o.Changed(r.Library)
	return nil
}

var errIO = errors.New("books: the file does not answer")
