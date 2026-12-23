// Package translate puts a book into another language with a model (ADR 0076): Claude,
// OpenAI, or an AI at home, set up once with the subtitles' (ADR 0069).
//
// Off by default. An administrator asks for a translation, sees what it would take and
// where the text would go, and only then agrees; nothing is sent before. The original
// is only read. The translation is an EPUB kept in the server's own folder, offered
// beside the original to those who may open the book, and to them alone.
package translate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/epub"
	"protoflix/server/internal/books/pdfinfo"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/llm"
	"protoflix/server/internal/platform/id"
)

// Statuses of a translation.
const (
	Ready       = "ready" // looked at, waiting for an agreement
	Translating = "translating"
	Stopped     = "stopped"
	Failed      = "failed"
	Done        = "done"
)

// Translation of a file of a book.
type Translation struct {
	ID, Book, File id.ID
	Size, MTime    int64 // of the source, when it was read
	Language       string
	Status, Code   string
	Run, Job       string
	Passages       int
	Translated     int // so far
	Letters        int
	Kept           int
	Estimate, Used llm.Usage
	USD            *float64
	Ceiling        int64
	Destination    string
	Host, Model    string
	Terms          []Term
	Outline        books.Outline
	// Pictures: a model looks at the pages of a PDF. So many are pictures, and were read.
	Pictures         bool
	Pages, PagesRead int
	// Scan: the text comes from under scanned pages, where a machine had put it.
	Scan      bool
	OutSize   int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Key names a passage by its source.
type Key [16]byte

func keyOf(text string) Key {
	h := sha256.Sum256([]byte(text))
	return Key(h[:16])
}

// Store keeps the translations.
type Store interface {
	Of(ctx context.Context, book id.ID) ([]Translation, error)
	Get(ctx context.Context, tr id.ID) (Translation, error) // books.ErrNotFound
	// Create replaces what there was for this file and language.
	Create(ctx context.Context, t Translation) error
	// Save writes the state, not what Keep and Finish write.
	Save(ctx context.Context, t Translation) error
	SetJob(ctx context.Context, tr id.ID, run, job string) error
	// End closes a run, if it is still the one under way.
	End(ctx context.Context, tr id.ID, run, status, code string, now time.Time) error
	// Keep adds a batch: its texts, its use and the terms, at once.
	Keep(ctx context.Context, tr id.ID, texts map[Key]string, use llm.Usage, usd *float64, terms []Term, now time.Time) error
	Texts(ctx context.Context, tr id.ID) (map[Key]string, error)
	// Pages gives what was read of a file, whichever translation asked for it.
	Pages(ctx context.Context, t Translation) (map[int]PageText, error)
	KeepPage(ctx context.Context, t Translation, page int, p PageText, use llm.Usage, usd *float64, now time.Time) error
	// Size tells how much there is to translate, once the pages are read.
	Size(ctx context.Context, tr id.ID, passages, letters int) error
	// Finish makes it readable, and drops the passages; false when the run is no more.
	Finish(ctx context.Context, tr id.ID, run string, o books.Outline, size int64, kept int, now time.Time) (bool, error)
	Delete(ctx context.Context, tr id.ID) error
	Known(ctx context.Context) ([]id.ID, error)

	// Where accounts stand in translations: nil for one of the book's own files.
	Reading(ctx context.Context, account, book id.ID) (*id.ID, error)
	SetReading(ctx context.Context, account, book id.ID, tr *id.ID) error
	Marked(ctx context.Context, account, book id.ID) (map[id.ID]id.ID, error)
	Mark(ctx context.Context, bookmark, tr id.ID) error
	Noted(ctx context.Context, account, book id.ID) (map[id.ID]id.ID, error)
	Note(ctx context.Context, note, tr id.ID) error
}

// Shelf is what is asked of the books: their rights are theirs.
type Shelf interface {
	Get(ctx context.Context, p identity.Principal, book id.ID) (books.Record, error)
	OpenFile(ctx context.Context, p identity.Principal, book, file id.ID) (*os.File, books.File, error)
	IsOwn(ctx context.Context, p identity.Principal, r books.Record) bool
}

// Library reads a book for a job, whoever asked for it.
type Library interface {
	FilesOf(ctx context.Context, book id.ID) ([]books.File, error)
	Record(ctx context.Context, book id.ID) (books.Record, error)
}

// Queue runs translations in the background.
type Queue interface {
	Enqueue(ctx context.Context, w Work) (job string, err error)
	Live(ctx context.Context, job string) bool
}

// Work is a run of a translation.
type Work struct {
	ID  id.ID  `json:"id"`
	Run string `json:"run"`
	// For the job's label ("" when the title is not to be told) and its subject.
	Title   string `json:"-"`
	Book    id.ID  `json:"-"`
	Library id.ID  `json:"-"`
}

// Options of a Service.
type Options struct {
	Dir   string // DATA_DIR/books/translations
	Store Store
	Books Library
	Queue Queue
	// Providers are the settings of the AI, keys included (subtitles' module).
	Providers func() llm.Settings
	Changed   func(library id.ID)
	Log       *slog.Logger
}

// Service translates books.
type Service struct {
	o     Options
	shelf Shelf

	mu  sync.RWMutex
	on  bool
	set map[string]any
	// model replaces the one of the settings: tests.
	model func() (llm.Config, llm.Model)

	reading chan struct{} // one book read whole at a time
	asking  sync.Mutex    // Prepare, Start, Stop, Delete: one after the other
	pause   func(ctx context.Context, d time.Duration) error
}

// New returns a Service.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Changed == nil {
		o.Changed = func(id.ID) {}
	}
	return &Service{o: o, reading: make(chan struct{}, 1), pause: func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
}

