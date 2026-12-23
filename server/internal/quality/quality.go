// Package quality examines the library and tells the administrator which files
// are not what they claim, or will play badly (ADR 0072).
//
// It reads, and never writes, in a library. It starts from what the analysis
// already knows, then looks at excerpts; it reads a whole file only when asked.
// What it is not sure of, it says so. Private spaces are never examined.
//
// The guardian (ADR 0032) says whether a file is still what it was; the playback
// doctor (ADR 0040) says why a playback stuttered; this package says whether the
// file was good to begin with.
package quality

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/id"
)

// ModuleID is the module in the catalogue.
const ModuleID = "library.quality"

// The versions of the checks: raised when they change, so that files are looked
// at again.
const (
	FactsVersion   = 1
	SamplesVersion = 1
)

// Kind is what is wrong with a file.
type Kind string

// The kinds of findings (quality_findings.kind).
const (
	Unreadable    Kind = "unreadable"
	Truncated     Kind = "truncated"
	Damaged       Kind = "damaged"
	Definition    Kind = "definition"
	AudioOffset   Kind = "audio_offset"
	TrackLanguage Kind = "track_language"
	DefaultTrack  Kind = "default_track"
	Duplicate     Kind = "duplicate"
)

// Kinds lists them, the most serious first.
var Kinds = []Kind{Unreadable, Truncated, Damaged, AudioOffset, Definition, TrackLanguage, DefaultTrack, Duplicate}

// Which step of the work finds which kinds.
var (
	factKinds   = []Kind{Unreadable, TrackLanguage, DefaultTrack}
	sampleKinds = []Kind{Truncated, Damaged, Definition, AudioOffset}
)

// FactKinds are found from the analysis alone, ReadKinds by reading the whole
// file: what the store replaces when it saves them.
func FactKinds() []Kind { return factKinds }

// ReadKinds: see FactKinds.
func ReadKinds() []Kind { return []Kind{Damaged} }

// Certainty is how sure a finding is: measured, or a suspicion to check.
type Certainty string

// The two of them.
const (
	Certain   Certainty = "certain"
	Suspected Certainty = "suspected"
)

// Reasons say which rule found it (Evidence.Reason).
const (
	ReasonNoLanguage   = "no_language"       // several soundtracks, this one says no language
	ReasonContradicts  = "contradicts_title" // the track's title names another language
	ReasonManyDefaults = "several_defaults"
	ReasonCommentary   = "commentary_default" // audio description or commentary plays first
	ReasonForcedUnsaid = "forced_not_marked"  // a subtitle called forced, not marked so
	ReasonIdentical    = "identical_files"    // same content, by the guardian's sums
	ReasonSameKind     = "same_version"       // same title, edition, definition and languages
)

// Evidence is what a finding rests on. Each kind fills what it measured.
type Evidence struct {
	Reason string `json:"reason,omitempty"`
	// Message is the engine's first complaint.
	Message string `json:"message,omitempty"`
	Errors  int    `json:"errors,omitempty"`
	// Whole: the whole file was read, not excerpts.
	Whole bool `json:"whole,omitempty"`
	// Checked excerpts or pictures, and those with a problem.
	Checked int     `json:"checked,omitempty"`
	Bad     int     `json:"bad,omitempty"`
	AtMs    []int64 `json:"at_ms,omitempty"`
	// DeclaredMs and EndMs: the announced duration, and where the file stops. No
	// EndMs: nothing at all where the end should be.
	DeclaredMs int64  `json:"declared_ms,omitempty"`
	EndMs      *int64 `json:"end_ms,omitempty"`
	// Contrast of the finest details over the noise, in dB, for each picture.
	Contrast []float64 `json:"contrast_db,omitempty"`
	Width    int       `json:"width,omitempty"`
	Height   int       `json:"height,omitempty"`
	// Tracks the finding is about.
	Track *TrackRef `json:"track,omitempty"`
	Other *TrackRef `json:"other_track,omitempty"`
	// OffsetMs is how much later Track is than Other, in each excerpt.
	OffsetMs []int64 `json:"offset_ms,omitempty"`
	// Named is the language the track's title names.
	Named string `json:"named_language,omitempty"`
	// Files of a duplicate, this one included.
	Files []DuplicateFile `json:"files,omitempty"`
}

