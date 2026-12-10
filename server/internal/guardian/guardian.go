// Package guardian is the library guardian (ADR 0032): it makes "the
// library is sacred" visible and checkable.
//
//   - Checksums: a SHA-256 of every file, read slowly in the background and
//     never while someone watches, then verified every few months. A change
//     of size or date is a replacement; the same size and date with another
//     content is a corruption.
//   - Disks: which disk each library source lives on, its free space,
//     whether it is absent or read-only, and SMART when a report is there.
//   - Loss: what would be lost if a disk died, and what has a copy elsewhere.
//
// It never writes in a library and needs no privilege: SMART reports are
// dropped by an optional root timer (deploy/smart), never run from here.
package guardian

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// Defaults (ADR 0032 §2).
const (
	DefaultRateMiB    = 25
	DefaultVerifyDays = 90
	// PassBudget bounds one pass: the hourly job gives the disk back.
	PassBudget = 50 * time.Minute
	// retryUnreadable and recheckMismatch: how soon a file in trouble is
	// read again.
	retryUnreadable = 24 * time.Hour
	recheckMismatch = 7 * 24 * time.Hour
	// candidatesPerPass bounds the list loaded at the start of a pass.
	candidatesPerPass = 5000
)

// File states (file_checksums.state).
const (
	StateOK         = "ok"
	StateMismatch   = "mismatch"
	StateUnreadable = "unreadable"
)

// Event kinds (guardian_events.kind).
const (
	EventCorrupted      = "corrupted"
	EventUnstable       = "unstable"
	EventUnreadable     = "unreadable"
	EventReplaced       = "replaced"
	EventRewritten      = "rewritten"
	EventRecovered      = "recovered"
	EventAccepted       = "accepted"
	EventDiskAbsent     = "disk_absent"
	EventReadOnly       = "read_only"
	EventLowSpace       = "low_space"
	EventSmartFailing   = "smart_failing"
	EventSmartDegrading = "smart_degrading"
	EventSmartStale     = "smart_stale"
	EventIOErrors       = "io_errors"
)

// Severities.
const (
	Info     = "info"
	Warning  = "warning"
	Critical = "critical"
)

// Candidate is a file to read: its place, what the scanner last saw, and
// the reference sum if there is one.
type Candidate struct {
	FileID   id.ID
	SourceID id.ID
	Root     string
	RelPath  string
	Size     int64
	MTimeMs  int64
	Ref      *Checksum
	// Private: in an account's own space. Its name is never shown to the administrators (logs, the pass
	// under way, alerts) (audit V1, 7.5).
	Private bool
}

// shown is the file's name as the administrators may read it.
func (c Candidate) shown() string {
	if c.Private {
		return "(espace privé)"
	}
	return c.RelPath
}

// Checksum is the reference sum of a file and the state it had when read.
type Checksum struct {
	FileID     id.ID
	Digest     []byte
	Size       int64
	MTimeNs    int64
	CTimeNs    int64 // 0: unknown on this system
	State      string
	SeenDigest []byte
	Detail     string
	HashedAt   time.Time
	VerifiedAt time.Time
	DueAt      time.Time
}

// Event is something the guardian saw. Warnings and critical events are
// alerts while neither acknowledged nor resolved.
type Event struct {
	ID             id.ID
	Kind           string
	Severity       string
	FileID         *id.ID
	DiskID         *id.ID
	Detail         string
	At             time.Time
	AcknowledgedAt *time.Time
	ResolvedAt     *time.Time
	// Filled when listed: where the file is, the disk's label.
	SourceID  *id.ID
	RelPath   string
	DiskLabel string
}

// Counts sum up the checksums.
type Counts struct {
	Files      int   // present files of the libraries
	Bytes      int64 // their size
	Hashed     int   // with a reference sum
	HashedB    int64
	Due        int // to read now: never read, changed, or due again
	DueBytes   int64
	Mismatch   int
	Unreadable int
	LastPassAt *time.Time
}

// ProblemFile is a file whose last read went wrong.
type ProblemFile struct {
	FileID     id.ID
	SourceID   id.ID
	RelPath    string
	Size       int64
	State      string
	Detail     string
	VerifiedAt time.Time
}

// SumLine is one line of a sha256sums list.
type SumLine struct {
	RelPath string
	Digest  []byte
}

// SourceRef is a library source as the guardian needs it.
type SourceRef struct {
	ID     id.ID
	Root   string
	Online bool
}

