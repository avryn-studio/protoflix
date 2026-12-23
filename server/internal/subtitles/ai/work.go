package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/llm"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/transcoding"
)

// Statuses of a translation.
const (
	statusPreparing   = "preparing"
	statusReady       = "ready"
	statusTranslating = "translating"
	statusDone        = "done"
	statusFailed      = "failed"
)

// entry is a line found, then translated.
type entry struct {
	N       int    `json:"n"`
	StartMs int64  `json:"start"`
	EndMs   int64  `json:"end"`
	Text    string `json:"text,omitempty"`
	// Its picture's size; none for a text track.
	Wide int `json:"wide,omitempty"`
	High int `json:"high,omitempty"`
	// Where the burned text is, in hundredths of the film's picture.
	Place *place `json:"place,omitempty"`
	// What the model answered; Done with nothing: no line there.
	Done bool   `json:"done,omitempty"`
	Out  string `json:"out,omitempty"`
}

type place struct {
	Top    float64 `json:"top"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
	Right  float64 `json:"right"`
}

// state is a translation on disk, in its file's work folder. Batches already
// translated are kept there: a job taken up again pays for none twice.
type state struct {
	Run        string  `json:"run"`
	Item       id.ID   `json:"item"`
	File       id.ID   `json:"file"`
	Library    id.ID   `json:"library"`
	Title      string  `json:"title"`
	Label      string  `json:"label"`
	Root       string  `json:"root"`
	RelPath    string  `json:"rel"`
	Stream     int     `json:"stream"`
	Size       int64   `json:"size"`
	MTime      int64   `json:"mtime"`
	DurationMs int64   `json:"duration"`
	Wide       int     `json:"wide"`
	High       int     `json:"high"`
	Source     string  `json:"source"`
	From       string  `json:"from"`
	To         string  `json:"to"`
	Forced     bool    `json:"forced"`
	Status     string  `json:"status"`
	Code       string  `json:"code"`
	Job        string  `json:"job"`
	Lines      int     `json:"lines"`
	Done       int     `json:"done"`
	Unsolved   int     `json:"unsolved"`
	Estimate   Usage   `json:"estimate"`
	Used       Usage   `json:"used"`
	USD        float64 `json:"usd"`
	Priced     bool    `json:"priced"`
	// Destination the administrator agreed to.
	Destination string    `json:"destination"`
	Updated     time.Time `json:"updated"`
	Entries     []entry   `json:"entries"`
}

func (st *state) active() bool { return st.Status == statusPreparing || st.Status == statusTranslating }

func (s *Service) load(file id.ID) (*state, error) {
	b, err := os.ReadFile(filepath.Join(s.o.Store.WorkDir(file), "state.json"))
	if err != nil {
		return nil, err
	}
	var st state
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (s *Service) save(st *state) error {
	st.Updated = time.Now()
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	dir := s.o.Store.WorkDir(st.File)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, "state.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}

func (s *Service) clear(file id.ID) error { return os.RemoveAll(s.o.Store.WorkDir(file)) }

func (s *Service) picture(st *state, n int) string {
	return filepath.Join(s.o.Store.WorkDir(st.File), strconv.Itoa(n)+".jpg")
}

// errForgotten ends a job whose translation was dropped or asked anew.
var errForgotten = errors.New("ai: translation forgotten")

// current checks, under the files' lock, that a translation was not forgotten.
func (s *Service) current(file id.ID, run string) (*state, error) {
	st, err := s.load(file)
	if err != nil || st.Run != run {
		return nil, errForgotten
	}
	return st, nil
}

// keep writes a state back, unless it was forgotten meanwhile.
func (s *Service) keep(st *state) error {
	s.files.Lock()
	defer s.files.Unlock()
	if _, err := s.current(st.File, st.Run); err != nil {
		return err
	}
	return s.save(st)
}

// Outcome of a step, for the jobs' list.
type Outcome struct {
	Lines    int   `json:"lines"`
	Done     int   `json:"done,omitempty"`
	Unsolved int   `json:"unsolved,omitempty"`
	Used     Usage `json:"used"`
}

// Failed is a step that would fail again: its code.
type Failed string

func (f Failed) Error() string { return string(f) }

// Run does a step. last: a failure now is the end of it.
func (s *Service) Run(ctx context.Context, step Step, w Work, last bool, progress func(float64)) (Outcome, error) {
	s.files.Lock()
	st, err := s.current(w.FileID, w.Run)
	s.files.Unlock()
	if err != nil {
		return Outcome{}, nil // forgotten: nothing to do
	}
	if progress == nil {
		progress = func(float64) {}
	}
	if step == Prepare {
		err = s.find(ctx, st, progress)
	} else {
		err = s.translate(ctx, st, progress)
	}
	out := Outcome{Lines: st.Lines, Done: st.Done, Unsolved: st.Unsolved, Used: st.Used}
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, errForgotten):
		return Outcome{}, nil
	case ctx.Err() != nil:
		return out, ctx.Err() // the server stops, or the job was cancelled: what is done is kept
	}
	var fault *Fault
	var ended Failed
	code := "ai_failed"
	switch {
	case errors.As(err, &fault):
		code = fault.Code
		last = last || !fault.Again
	case errors.As(err, &ended):
		code, last = string(ended), true
	case errors.Is(err, transcoding.ErrUnreadable):
		code = "ai_file_unreadable"
	}
	s.o.Log.WarnContext(ctx, "subtitles: translation step failed", slog.String("step", string(step)), slog.String("code", code),
		slog.Bool("last", last), slog.Any("error", err))
	if last {
		st.Status = statusFailed
	}
	st.Code = code
	if s.keep(st) != nil {
		return Outcome{}, nil
	}
	if last {
		return out, Failed(code)
	}
	return out, err
}

// translate sends the lines not yet translated, batch by batch, then writes the
// track.
func (s *Service) translate(ctx context.Context, st *state, progress func(float64)) error {
	per := batchTexts
	if st.Source != SourceText {
		per = batchPictures
	}
	st.Code = ""
	for pass := 0; pass < 2 && st.Done < st.Lines; pass++ { // a line left without an answer is asked once more
		for from := 0; from < len(st.Entries); {
			var batch []*entry
			for from < len(st.Entries) && len(batch) < per {
				if e := &st.Entries[from]; !e.Done {
					batch = append(batch, e)
				}
				from++
			}
			if len(batch) == 0 {
				break
			}
			if err := s.batch(ctx, st, batch); err != nil {
				return err
			}
			st.count()
			if err := s.keep(st); err != nil {
				return err
			}
			progress(float64(st.Done) / float64(st.Lines))
		}
	}
	st.Unsolved = st.Lines - st.Done
	if st.Done == 0 {
		return &Fault{Code: llm.FaultAnswer}
	}
	vtt := track(st.Entries)
	if vtt == nil {
		return Failed("ai_no_lines")
	}
	// Under the lock: a translation forgotten meanwhile leaves no track.
	s.files.Lock()
	defer s.files.Unlock()
	if _, err := s.current(st.File, st.Run); err != nil {
		return err
	}
	if _, err := s.o.Store.SaveTranslated(st.File, st.To, st.Forced, vtt); err != nil {
		return err
	}
	for _, e := range st.Entries {
		if e.Wide > 0 {
			_ = os.Remove(s.picture(st, e.N))
		}
	}
	st.Status, st.Code, st.Entries = statusDone, "", nil // the track holds them
	return s.save(st)
}

func (st *state) count() {
	st.Done = 0
	for _, e := range st.Entries {
		if e.Done {
			st.Done++
		}
	}
}

// batch translates some lines. One the model declines, or an answer cut short,
// is asked again in halves: a single line refused does not lose the others.
func (s *Service) batch(ctx context.Context, st *state, lines []*entry) error {
	c, model, err := s.ready()
	if err != nil {
		return Failed("ai_off")
	}
	if c.Destination() != st.Destination {
		return Failed("ai_changed") // the agreement was for another
	}
	r := Request{To: languageNames[st.To], Film: st.Title}
	for _, e := range lines {
		l := Line{N: e.N, Text: e.Text}
		if e.Wide > 0 {
			if l.Picture, err = os.ReadFile(s.picture(st, e.N)); err != nil {
				return errForgotten
			}
		}
		r.Lines = append(r.Lines, l)
	}
	for i := lines[0].N - 2; i >= 0 && len(r.Before) < 4; i-- {
		if e := st.Entries[i]; e.Out != "" {
			r.Before = append([]string{e.Out}, r.Before...)
		}
	}
	// A call weighs nothing on this machine, unless the model runs on it too.
	if c.Home() {
		if err := yield.Wait(ctx, 0); err != nil {
			return err
		}
	}
	got, use, err := model.Translate(ctx, r)
	st.Used.Add(use)
	if usd, ok := c.Cost(use); ok {
		st.USD, st.Priced = st.USD+usd, true
	}
	switch {
	case errors.Is(err, llm.ErrDeclined) || errors.Is(err, llm.ErrShort):
		if len(lines) == 1 {
			return nil // left as it is, among the unsolved
		}
		half := len(lines) / 2
		if err := s.batch(ctx, st, lines[:half]); err != nil {
			return err
		}
		return s.batch(ctx, st, lines[half:])
	case err != nil:
		return err
	}
	by := map[int]Reply{}
	for _, g := range got {
		by[g.N] = g
	}
	for _, e := range lines {
		if g, ok := by[e.N]; ok {
			e.Done, e.Out = true, tidy(g.Text)
		}
	}
	return nil
}

// tidy keeps a translation to lines of text.
func tidy(s string) string {
	var out []string
	for l := range strings.Lines(strings.ReplaceAll(s, `\n`, "\n")) {
		l = strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return ' '
			}
			return r
		}, l))
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
