package quality

import (
	"context"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
)

const (
	maxFindings = 500
	maxFiles    = 20
)

// Counts sum up what was checked (sqlstore).
type Counts struct {
	Files   int // that may be examined
	Checked int // whose excerpts were read, and unchanged since
	LastAt  *time.Time
	Open    map[Kind]int
	Ignored map[Kind]int
}

// Overview is the state of the module.
type Overview struct {
	Files     int         `json:"files"`
	Checked   int         `json:"checked"`
	LastAt    *time.Time  `json:"last_checked_at,omitempty"`
	CanRead   bool        `json:"can_read"` // there is an engine to read files with
	Pass      PassView    `json:"pass"`
	Kinds     []KindCount `json:"kinds"`
	Reads     []FileView  `json:"reads"` // whole files being read, or waiting
	OpenTotal int         `json:"open"`
	Ignored   int         `json:"ignored"`
}

// PassView is the pass under way.
type PassView struct {
	Running   bool       `json:"running"`
	File      string     `json:"file,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
}

// KindCount counts the findings of a kind.
type KindCount struct {
	Kind    Kind `json:"kind"`
	Open    int  `json:"open"`
	Ignored int  `json:"ignored"`
}

// FileView is a file, as the administrator reads it.
type FileView struct {
	ID        string `json:"id"`
	LibraryID string `json:"library_id"`
	Library   string `json:"library"`
	RelPath   string `json:"path"`
	Size      int64  `json:"size_bytes"`
	Title     string `json:"title,omitempty"`
	Year      *int   `json:"year,omitempty"`
	Season    *int   `json:"season,omitempty"`
	Episode   *int   `json:"episode,omitempty"`
	// ItemID is the title's page.
	ItemID    string     `json:"item_id,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// ReadAsked: waiting to be read whole, or being read (Progress).
	ReadAsked  bool       `json:"read_asked"`
	Progress   *float64   `json:"read_progress,omitempty"`
	ReadAt     *time.Time `json:"read_at,omitempty"`
	ReadErrors int        `json:"read_errors"`
	Job        string     `json:"read_job_id,omitempty"`
}

// FindingView is a finding, as the administrator reads it.
type FindingView struct {
	ID        string     `json:"id"`
	Kind      Kind       `json:"kind"`
	Certainty Certainty  `json:"certainty"`
	Evidence  Evidence   `json:"evidence"`
	File      FileView   `json:"file"`
	FoundAt   time.Time  `json:"found_at"`
	IgnoredAt *time.Time `json:"ignored_at,omitempty"`
}

// Overview sums up the checks.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	if !s.On() {
		return Overview{}, ErrOff
	}
	c, err := s.o.Store.Counts(ctx, SamplesVersion)
	if err != nil {
		return Overview{}, err
	}
	reads, err := s.waiting(ctx)
	if err != nil {
		return Overview{}, err
	}
	o := Overview{Files: c.Files, Checked: c.Checked, LastAt: c.LastAt, CanRead: s.o.Inspector != nil, Reads: reads}
	for _, k := range Kinds {
		o.Kinds = append(o.Kinds, KindCount{Kind: k, Open: c.Open[k], Ignored: c.Ignored[k]})
		o.OpenTotal += c.Open[k]
		o.Ignored += c.Ignored[k]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pass.running {
		at := s.pass.started
		o.Pass = PassView{Running: true, File: s.pass.file, StartedAt: &at}
	}
	return o, nil
}

func (s *Service) withProgress(l []FileView) []FileView {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range l {
		if file, err := id.Decode(id.File, l[i].ID); err == nil {
			if p, ok := s.progress[file]; ok {
				l[i].Progress = &p
			}
		}
	}
	return l
}

// Findings lists the findings of a kind ("" for all), still open or ignored.
func (s *Service) Findings(ctx context.Context, kind Kind, ignored bool) ([]FindingView, error) {
	if !s.On() {
		return nil, ErrOff
	}
	if kind != "" && !slices.Contains(Kinds, kind) {
		return nil, &Error{"invalid_request", 400, "unknown kind"}
	}
	return s.o.Store.Findings(ctx, kind, ignored, maxFindings)
}

// Files looks files up by their title or path, to have one read whole.
func (s *Service) Files(ctx context.Context, query string) ([]FileView, error) {
	if !s.On() {
		return nil, ErrOff
	}
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 200 {
		return []FileView{}, nil
	}
	l, err := s.o.Store.Files(ctx, query, maxFiles)
	return s.withProgress(l), err
}

// SetIgnored sets a finding aside, or brings it back. It stays aside while the
// file is the same.
func (s *Service) SetIgnored(ctx context.Context, finding id.ID, ignored bool) error {
	if !s.On() {
		return ErrOff
	}
	var at *time.Time
	if ignored {
		t := s.now()
		at = &t
	}
	ok, err := s.o.Store.SetIgnored(ctx, finding, at)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	s.o.Publish()
	return nil
}

// CheckNow asks for a pass.
func (s *Service) CheckNow(ctx context.Context) (string, error) {
	if !s.On() {
		return "", ErrOff
	}
	if s.o.Start == nil {
		return "", &Error{"unavailable", 503, "no job queue"}
	}
	return s.o.Start(ctx)
}

// AskRead asks for a whole file to be read.
func (s *Service) AskRead(ctx context.Context, file id.ID) (string, error) {
	if !s.On() {
		return "", ErrOff
	}
	if s.o.Inspector == nil || s.o.Read == nil {
		return "", ErrNoEngine
	}
	_, ok, err := s.o.Store.File(ctx, file)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotFound
	}
	job, err := s.o.Read(ctx, file)
	if err != nil {
		return "", err
	}
	if err := s.o.Store.AskRead(ctx, file, job, s.now()); err != nil {
		return "", err
	}
	s.o.Publish()
	return job, nil
}

// waiting lists the whole files being read or waiting for it.
func (s *Service) waiting(ctx context.Context) ([]FileView, error) {
	l, err := s.o.Store.Reads(ctx)
	if err != nil {
		return nil, err
	}
	out := []FileView{}
	for _, f := range l {
		if s.o.Live != nil && !s.o.Live(ctx, f.Job) {
			file, err := id.Decode(id.File, f.ID)
			if err != nil {
				return nil, err
			}
			if err := s.o.Store.ForgetRead(ctx, file); err != nil {
				return nil, err
			}
			continue
		}
		out = append(out, f)
	}
	return s.withProgress(out), nil
}