// Store is the guardian's persistence (sqlstore).
type Store interface {
	Candidates(ctx context.Context, now time.Time, limit int) ([]Candidate, error)
	SaveChecksum(ctx context.Context, c Checksum) error
	Checksum(ctx context.Context, fileID id.ID) (Checksum, bool, error)
	FileOf(ctx context.Context, fileID id.ID) (sourceID id.ID, relPath string, err error)
	Counts(ctx context.Context, now time.Time) (Counts, error)
	ProblemFiles(ctx context.Context, limit int) ([]ProblemFile, error)
	SourceSums(ctx context.Context, sourceID id.ID) ([]SumLine, error)

	AddEvent(ctx context.Context, e Event) error
	// OpenEvent returns the open alert of this kind about this file or disk.
	OpenEvent(ctx context.Context, kind string, fileID, diskID *id.ID) (Event, bool, error)
	// Resolve closes the open alerts of these kinds about a file or a disk.
	Resolve(ctx context.Context, kinds []string, fileID, diskID *id.ID, at time.Time) (int, error)
	Acknowledge(ctx context.Context, eventID id.ID, at time.Time) (bool, error)
	Alerts(ctx context.Context, limit int) ([]Event, error)
	RecentEvents(ctx context.Context, limit int) ([]Event, error)

	Disks(ctx context.Context) ([]DiskRecord, error)
	SaveDisks(ctx context.Context, seen []DiskRecord, links []SourceLink, online []id.ID, at time.Time) ([]DiskRecord, error)
	Links(ctx context.Context) ([]SourceLink, error)
	LossFiles(ctx context.Context) ([]LossFile, error)
}

// ErrNotFound: no such file, disk or alert.
var ErrNotFound = errors.New("guardian: not found")

// ErrNothingToAccept: the file has no different content to accept.
var ErrNothingToAccept = errors.New("guardian: nothing to accept")

// Options wires the guardian.
type Options struct {
	Store   Store
	Sources func(ctx context.Context) ([]SourceRef, error)
	// DataDir is the server's own data: its disk is watched too.
	DataDir string
	// RateMiB caps reading, in MiB/s; 0 stops the checksums.
	RateMiB int
	// VerifyEvery is how often a file is read again.
	VerifyEvery time.Duration
	// SmartDir holds smartctl --json reports dropped by deploy/smart.
	SmartDir string
	// Locate finds the volume and disks of a path (default: this system's).
	Locate func(path string) (Volume, error)
	// Publish tells the admins something changed (guardian.updated).
	Publish func()
	Logger  *slog.Logger
	Now     func() time.Time
}

// Service runs the guardian.
type Service struct {
	o   Options
	log *slog.Logger

	mu    sync.Mutex
	busy  func(ctx context.Context) (bool, error)
	state PassState
}

// PassState is what the checksum pass is doing now.
type PassState struct {
	Running   bool       `json:"running"`
	Paused    bool       `json:"paused"` // someone is watching
	File      string     `json:"-"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	ReadBytes int64      `json:"read_bytes"`
}

// New returns the guardian.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.VerifyEvery <= 0 {
		o.VerifyEvery = DefaultVerifyDays * 24 * time.Hour
	}
	if o.Locate == nil {
		o.Locate = locateSystem
	}
	if o.Publish == nil {
		o.Publish = func() {}
	}
	return &Service{o: o, log: o.Logger}
}

// SetBusy tells the guardian when someone is watching or a conversion
// runs: it pauses meanwhile (ADR 0032 §2).
func (s *Service) SetBusy(f func(ctx context.Context) (bool, error)) {
	s.mu.Lock()
	s.busy = f
	s.mu.Unlock()
}

// Enabled reports whether checksums are read at all.
func (s *Service) Enabled() bool { return s.o.RateMiB > 0 }

// RateMiB is the read cap.
func (s *Service) RateMiB() int { return s.o.RateMiB }

// VerifyEvery is the verification period.
func (s *Service) VerifyEvery() time.Duration { return s.o.VerifyEvery }

func (s *Service) now() time.Time { return s.o.Now().UTC().Truncate(time.Millisecond) }

// Busy tells whether someone is watching or listening, as SetBusy was told:
// other background readers of the disks (the music loudness) pause on it too.
func (s *Service) Busy(ctx context.Context) bool { return s.isBusy(ctx) }

func (s *Service) isBusy(ctx context.Context) bool {
	s.mu.Lock()
	f := s.busy
	s.mu.Unlock()
	if f == nil {
		return false
	}
	b, err := f(ctx)
	return err == nil && b
}

func (s *Service) setState(f func(*PassState)) {
	s.mu.Lock()
	f(&s.state)
	s.mu.Unlock()
}

// Pass returns what the checksum pass is doing.
func (s *Service) Pass() PassState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func ptr[T any](v T) *T { return &v }