// TrackRef names a track: its number among those of its kind, from 1.
type TrackRef struct {
	Index    int    `json:"index"`
	Kind     string `json:"kind"`
	Number   int    `json:"number"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
}

// DuplicateFile is one of the files of the same title.
type DuplicateFile struct {
	FileID     string `json:"file_id"`
	Library    string `json:"library"`
	RelPath    string `json:"path"`
	Size       int64  `json:"size_bytes"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Codec      string `json:"codec,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
}

// Finding is something wrong with a file.
type Finding struct {
	FileID    id.ID
	Kind      Kind
	Subject   string
	Certainty Certainty
	Evidence  Evidence
	Signature string
}

// File is a file to examine, as the analysis knows it.
type File struct {
	ID      id.ID
	Root    string
	RelPath string
	Size    int64
	MTimeMs int64
	// Personal: the family's own videos, where tracks are not expected to say
	// their language.
	Personal   bool
	Unreadable bool   // the analysis could not open it
	Error      string // why
	AnalyzedAt int64  // of the analysis, in ms
	Duration   time.Duration
	Streams    []Stream
	// ReadSame: this very file was read whole. Excerpts know less.
	ReadSame bool
}

// Signature is the file as examined.
func (f File) Signature() string {
	return strconv.FormatInt(f.Size, 10) + ":" + strconv.FormatInt(f.MTimeMs, 10)
}

// Stream is a track, as the analysis knows it.
type Stream struct {
	Index         int
	Kind          string // video, audio, subtitle
	Codec         string
	Width, Height int
	HDR           bool
	Interlaced    bool
	Language      string
	Title         string
	Default       bool
	Forced        bool
}

// Heard counts what the engine complained about, and keeps its first words.
type Heard struct {
	Errors int
	First  string
}

// Tail is what the last seconds of a file hold: where each track stops.
type Tail struct {
	Ends map[int]time.Duration
	Heard
}

// Decoded is what decoding a part of a file gave: how far it went, and where the
// first complaint came, both from the start of what was read.
type Decoded struct {
	Heard
	End, FirstAt time.Duration
}

// Inspector reads excerpts of a file, and writes nothing.
type Inspector interface {
	KeyPicture(ctx context.Context, f File, stream, width, height int, at time.Duration) ([]uint16, error)
	TwoSoundtracks(ctx context.Context, f File, a, b, rate int, at, length time.Duration) (first, second []float64, err error)
	Tail(ctx context.Context, f File, streams []int, from time.Duration) (Tail, error)
	// Decode decodes a part of the file, or all of it when length is 0.
	Decode(ctx context.Context, f File, streams []int, at, length time.Duration, progress func(time.Duration)) (Decoded, error)
}

// Store is what the module remembers (sqlstore). No method ever returns
// anything of a private space.
type Store interface {
	// FactsDue lists the files the rules on the analysis were not applied to
	// since it was made; SamplesDue those whose excerpts were not looked at.
	FactsDue(ctx context.Context, version, limit int) ([]File, error)
	SamplesDue(ctx context.Context, version, limit int) ([]File, error)
	// File is one of the files that may be examined.
	File(ctx context.Context, file id.ID) (File, bool, error)
	SaveFacts(ctx context.Context, f File, found []Finding, version int, at time.Time) error
	SaveSamples(ctx context.Context, f File, kinds []Kind, found []Finding, version int, at time.Time) error

	// Copies lists the files of the titles that have several.
	Copies(ctx context.Context) ([]Copy, error)
	SaveDuplicates(ctx context.Context, found []Finding, at time.Time) error

	AskRead(ctx context.Context, file id.ID, job string, at time.Time) error
	SaveRead(ctx context.Context, f File, errors int, found []Finding, at time.Time) error
	ForgetRead(ctx context.Context, file id.ID) error

	Counts(ctx context.Context, version int) (Counts, error)
	Findings(ctx context.Context, kind Kind, ignored bool, limit int) ([]FindingView, error)
	SetIgnored(ctx context.Context, finding id.ID, at *time.Time) (bool, error)
	Files(ctx context.Context, query string, limit int) ([]FileView, error)
	// Reads lists the files waiting to be read whole, with their job.
	Reads(ctx context.Context) ([]FileView, error)
	Purge(ctx context.Context) error
}

// Error is an answer the API gives as is.
type Error struct {
	Code    string
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// The refusals.
var (
	ErrOff      = &Error{"module_disabled", 403, "the quality control module is off"}
	ErrNotFound = &Error{"not_found", 404, "Resource not found"}
	ErrNoEngine = &Error{"unavailable", 503, "no FFmpeg to read files with"}
)

// Options wires the module.
type Options struct {
	Store Store
	// Inspector reads the files. Nil without an engine: only what the analysis
	// knows is checked.
	Inspector Inspector
	// Broken tells an engine that did not start from a file it could not read: such a file was not checked.
	Broken func(error) bool
	// Start asks for a pass, Read for the reading of a whole file: jobs.
	Start func(ctx context.Context) (job string, err error)
	Read  func(ctx context.Context, file id.ID) (job string, err error)
	// Live tells whether a job is still to end: one cancelled, or failed for
	// good, leaves nothing waiting.
	Live func(ctx context.Context, job string) bool
	// Publish tells the administrators something changed (quality.updated).
	Publish func()
	Logger  *slog.Logger
	Now     func() time.Time
}

// Service examines the library.
type Service struct {
	o  Options
	on atomic.Bool

	mu       sync.Mutex
	pass     passState
	progress map[id.ID]float64 // the whole files being read
}

type passState struct {
	running bool
	file    string
	started time.Time
}

// New returns the service, off.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Broken == nil {
		o.Broken = func(error) bool { return false }
	}
	if o.Publish == nil {
		o.Publish = func() {}
	}
	return &Service{o: o, progress: map[id.ID]float64{}}
}

// On reports whether the module is on.
func (s *Service) On() bool { return s.on.Load() }

func (s *Service) now() time.Time { return s.o.Now().UTC().Truncate(time.Millisecond) }
