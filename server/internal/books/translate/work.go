package translate

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/epub"
	"protoflix/server/internal/llm"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/storage"
)

// Outcome of a run, for the jobs' list.
type Outcome struct {
	Passages int       `json:"passages"`
	Kept     int       `json:"kept,omitempty"`
	Used     llm.Usage `json:"used"`
}

// Ended is a run that would fail again: its code.
type Ended string

func (e Ended) Error() string { return string(e) }

// waits between two tries of a batch the provider was too busy for.
var waits = []time.Duration{5 * time.Second, 20 * time.Second, time.Minute, 3 * time.Minute}

// maxBarren answers without anything of use, one after the other, end a run.
const maxBarren = 12

// Run translates a book, from where it was left. last: a failure now is the end of it.
func (s *Service) Run(ctx context.Context, w Work, last bool, progress func(float64)) (Outcome, error) {
	t, err := s.o.Store.Get(ctx, w.ID)
	if errors.Is(err, books.ErrNotFound) || err == nil && (t.Run != w.Run || t.Status != Translating) {
		return Outcome{}, nil // removed or stopped: nothing to do
	}
	if err != nil {
		return Outcome{}, err
	}
	if progress == nil {
		progress = func(float64) {}
	}
	r := &run{s: s, t: t, progress: progress}
	err = r.do(ctx)
	out := Outcome{Passages: t.Passages, Kept: r.kept, Used: r.t.Used}
	switch {
	case err == nil, errors.Is(err, errGone):
		return out, nil
	case ctx.Err() != nil:
		return out, ctx.Err() // the server stops, or the job was cancelled: what is done is kept
	}
	var fault *llm.Fault
	var ended Ended
	var refusal *books.Error
	code := "ai_failed"
	switch {
	case errors.As(err, &fault):
		code, last = fault.Code, last || !fault.Again
	case errors.As(err, &ended):
		code, last = string(ended), true
	case errors.As(err, &refusal):
		code, last = refusal.Code, last || refusal.Status < 500
	}
	s.o.Log.WarnContext(ctx, "book translation interrupted", slog.String("code", code), slog.Bool("last", last), slog.Any("error", err))
	if !last {
		return out, err
	}
	if err := s.o.Store.End(ctx, t.ID, t.Run, Failed, code, now()); err != nil {
		return out, err
	}
	return out, Ended(code)
}

// errGone: stopped or removed meanwhile.
var errGone = errors.New("translate: stopped")

type run struct {
	s        *Service
	t        Translation
	progress func(float64)
	title    string
	list     []epub.Passage
	at       map[Key]int // place in list
	have     map[Key]string
	kept     int
	unread   int // pages left as pictures
	barren   int // answers in a row that gave nothing
}

func (r *run) do(ctx context.Context) error {
	s := r.s
	rec, err := s.o.Books.Record(ctx, r.t.Book)
	if err != nil {
		return err
	}
	files, err := s.o.Books.FilesOf(ctx, r.t.Book)
	if err != nil {
		return err
	}
	var src books.File
	for _, f := range files {
		if f.ID == r.t.File {
			src = f
		}
	}
	if src.ID != r.t.File || src.State != books.Ready {
		return Ended("ai_book_gone")
	}
	if src.Size != r.t.Size || src.ModTime.UnixMilli() != r.t.MTime {
		return Ended("ai_book_changed")
	}
	root, err := storage.OpenRoot(src.Root)
	if err != nil {
		return books.ErrUnavailable
	}
	defer root.Close()
	f, err := root.Open(src.RelPath)
	if err != nil {
		return books.ErrUnavailable
	}
	defer f.Close()
	if r.t.Pictures {
		if err := r.look(ctx, f); err != nil {
			return err
		}
	}
	b, done, err := s.open(ctx, &r.t, src, f, rec)
	if err != nil {
		return err
	}
	r.list, err = passagesOf(b)
	done() // hours may pass: others may read a book meanwhile
	if err != nil {
		return err
	}
	if r.t.Pictures {
		// One that was closed meanwhile learns it here; how many pages were read, too.
		if _, _, err := r.gate(ctx); err != nil {
			return err
		}
		r.unread = max(0, r.t.Pages-r.t.PagesRead)
		letters := 0
		for _, p := range r.list {
			letters += utf8.RuneCountInString(epub.Plain(p.Text))
		}
		if letters == 0 {
			return Ended("ai_no_text")
		}
		if err := s.o.Store.Size(ctx, r.t.ID, len(r.list), letters); err != nil {
			return err
		}
	}
	if r.t.Language == AsRead {
		r.kept = r.unread
		return r.finish(ctx, b)
	}
	if r.have, err = s.o.Store.Texts(ctx, r.t.ID); err != nil {
		return err
	}
	r.at = make(map[Key]int, len(r.list))
	for i, p := range r.list {
		r.at[keyOf(p.Text)] = i
	}
	r.title = rec.Title
	for _, a := range rec.Authors {
		r.title += ", " + a.Name
	}
	// What was left without an answer is asked once more.
	for range 2 {
		c, _ := s.conf()
		for _, l := range batches(remaining(r.list, r.have), c.Home()) {
			if err := r.batch(ctx, l); err != nil {
				return err
			}
			r.progress(r.share(1, len(r.have), len(r.list)))
		}
	}
	r.kept = len(remaining(r.list, r.have))
	if r.kept == len(r.list) || r.kept > 20 && r.kept > len(r.list)/5 {
		return &llm.Fault{Code: llm.FaultAnswer} // no translation of the book
	}
	r.kept += r.unread
	return r.finish(ctx, b)
}