// SetShelf gives the books, once they exist.
func (s *Service) SetShelf(b Shelf) { s.shelf = b }

func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

// Refusals.
var (
	errOff      = &books.Error{Code: "ai_off", Status: 409, Msg: "book translation is off, or not set up"}
	errAdmin    = &books.Error{Code: "forbidden", Status: 403, Msg: "translating books is for administrators: it may cost money"}
	errLanguage = &books.Error{Code: "validation_failed", Status: 422, Msg: "unknown language"}
	errRunning  = &books.Error{Code: "ai_running", Status: 409, Msg: "this translation is already running"}
	errDone     = &books.Error{Code: "ai_done", Status: 409, Msg: "this translation is already made: remove it first"}
	errChanged  = &books.Error{Code: "ai_changed", Status: 409, Msg: "the provider or the model changed since the estimate: look at it again"}
	errEmpty    = &books.Error{Code: "ai_no_text", Status: 422, Msg: "no text to translate in this file"}

	errScanned   = &books.Error{Code: "pdf_scanned", Status: 422, Msg: "the pages of this PDF are pictures: there is no text to translate"}
	errNoScan    = &books.Error{Code: "pdf_no_scan", Status: 422, Msg: "the pages of this file are no pictures: its text can be read as it is"}
	errPictures  = &books.Error{Code: "pdf_pictures", Status: 422, Msg: "the pages of this PDF are pictures of a kind this server does not open"}
	errReading   = &books.Error{Code: "ai_other_reading", Status: 409, Msg: "this translation was begun with the other way to read the file: remove it first"}
	errPassword  = &books.Error{Code: "pdf_password", Status: 422, Msg: "this PDF asks for a password"}
	errLetters   = &books.Error{Code: "pdf_no_letters", Status: 422, Msg: "this PDF does not say which letters it draws"}
	errDirection = &books.Error{Code: "pdf_direction", Status: 422, Msg: "PDFs written from right to left are not read"}
)

// conf gives the set-up, and the model when all is there.
func (s *Service) conf() (llm.Config, llm.Model) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.model != nil {
		c, m := s.model()
		if !s.on {
			m = nil
		}
		return c, m
	}
	var all llm.Settings
	if s.o.Providers != nil {
		all = s.o.Providers()
	}
	text := func(k string) string { v, _ := s.set[k].(string); return strings.TrimSpace(v) }
	provider, model := text("provider"), ""
	switch provider {
	case llm.ProviderClaude:
		model = text("claude_model")
	case llm.ProviderOpenAI, llm.ProviderOther:
		model = text("other_model")
	default:
		provider = ""
	}
	if model == same {
		model = ""
	}
	c, m := all.Choose(provider, model)
	if !s.on {
		m = nil
	}
	return c, m
}

/* ---------- what a client sees ---------- */

// Setup is where a text would go.
type Setup struct {
	Ready       bool   `json:"ready"`
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Host        string `json:"host"`
	Home        bool   `json:"home"`
	Destination string `json:"destination"`
	PriceDate   string `json:"price_date"`
}

// Setup tells the set-up in force.
func (s *Service) Setup() Setup {
	c, m := s.conf()
	return Setup{Ready: m != nil, Provider: c.Provider, Model: c.Model, Host: c.Host(), Home: c.Home(), Destination: c.Destination(), PriceDate: llm.PriceDate}
}

// Row is a translation as a client sees it.
type Row struct {
	// ID is also that of the file to read, once done.
	ID       string `json:"id"`
	FileID   string `json:"file_id"` // the original
	Language string `json:"language"`
	Status   string `json:"status"`
	// What follows is for administrators.
	Admin *Detail `json:"detail,omitempty"`
}

// Detail of a translation.
type Detail struct {
	Code       string `json:"code,omitempty"`
	Passages   int    `json:"passages"`
	Translated int    `json:"translated"`
	// Kept were left in the original's language: the model gave nothing for them.
	Kept    int `json:"kept"`
	Letters int `json:"letters"`
	// Pictures: the model looks at the pages of a PDF, so many.
	Pictures  bool `json:"pictures"`
	Pages     int  `json:"pages,omitempty"`
	PagesRead int  `json:"pages_read,omitempty"`
	// Scan: the text was put under scanned pages by a machine, and may be damaged.
	Scan  bool   `json:"scan,omitempty"`
	Host  string `json:"host,omitempty"`
	Model string `json:"model,omitempty"`
	// Estimate is for what remains.
	Estimate    llm.Usage `json:"estimate"`
	EstimateUSD *float64  `json:"estimate_usd,omitempty"`
	Used        llm.Usage `json:"used"`
	UsedUSD     *float64  `json:"used_usd,omitempty"`
	UpdatedAt   string    `json:"updated_at"`
}

// View is what a book has of translations.
type View struct {
	Setup *Setup `json:"setup,omitempty"` // administrators
	Items []Row  `json:"items"`
}

// View lists the translations of a book: those that can be read, and for an administrator
// all of them.
func (s *Service) View(ctx context.Context, p identity.Principal, book id.ID) (View, error) {
	if _, err := s.shelf.Get(ctx, p, book); err != nil {
		return View{}, err
	}
	l, err := s.o.Store.Of(ctx, book)
	if err != nil {
		return View{}, err
	}
	out := View{Items: []Row{}}
	c, _ := s.conf()
	if p.IsAdmin() {
		set := s.Setup()
		out.Setup = &set
	}
	for _, t := range l {
		if t.Status != Done && !p.IsAdmin() {
			continue
		}
		r := Row{ID: id.Encode(id.File, t.ID), FileID: id.Encode(id.File, t.File), Language: t.Language, Status: t.Status}
		if p.IsAdmin() {
			d := Detail{Code: t.Code, Passages: t.Passages, Translated: t.Translated, Kept: t.Kept, Letters: t.Letters, Pictures: t.Pictures, Pages: t.Pages, PagesRead: t.PagesRead, Scan: t.Scan && !t.Pictures, Host: t.Host, Model: t.Model,
				Estimate: t.Estimate, Used: t.Used, UsedUSD: t.USD, UpdatedAt: t.UpdatedAt.Format(time.RFC3339)}
			if t.Status == Done {
				d.Translated = t.Passages - t.Kept
			}
			if usd, ok := c.Cost(t.Estimate); ok && t.Status != Done {
				d.EstimateUSD = &usd
			}
			if t.Status == Translating && !s.o.Queue.Live(ctx, t.Job) {
				r.Status, d.Code = Stopped, "ai_stopped" // cancelled among the server's jobs
			}
			r.Admin = &d
		}
		out.Items = append(out.Items, r)
	}
	return out, nil
}

/* ---------- asking ---------- */