// batch asks for some passages, and keeps what comes. A question declined or an answer
// cut short is asked again in halves: one passage refused does not lose the others.
func (r *run) batch(ctx context.Context, l []epub.Passage) error {
	got, err := r.ask(ctx, l)
	if errors.Is(err, llm.ErrDeclined) || errors.Is(err, llm.ErrShort) {
		if len(l) > 1 {
			if err := r.batch(ctx, l[:len(l)/2]); err != nil {
				return err
			}
			return r.batch(ctx, l[len(l)/2:])
		}
		return r.halves(ctx, l[0])
	}
	if err != nil {
		return err
	}
	// Marks lost: these alone are asked once more, then mended.
	var wrong []epub.Passage
	for i, p := range l {
		if t, ok := got.texts[i]; ok && !epub.Fits(p.Text, t) {
			wrong = append(wrong, p)
		}
	}
	if len(wrong) == 0 {
		return nil
	}
	again, err := r.ask(ctx, wrong)
	if err != nil && !errors.Is(err, llm.ErrDeclined) && !errors.Is(err, llm.ErrShort) {
		return err
	}
	mended := map[Key]string{}
	for i, p := range wrong {
		k := keyOf(p.Text)
		if _, ok := r.have[k]; ok {
			continue
		}
		t := again.texts[i]
		if t == "" {
			for j := range l {
				if l[j].Text == p.Text {
					t = got.texts[j]
				}
			}
		}
		mended[k] = epub.Mend(p.Text, t)
	}
	return r.keep(ctx, mended, llm.Usage{}, nil)
}

// halves translates a passage too long for one answer in two parts; one that is refused,
// or cannot be cut, stays in the original's language.
func (r *run) halves(ctx context.Context, p epub.Passage) error {
	if utf8.RuneCountInString(p.Text) < 1500 || epub.Plain(p.Text) != p.Text {
		return nil
	}
	cut, middle := -1, len(p.Text)/2
	for _, stop := range []string{". ", "! ", "? ", "… ", "\n"} {
		if i := strings.Index(p.Text[middle:], stop); i >= 0 && (cut < 0 || middle+i+len(stop) < cut) {
			cut = middle + i + len(stop)
		}
	}
	if cut < 0 || cut >= len(p.Text) {
		return nil
	}
	parts := []epub.Passage{{Kind: p.Kind, Text: strings.TrimSpace(p.Text[:cut])}, {Kind: p.Kind, Text: strings.TrimSpace(p.Text[cut:])}}
	for _, x := range parts {
		if _, ok := r.have[keyOf(x.Text)]; !ok {
			if err := r.batch(ctx, []epub.Passage{x}); err != nil {
				return err
			}
		}
	}
	a, b := r.have[keyOf(parts[0].Text)], r.have[keyOf(parts[1].Text)]
	if a == "" || b == "" {
		return nil
	}
	return r.keep(ctx, map[Key]string{keyOf(p.Text): a + " " + b}, llm.Usage{}, nil)
}

// gate stands before each question: everything may have changed since the last one, the
// switch, the provider, or someone's mind.
func (r *run) gate(ctx context.Context) (llm.Config, llm.Model, error) {
	s := r.s
	t, err := s.o.Store.Get(ctx, r.t.ID)
	if errors.Is(err, books.ErrNotFound) {
		return llm.Config{}, nil, errGone
	}
	if err != nil {
		return llm.Config{}, nil, err
	}
	if t.Run != r.t.Run || t.Status != Translating {
		return llm.Config{}, nil, errGone
	}
	r.t = t
	c, m := s.conf()
	switch {
	case m == nil:
		return c, nil, Ended("ai_off")
	case c.Destination() != t.Destination:
		return c, nil, Ended("ai_changed") // the agreement was for another
	case !c.Home() && t.Used.Input+t.Used.Output > t.Ceiling:
		return c, nil, Ended("ai_over_estimate")
	}
	// A call weighs nothing on this machine, unless the model runs on it too.
	if c.Home() {
		if err := yield.Wait(ctx, 0); err != nil {
			return c, nil, err
		}
	}
	return c, m, nil
}