// Prepare reads a file and tells what its translation would take. It sends nothing. One
// begun with the same file keeps what it has: the estimate is for the rest.
func (s *Service) Prepare(ctx context.Context, p identity.Principal, book, file id.ID, to string, pictures bool) (View, error) {
	if !p.IsAdmin() {
		return View{}, errAdmin
	}
	if _, ok := languages[to]; !ok && (to != AsRead || !pictures) {
		return View{}, errLanguage
	}
	if _, m := s.conf(); m == nil {
		return View{}, errOff
	}
	r, err := s.shelf.Get(ctx, p, book)
	if err != nil {
		return View{}, err
	}
	s.asking.Lock()
	defer s.asking.Unlock()
	l, err := s.o.Store.Of(ctx, book)
	if err != nil {
		return View{}, err
	}
	var old *Translation
	for i, t := range l {
		if t.ID == file {
			return View{}, books.ErrNotFound // a translation is not translated again
		}
		if t.File == file && t.Language == to {
			old = &l[i]
		}
	}
	if old != nil {
		switch {
		case old.Status == Done:
			return View{}, errDone
		case old.Status == Translating && s.o.Queue.Live(ctx, old.Job):
			return View{}, errRunning
		case old.Pictures != pictures && old.Translated > 0:
			return View{}, errReading // what is paid for is not thrown away unasked
		}
	}
	f, src, err := s.shelf.OpenFile(ctx, p, book, file)
	if err != nil {
		return View{}, err
	}
	defer f.Close()
	t := Translation{ID: id.New(), Book: book, File: file, Size: src.Size, MTime: src.ModTime.UnixMilli(), Language: to, Pictures: pictures, Status: Ready, CreatedAt: now(), UpdatedAt: now()}
	if old != nil && old.Size == t.Size && old.MTime == t.MTime && old.Pictures == pictures {
		t = *old
		t.Status, t.Code, t.UpdatedAt = Ready, "", now()
	} else {
		old = nil
	}
	if pictures && src.Format != books.PDF {
		return View{}, errNoScan
	}
	c, _ := s.conf()
	save := func() (View, error) {
		if old != nil {
			err = s.o.Store.Save(ctx, t)
		} else {
			err = s.o.Store.Create(ctx, t)
		}
		if err != nil {
			return View{}, err
		}
		return s.View(ctx, p, book)
	}
	if _, err := os.Stat(s.draft(t.ID)); pictures && err != nil {
		d, scans, err := s.scans(ctx, f, src.Size)
		if err != nil {
			return View{}, err
		}
		read, err := s.o.Store.Pages(ctx, t)
		if err != nil {
			return View{}, err
		}
		typed := 0
		for _, b := range d.Blocks {
			typed += len([]rune(b.Text))
		}
		t.Pages, t.Passages = len(scans), 0
		t.Estimate, t.Letters = foresee(c, scans, read, typed, to)
		return save()
	}
	b, done, err := s.open(ctx, &t, src, f, r)
	if err != nil {
		return View{}, err
	}
	defer done()
	l2, err := passagesOf(b)
	if err != nil {
		return View{}, err
	}
	if len(l2) == 0 {
		return View{}, errEmpty
	}
	have := map[Key]string{}
	if old != nil {
		if have, err = s.o.Store.Texts(ctx, t.ID); err != nil {
			return View{}, err
		}
	}
	t.Passages, t.Letters = len(l2), 0
	for _, x := range l2 {
		t.Letters += len([]rune(epub.Plain(x.Text)))
	}
	t.Estimate = llm.Usage{}
	if to != AsRead {
		t.Estimate = estimate(batches(remaining(l2, have), c.Home()))
	}
	return save()
}

// own finds a translation of a book the administrator may see.
func (s *Service) own(ctx context.Context, p identity.Principal, book, tr id.ID) (Translation, books.Record, error) {
	if !p.IsAdmin() {
		return Translation{}, books.Record{}, errAdmin
	}
	r, err := s.shelf.Get(ctx, p, book)
	if err != nil {
		return Translation{}, r, err
	}
	t, err := s.o.Store.Get(ctx, tr)
	if err == nil && t.Book != book {
		err = books.ErrNotFound
	}
	return t, r, err
}

// Start is the agreement: from here, the text goes to the model. destination is the one
// shown with the estimate.
func (s *Service) Start(ctx context.Context, p identity.Principal, book, tr id.ID, destination string) (View, error) {
	s.asking.Lock()
	defer s.asking.Unlock()
	t, r, err := s.own(ctx, p, book, tr)
	if err != nil {
		return View{}, err
	}
	c, m := s.conf()
	switch {
	case m == nil:
		return View{}, errOff
	case destination != c.Destination():
		return View{}, errChanged
	case t.Status == Done:
		return View{}, errDone
	case t.Status == Translating && s.o.Queue.Live(ctx, t.Job):
		return View{}, errRunning
	}
	t.Status, t.Code, t.Run, t.UpdatedAt = Translating, "", id.New().String(), now()
	t.Destination, t.Host, t.Model = destination, c.Host(), c.Model
	t.Ceiling = t.Used.Input + t.Used.Output + 2*(t.Estimate.Input+t.Estimate.Output) + 20000
	w := Work{ID: t.ID, Run: t.Run, Book: book, Library: r.Library}
	if !s.shelf.IsOwn(ctx, p, r) {
		w.Title = r.Title
	}
	// Saved first: a job may begin before this returns.
	if err := s.o.Store.Save(ctx, t); err != nil {
		return View{}, err
	}
	if t.Job, err = s.o.Queue.Enqueue(ctx, w); err != nil {
		return View{}, errors.Join(err, s.o.Store.End(ctx, t.ID, t.Run, Stopped, "", now()))
	}
	if err := s.o.Store.SetJob(ctx, t.ID, t.Run, t.Job); err != nil {
		return View{}, err
	}
	return s.View(ctx, p, book)
}

// Stop ends a run after the batch under way: it is paid for, it is kept.
func (s *Service) Stop(ctx context.Context, p identity.Principal, book, tr id.ID) (View, error) {
	s.asking.Lock()
	defer s.asking.Unlock()
	t, _, err := s.own(ctx, p, book, tr)
	if err != nil {
		return View{}, err
	}
	if t.Status == Translating {
		if err := s.o.Store.End(ctx, t.ID, t.Run, Stopped, "", now()); err != nil {
			return View{}, err
		}
	}
	return s.View(ctx, p, book)
}

// Delete removes a translation, whatever its state. The original stays.
func (s *Service) Delete(ctx context.Context, p identity.Principal, book, tr id.ID) error {
	s.asking.Lock()
	defer s.asking.Unlock()
	t, r, err := s.own(ctx, p, book, tr)
	if err != nil {
		return err
	}
	if err := s.o.Store.Delete(ctx, t.ID); err != nil {
		return err
	}
	removeFiles(s.o.Dir, t.ID)
	s.o.Changed(r.Library)
	return nil
}

/* ---------- files ---------- */

func fileName(tr id.ID) string { return hex.EncodeToString(tr.Bytes()) + ".epub" }

func (s *Service) path(tr id.ID) string { return filepath.Join(s.o.Dir, fileName(tr)) }

// draft is the EPUB made of a PDF, before its translation.
func (s *Service) draft(tr id.ID) string { return s.path(tr) + ".draft" }

func removeFiles(dir string, tr id.ID) {
	for _, end := range []string{"", ".draft"} { // one still open is swept later
		_ = os.Remove(filepath.Join(dir, fileName(tr)+end))
	}
}

// Sweep removes the files no translation claims: of a book removed, of a private space
// closed, or left by a crash.
func (s *Service) Sweep(ctx context.Context) error {
	entries, err := os.ReadDir(s.o.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	known, err := s.o.Store.Known(ctx)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, t := range known {
		keep[fileName(t)], keep[fileName(t)+".draft"] = true, true
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && !keep[e.Name()] && time.Since(info.ModTime()) > time.Hour {
			_ = os.Remove(filepath.Join(s.o.Dir, e.Name()))
		}
	}
	return nil
}

// write makes a file whole or not at all.
func (s *Service) write(name string, make func(w io.Writer) error) error {
	if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.o.Dir, "part-*.tmp")
	if err != nil {
		return err
	}
	err = make(tmp)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), name)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// open gives the book to translate: the EPUB itself, or the one made of a PDF.