// ask is one question to the model. What it answers well is kept at once, with its cost.
func (r *run) ask(ctx context.Context, l []epub.Passage) (answer, error) {
	s := r.s
	for try := 0; ; try++ {
		c, m, err := r.gate(ctx)
		if err != nil {
			return answer{}, err
		}
		t := r.t
		q := request{to: languages[t.Language], title: r.title, scan: t.Scan && !t.Pictures, passages: l, terms: relevant(t.Terms, l), before: r.before(l[0])}
		got, use, err := ask(ctx, m, q)
		var usd *float64
		if v, ok := c.Cost(use); ok && use != (llm.Usage{}) {
			usd = &v
		}
		good := map[Key]string{}
		for i, p := range l {
			if text, ok := got.texts[i]; ok && epub.Fits(p.Text, text) {
				good[keyOf(p.Text)] = text
			}
		}
		terms := t.Terms
		if len(got.terms) > 0 {
			terms = learn(t.Terms, got.terms)
		}
		r.t.Terms = terms
		if kerr := r.keep(ctx, good, use, usd); kerr != nil {
			return answer{}, kerr
		}
		if len(good) > 0 {
			r.barren = 0
		} else if r.barren++; r.barren > maxBarren {
			return answer{}, &llm.Fault{Code: llm.FaultAnswer} // each one may be billed
		}
		var f *llm.Fault
		if errors.As(err, &f) && f.Again && try < len(waits) {
			if f.Code == llm.FaultAnswer && try >= 1 {
				return answer{}, llm.ErrShort // it answers anything but what is asked: less at once
			}
			if err := s.pause(ctx, waits[try]); err != nil {
				return answer{}, err
			}
			continue
		}
		return got, err
	}
}

func (r *run) keep(ctx context.Context, texts map[Key]string, use llm.Usage, usd *float64) error {
	if len(texts) == 0 && use == (llm.Usage{}) {
		return nil
	}
	// The call was paid for: kept even if the server is stopping.
	ctx = context.WithoutCancel(ctx)
	if err := r.s.o.Store.Keep(ctx, r.t.ID, texts, use, usd, r.t.Terms, now()); err != nil {
		if errors.Is(err, books.ErrNotFound) {
			return errGone
		}
		return err
	}
	for k, t := range texts {
		r.have[k] = t
	}
	r.t.Used.Add(use)
	return nil
}

// before gives the passages just before this one: a sentence follows another.
func (r *run) before(p epub.Passage) []pair {
	i, ok := r.at[keyOf(p.Text)]
	if !ok {
		return nil
	}
	var out []pair
	left := contextRune
	for i--; i >= 0 && len(out) < 3 && left > 0; i-- {
		t, ok := r.have[keyOf(r.list[i].Text)]
		if !ok {
			break
		}
		src := epub.Plain(r.list[i].Text)
		out = append([]pair{{tail(src, left), tail(epub.Plain(t), left)}}, out...)
		left -= utf8.RuneCountInString(src)
	}
	return out
}

// tail is the end of a text.
func tail(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return "…" + string(r[len(r)-n:])
	}
	return s
}

// finish writes the book, and offers it.
func (r *run) finish(ctx context.Context, b *epub.Book) error {
	s, name := r.s, r.s.path(r.t.ID)
	to := languages[r.t.Language]
	err := s.write(name, func(w io.Writer) error {
		if r.t.Language == AsRead {
			data, err := os.ReadFile(s.draft(r.t.ID))
			if err == nil {
				_, err = w.Write(data)
			}
			return err
		}
		return b.Rewrite(w, to.Tag, to.RTL, func(text string) string { return r.have[keyOf(text)] })
	})
	if err != nil {
		return err
	}
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	made, err := epub.Open(f, st.Size())
	if err != nil {
		return err
	}
	o, err := made.Outline()
	if err != nil {
		return err
	}
	ok, err := s.o.Store.Finish(ctx, r.t.ID, r.t.Run, books.Outline{Lengths: o.Lengths, TOC: o.TOC, RTL: made.RTL, Fixed: made.Fixed}, st.Size(), r.kept, now())
	if err != nil {
		return err
	}
	if !ok {
		return errGone // stopped at the very end: it can go on, nothing is asked again
	}
	_ = os.Remove(s.draft(r.t.ID))
	if rec, err := s.o.Books.Record(ctx, r.t.Book); err == nil {
		s.o.Changed(rec.Library)
	}
	return nil
}