func (s *Service) open(ctx context.Context, t *Translation, src books.File, f *os.File, r books.Record) (*epub.Book, func(), error) {
	select {
	case s.reading <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	free := func() { <-s.reading }
	st, err := f.Stat()
	if err != nil {
		free()
		return nil, nil, books.ErrUnavailable
	}
	if src.Format == books.EPUB {
		b, err := epub.Open(f, st.Size())
		if err != nil {
			free()
			return nil, nil, readError(err)
		}
		return b, free, nil
	}
	data, err := os.ReadFile(s.draft(t.ID))
	if err != nil {
		var d pdfinfo.Doc
		if t.Pictures {
			var scans []pdfinfo.Scan
			var read map[int]PageText
			if d, scans, err = pdfinfo.Look(ctx, f, st.Size()); err == nil {
				if read, err = s.o.Store.Pages(ctx, *t); err == nil {
					d, err = assemble(d, scans, read, func(n int) ([]byte, error) { return pdfinfo.Picture(ctx, f, st.Size(), n) })
				}
			}
		} else if d, err = pdfinfo.ReadText(ctx, f, st.Size()); err == nil {
			t.Scan = d.Hidden
		}
		if err != nil {
			free()
			return nil, nil, readError(err)
		}
		lang := d.Language
		if lang == "" {
			lang = r.Language
		}
		var out bytes.Buffer
		if err := writeEPUB(&out, d, r.Title, lang); err != nil {
			free()
			return nil, nil, err
		}
		data = out.Bytes()
		if err := s.write(s.draft(t.ID), func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
			free()
			return nil, nil, err
		}
	}
	b, err := epub.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		free()
		return nil, nil, err
	}
	return b, free, nil
}

func readError(err error) error {
	var locked *epub.ProtectedError
	var pdf *pdfinfo.ProtectedError
	switch {
	case errors.As(err, &locked), errors.As(err, &pdf):
		return books.ErrProtected
	case errors.Is(err, pdfinfo.ErrScanned):
		return errScanned
	case errors.Is(err, pdfinfo.ErrPictures):
		return errPictures
	case errors.Is(err, pdfinfo.ErrLocked):
		return errPassword
	case errors.Is(err, pdfinfo.ErrNoLetters):
		return errLetters
	case errors.Is(err, pdfinfo.ErrDirection):
		return errDirection
	case errors.Is(err, epub.ErrInvalid), errors.Is(err, epub.ErrTooLarge), errors.Is(err, pdfinfo.ErrInvalid), errors.Is(err, pdfinfo.ErrTooLong):
		return books.ErrUnreadable
	case errors.As(err, new(*fs.PathError)):
		return books.ErrUnavailable
	}
	return err
}

/* ---------- passages ---------- */

// passagesOf lists what is to be translated, each text once.
func passagesOf(b *epub.Book) ([]epub.Passage, error) {
	all, err := b.Passages()
	if err != nil {
		return nil, readError(err)
	}
	seen := make(map[Key]bool, len(all))
	out := all[:0]
	for _, p := range all {
		if k := keyOf(p.Text); !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out, nil
}

func remaining(l []epub.Passage, have map[Key]string) []epub.Passage {
	var out []epub.Passage
	for _, p := range l {
		if _, ok := have[keyOf(p.Text)]; !ok {
			out = append(out, p)
		}
	}
	return out
}

// Sizes of a batch, in tokens and passages. A model at home often holds little at once.
const (
	batchTokens     = 2400
	batchTokensHome = 700
	batchPassages   = 60
)

func batches(l []epub.Passage, home bool) [][]epub.Passage {
	limit := int64(batchTokens)
	if home {
		limit = batchTokensHome
	}
	var out [][]epub.Passage
	var size int64
	for _, p := range l {
		n := tokens(p.Text)
		if k := len(out); k == 0 || size+n > limit || len(out[k-1]) >= batchPassages {
			out, size = append(out, nil), 0
		}
		out[len(out)-1] = append(out[len(out)-1], p)
		size += n
	}
	return out
}
