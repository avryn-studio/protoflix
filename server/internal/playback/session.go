package playback

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/readahead"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// Session timings (flows.md §8).
const (
	TokenTTL    = 4 * time.Hour
	RenewAfter  = 3 * time.Hour
	StallAfter  = 30 * time.Second
	ExpireAfter = 5 * time.Minute
	// saveEvery bounds durable progress writes while playing (§9).
	saveEvery = 10 * time.Second
	// completedAt: share of the duration from which a work is watched.
	completedAt = 0.90
)

// Error is a playback error with a stable API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrorCode is the API code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the HTTP status.
func (e *Error) HTTPStatus() int { return e.Status }

// Errors.
var (
	ErrNotFound      = &Error{"not_found", 404, "playback session not found"}
	ErrEnded         = &Error{"session_ended", 409, "this playback session has ended"}
	ErrNeedsEngine   = &Error{"transcoder_unavailable", 503, "this file needs a conversion the server cannot do at the moment: see the plan reasons"}
	ErrNotHLS        = &Error{"validation_failed", 422, "this session plays the file directly: the player seeks by itself"}
	ErrBadTrack      = &Error{"validation_failed", 422, "unknown audio or subtitle track for this version"}
	ErrStorage       = &Error{"storage_offline", 503, "the disk or share holding this file is offline"}
	ErrFileGone      = &Error{"media_unavailable", 409, "the file is no longer on disk"}
	errInvalidUpdate = &Error{"validation_failed", 422, "invalid position or progress update"}
	ErrUnreadable    = &Error{"media_unreadable", 422, "this file could not be read"}
	ErrConversion    = &Error{"transcode_failed", 502, "the media conversion failed"}
	ErrTooManyRuns   = &Error{"resources_exhausted", 503, "this account already holds as many conversions as it may: stop one first"}
	// ErrUnknownSubtitle: a name that is not a text track of the session.
	ErrUnknownSubtitle = &Error{"not_found", 404, "no such subtitle track"}
)

// Record is a stored session.
type Record struct {
	ID, AccountID, ItemID, VersionID, FileID id.ID
	DeviceID                                 *id.ID
	Mode                                     Mode
	Plan                                     Plan
	State                                    string
	Network                                  string
	PositionMs, DurationMs                   int64
	Completed                                bool
	ProgressSavedAt                          time.Time
	StartedAt, LastActivity                  time.Time
	EndedAt                                  *time.Time
}

// PositionAt is when the position of a session ended at now was last reached,
// by this server's clock: what its durable progress is dated. A player left in
// pause for an hour, then closed, does not come after what was watched
// elsewhere meanwhile. While playing, the position is saved every saveEvery
// only: the last one came at most that long after the last save.
func (r Record) PositionAt(now time.Time) time.Time {
	at := r.ProgressSavedAt
	if r.State != "paused" {
		at = at.Add(saveEvery)
	}
	if at.After(now) {
		return now
	}
	return at
}

// HeldConversion is a live conversion of an account.
type HeldConversion struct {
	SessionID id.ID
	DeviceID  *id.ID
}

// MaxConversionsPerAccount keeps one account from taking every conversion
// slot of the server, the others getting only refusals.
const MaxConversionsPerAccount = 2

// FileRef is what the media endpoint needs to serve a session's file.
type FileRef struct {
	SessionID, AccountID id.ID
	Ended                bool
	LastActivity         time.Time
	Root, RelPath        string
	Size, MTime          int64
	Present, Online      bool
}

// Update is an accepted progress event.
type Update struct {
	SessionID     id.ID
	PositionMs    int64
	State         string
	Seq           int64
	ClientEventAt time.Time // orders the events of one session, nothing else: the device's clock may be wrong
	Completed     bool
	Save          bool // also write the durable progress, dated Now
	Now           time.Time
}

// Store persists sessions and progress.
type Store interface {
	Create(ctx context.Context, r Record) error
	LiveConversions(ctx context.Context, accountID id.ID, since time.Time) ([]HeldConversion, error)
	Get(ctx context.Context, sessionID id.ID) (Record, error) // ErrNotFound
	File(ctx context.Context, sessionID id.ID) (FileRef, error)
	Touch(ctx context.Context, sessionID id.ID, now time.Time) error
	// Progress applies an event if it is newer than the stored one; the
	// durable progress and history are written in the same transaction.
	Progress(ctx context.Context, r Record, u Update, firstCompletion bool) (bool, error)
	End(ctx context.Context, r Record, state, reason string, now time.Time) error
	// Ended returns finished sessions, the latest first, from a position (nil: the start).
	Ended(ctx context.Context, startedBefore *time.Time, idBefore []byte, limit int) ([]EndedRecord, error)
	// AddEvent keeps a moment of a session; Events returns them in order.
	AddEvent(ctx context.Context, sessionID id.ID, ev SessionEvent) error
	Events(ctx context.Context, sessionID id.ID) ([]SessionEvent, error)
	// HistoryRetention returns the days finished sessions are kept; nil: for good.
	HistoryRetention(ctx context.Context) (*int, error)
	SetHistoryRetention(ctx context.Context, days *int, by id.ID, at time.Time) error
	// TranscodePlacement returns the administrator's choices for several
	// chains (ADR 0061); nil: none saved, the defaults.
	TranscodePlacement(ctx context.Context) (*transcoding.Placement, error)
	SetTranscodePlacement(ctx context.Context, p transcoding.Placement, by id.ID, at time.Time) error
	// TranscodeHybrid returns the administrator's choice of hybrid
	// conversions; nil: never set (off).
	TranscodeHybrid(ctx context.Context) (*bool, error)
	SetTranscodeHybrid(ctx context.Context, on bool, by id.ID, at time.Time) error
	// WhenTooSlow returns what a conversion that cannot keep up does ("": the
	// default, best quality); SetWhenTooSlow changes it (keepup.go).
	WhenTooSlow(ctx context.Context) (string, error)
	SetWhenTooSlow(ctx context.Context, value string, by id.ID, at time.Time) error
	// ReleaseAhead returns the lead, in minutes, past which a card's
	// conversion gives its place back (transcoding release.go); nil: never set.
	ReleaseAhead(ctx context.Context) (*int, error)
	// PlaybackFirst: whether the background gives way to what is watched (ADR
	// 0068; true when never set).
	PlaybackFirst(ctx context.Context) (bool, error)
	SetPlaybackFirst(ctx context.Context, on bool, by id.ID, at time.Time) error
	SetReleaseAhead(ctx context.Context, minutes int, by id.ID, at time.Time) error
	// TranscodePolicy returns the power mode and its detail (ADR 0062); nil:
	// never set, the older settings stand. TranscodeBench returns the quick
	// bench's result; nil: never run.
	TranscodePolicy(ctx context.Context) (*transcoding.Policy, error)
	SetTranscodePolicy(ctx context.Context, p transcoding.Policy, by id.ID, at time.Time) error
	TranscodeBench(ctx context.Context) (*transcoding.Bench, error)
	SetTranscodeBench(ctx context.Context, b transcoding.Bench, by id.ID, at time.Time) error
	// DeleteEnded removes finished sessions, those ended before a time if given.
	DeleteEnded(ctx context.Context, before *time.Time) (int64, error)
	// ExpireIdle ends idle sessions and returns them.
	ExpireIdle(ctx context.Context, idleBefore, now time.Time) ([]id.ID, error)
	// EndOrphanRuns ends live sessions that need a conversion: their
	// process died with the previous server (flows: renegotiation).
	EndOrphanRuns(ctx context.Context, now time.Time) (int, error)
	// Live lists the sessions active since idleBefore, the latest first.
	Live(ctx context.Context, idleBefore time.Time, limit int) ([]LiveRecord, error)
	// AddRefusal keeps what a device never showed (ADR 0065), counting it
	// again when already known; Refusals returns a device's, AllRefusals
	// every device's, ClearRefusals forgets a device's.
	AddRefusal(ctx context.Context, deviceID id.ID, r Refusal) error
	Refusals(ctx context.Context, deviceID id.ID) ([]Refusal, error)
	AllRefusals(ctx context.Context) ([]DeviceRefusals, error)
	ClearRefusals(ctx context.Context, deviceID id.ID) error
}

// Runner runs conversions (transcoding.Manager); nil without ffmpeg.
type Runner interface {
	Start(ctx context.Context, sessionID id.ID, spec transcoding.Spec) error
	Stop(sessionID id.ID)
	Info(sessionID id.ID) (transcoding.Info, bool)
	File(sessionID id.ID, name string) (string, bool)
	Active() []id.ID
	CanEncodeVideo() bool
	Hardware() transcoding.Hardware
}

// PositionReporter is a runner that keeps its work near what the player reaches.
type PositionReporter interface {
	Report(sessionID id.ID, position time.Duration, moving bool)
}

// SubtitleReader gives text tracks as WebVTT (transcoding.SubtitleCache);
// nil without ffmpeg.
type SubtitleReader interface {
	Read(ctx context.Context, src transcoding.SubtitleSource) (transcoding.SubtitleData, error)
}

// StyledReader readies a styled subtitle (ASS/SSA) to burn in: its script and
// its file's fonts (transcoding.SubtitleCache.Styled).
type StyledReader interface {
	Styled(ctx context.Context, src transcoding.SubtitleSource, fonts []int) (transcoding.StyledSubtitle, error)
}

// Media picks what to play (catalog.Service.Playable).
type Media func(ctx context.Context, p identity.Principal, itemID id.ID, versionID *id.ID) (catalog.Playable, error)

// Remote plays the files another server holds (ADR 0050): their source root
// starts with "federation:". The other server decides and converts; this one
// keeps the session, the resume point and the history, and relays. Its
// conversions go through the Runner the service is given, which knows them.
type Remote interface {
	// Owns: this source root is another server's.
	Owns(root string) bool
	// Begin opens the session over there for this one, and returns its plan.
	Begin(ctx context.Context, p identity.Principal, sessionID id.ID, m catalog.Playable, r Request) (Plan, error)
	// OpenFile reads a Direct Play file over there, size bytes long.
	OpenFile(ctx context.Context, sessionID id.ID, size int64) (io.ReadSeekCloser, error)
	// HLS is an output of the conversion over there, read as it comes.
	HLS(ctx context.Context, sessionID id.ID, name string) (io.ReadCloser, error)
	// Subtitle is a text track of the session over there.
	Subtitle(ctx context.Context, sessionID id.ID, name string, offsetMs int64) (SubtitleOutput, error)
	// Here: the session over there sends the file as it is, and this server
	// converts it (Request.Receiver was taken); its outputs are this server's.
	Here(sessionID id.ID) bool
	// Heartbeat keeps the session over there alive.
	Heartbeat(sessionID id.ID, positionMs int64, ev ProgressEvent)
	// Ended: the session is over here; it ends over there.
	Ended(sessionID id.ID)
}

// Service runs playback sessions.
type Service struct {
	// starting: one conversion start at a time per account, so that the account's cap is read and
	// taken in one go (audit V1, 11.3).
	startingMu sync.Mutex
	starting   map[id.ID]*sync.Mutex
	// opening: the sessions whose conversion may run before they are kept
	// (startPlaced, Remote.Begin): ExpireIdle leaves them alone.
	opening sync.Map

	remote            Remote
	convertHere       bool
	adapt             *adaptor
	doc               *Doctor
	store             Store
	media             Media
	signer            *Signer
	runner            Runner
	subtitles         SubtitleReader
	events            Publisher
	log               *slog.Logger
	allowExperimental bool
	voiceBoost        func(context.Context, identity.Principal) bool
	styledAsText      func(context.Context, identity.Principal) bool
	arrival           func(context.Context, id.ID) (catalog.Arrival, bool, error)
	readAhead         *readahead.Manager
	now               func() time.Time
	// listening: the songs played outside any session, by account and device (listening.go).
	listening listens
	// stopped holds the sessions an administrator stopped, with when: their player is told so (ErrStopped)
	// instead of "ended", which it would answer by opening a new session. Kept in memory: a restart forgets
	// them, and the player then only reads "ended".
	stopped sync.Map
	hybrid  HybridSwitch
	policy  PolicyRunner
	// enqueueBench: Options.EnqueueBench.
	enqueueBench func(ctx context.Context) (string, error)
	// policyGen counts the power mode's changes (ApplyPolicy).
	policyGen atomic.Int64
	// lowered: the size each session was last noted lowered to (keepup.go).
	lowered sync.Map
	// pace: the background gives way to what is played (giveway.go). Nil: it does not.
	pace *yield.Controller
}

// Options configure the service.
type Options struct {
	// AllowExperimental lets rules not yet measured by the compatibility
	// bench decide (compatibility-matrix.md). The bench does not exist
	// yet: without it, nothing would play.
	AllowExperimental bool
	Runner            Runner
	Subtitles         SubtitleReader
	Events            Publisher // optional: administrators follow the sessions
	Logger            *slog.Logger
	Now               func() time.Time
	// ReadAhead reads in front of direct play on slow disks (ADR 0029).
	// Nil: off.
	ReadAhead *readahead.Manager
	// Doctor keeps measures for the playback doctor (ADR 0040). Nil: none.
	Doctor *Doctor
	// VoiceBoost says whether the account asked for dialogue lifted when
	// the sound is folded to stereo. Nil: never.
	VoiceBoost func(context.Context, identity.Principal) bool
	// StyledAsText says whether the account wants styled subtitles (ASS/SSA)
	// as plain text rather than drawn into the picture. Nil: never.
	StyledAsText func(context.Context, identity.Principal) bool
	// Arrival says whether a file is still downloading, and how far it is
	// (ADR 0048). Nil: files are always whole.
	Arrival func(ctx context.Context, fileID id.ID) (catalog.Arrival, bool, error)
	// Remote plays the titles of linked servers (ADR 0050). Nil: none.
	Remote Remote
	// NoConvertHere: never offer to convert a linked server's file on this
	// server (PROTOFLIX_FEDERATION_CONVERT_HERE=0); it converts it or refuses.
	NoConvertHere bool
	// Hybrid turns the hybrid conversions on and off (transcoding.Manager;
	// TranscodeSettings). Nil: no conversions here.
	Hybrid HybridSwitch
	// Policy is the power mode's runner (transcoding.Manager; ADR 0062). Nil:
	// no conversions here.
	Policy PolicyRunner
	// EnqueueBench queues the quick bench as a job (transcoding.bench) and
	// returns its id; the job calls RunBench. Nil: no job queue.
	EnqueueBench func(ctx context.Context) (string, error)
	// Pace is told how the playbacks do, so that the background gives way to
	// them (ADR 0068). Nil: nobody is told.
	Pace *yield.Controller
}

// NewService returns a playback service.
func NewService(store Store, media Media, signer *Signer, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Doctor == nil {
		o.Doctor = NewDoctor(nil)
	}
	s := &Service{adapt: newAdaptor(), doc: o.Doctor, store: store, media: media, signer: signer, runner: o.Runner, subtitles: o.Subtitles, events: o.Events, log: o.Logger, allowExperimental: o.AllowExperimental, readAhead: o.ReadAhead, now: o.Now, voiceBoost: o.VoiceBoost, styledAsText: o.StyledAsText,
		arrival: o.Arrival, remote: o.Remote, convertHere: !o.NoConvertHere, hybrid: o.Hybrid, policy: o.Policy, enqueueBench: o.EnqueueBench, pace: o.Pace}
	s.pace.SetConversion(s.paceConversion)
	return s
}

// Request asks to play an item (PlaybackRequest in the contract).
type Request struct {
	ItemID          id.ID
	VersionID       *id.ID
	StartPositionMs int64
	AudioTrackID    string
	SubtitleTrackID *string
	Quality         string
	Client          ClientCaps
	// Follows: the session this device is playing, which this one is prepared
	// to follow (the next episode, during the credits). That one does not give
	// way to it under MaxConversionsPerAccount, and is not counted against it:
	// the client ends it when it switches.
	Follows *id.ID
	// Receiver: this server could convert the file itself, reading it from
	// the linked server that holds it (ADR 0050, conversion where it is
	// received); passed on with the request. Nil: that server converts or
	// refuses, as before.
	Receiver *Receiver
	// AsIs: the file goes out as it is, whatever the player can read: the
	// linked server that asked converts it (ADR 0050).
	AsIs bool
}

// ReasonConvertedByLink: an AsIs plan's reason.
const ReasonConvertedByLink = "converted_by_linked_server"

// AllOnCard: every picture converted is decoded and encoded by the card.
func (p Plan) AllOnCard() bool {
	seen := false
	for _, t := range p.Tracks {
		if t.Kind == "video" && t.Action == "transcode" {
			if !t.HWDecode || t.Encoder == "" || t.Encoder == "libx264" {
				return false
			}
			seen = true
		}
	}
	return seen
}

// Receiver is what a server that could convert a linked server's file says
// of it.
type Receiver struct {
	Hardware   bool  // its conversion would be all on its card (decoded and encoded)
	MaxBitrate int64 // the most an original may weigh, bits/s, for it to come in time
}

var qualityHeight = map[string]int{"2160p": 2160, "1080p": 1080, "720p": 720, "480p": 480}

// plan resolves the media and decides.
func (s *Service) plan(ctx context.Context, p identity.Principal, r Request) (catalog.Playable, Plan, error) {
	m, plan, _, err := s.planAll(ctx, p, r)
	return m, plan, err
}

// planAll resolves the media and decides; with every chain in use, the
// plans of each chain, best first (ADR 0061), the plan being the first.
func (s *Service) planAll(ctx context.Context, p identity.Principal, r Request) (catalog.Playable, Plan, []candidate, error) {
	m, plan, cands, err := s.decideAll(ctx, p, r)
	if len(cands) > 0 {
		plan = cands[0].plan
	}
	return m, plan, cands, err
}

func (s *Service) decideAll(ctx context.Context, p identity.Principal, r Request) (catalog.Playable, Plan, []candidate, error) {
	m, err := s.media(ctx, p, r.ItemID, r.VersionID)
	if err != nil {
		return m, Plan{}, nil, err
	}
	streams := m.Streams
	var external map[int]string
	if len(m.Sidecars) > 0 {
		streams = slices.Clone(m.Streams)
		external = make(map[int]string, len(m.Sidecars))
		for _, sc := range m.Sidecars {
			streams = append(streams, sc.Stream)
			external[sc.Stream.Index] = sc.Ref()
		}
	}
	in := Input{Container: m.Container, BitRate: m.BitRate, Streams: streams, ExternalSubtitles: external, Client: r.Client, AllowExperimental: s.allowExperimental,
		CanConvert: s.canConvert(), CanExtractSubtitles: s.subtitles != nil}
	in.Refused = s.refusals(ctx, p)
	in.StyledAsText = s.styledAsText != nil && s.styledAsText(ctx, p)
	in.VoiceBoost = s.voiceBoost != nil && s.voiceBoost(ctx, p)
	if m.Arrival != nil {
		in.Arriving = true
		// Text tracks are taken out of the whole file and kept: not before it is.
		in.CanExtractSubtitles = false
	}
	if r.AudioTrackID != "" {
		idx, ok := catalog.ParseTrackID(m.Streams, ma.Audio, r.AudioTrackID)
		if !ok {
			return m, Plan{}, nil, ErrBadTrack
		}
		in.Audio = &idx
	}
	if r.SubtitleTrackID != nil && *r.SubtitleTrackID != "" {
		idx, ok := catalog.ParseTrackID(streams, ma.Subtitle, *r.SubtitleTrackID)
		if !ok {
			return m, Plan{}, nil, ErrBadTrack
		}
		in.Subtitle = &idx
	}
	if h := qualityHeight[r.Quality]; h > 0 {
		in.MaxHeight, in.MaxHeightSource = h, "quality"
	}
	if p.Network == identity.NetworkRemote {
		if h := qualityHeight[string(p.Policy.RemoteMaxQuality)]; h > 0 && (in.MaxHeight == 0 || h < in.MaxHeight) {
			in.MaxHeight, in.MaxHeightSource = h, "policy"
		}
	}
	plan, sure := s.withoutHardware(in)
	if !sure {
		in = s.withHardware(in)
		plan = Decide(in)
	}
	if r.AsIs {
		// Sent as it is: the server that asked converts it. What the player
		// gets of the text tracks stays this plan's.
		plan.Mode, plan.Partial, plan.Blocked, plan.Placement = DirectPlay, false, "", nil
		plan.Delivery = Delivery{Protocol: "http_range", Container: strings.ToLower(m.Container)}
		plan.Reasons = append(plan.Reasons, Reason{Code: ReasonConvertedByLink})
		plan.MediaBitrate = m.BitRate
		return m, plan, nil, nil
	}
	return m, plan, s.placeAll(in, plan), nil
}

// withHardware completes in with what this server converts with. Right after
// a start of the server, it waits for the detection.
func (s *Service) withHardware(in Input) Input {
	if s.runner != nil {
		in.CanEncodeVideo, in.Hardware = s.runner.CanEncodeVideo(), s.runner.Hardware()
	}
	in.Chain = cmp.Or(in.Hardware.Name, transcoding.ChainProcessor)
	if _, ok := s.subtitles.(StyledReader); !ok {
		in.Hardware.StyledSubtitles = false
	}
	return in
}

// withoutHardware decides while this server still looks for its cards, up to
// some 40 s after a start: supposing it can convert any picture, a plan that
// converts none is the plan whatever it finds, and plays at once. Anything
// else waits (false).
func (s *Service) withoutHardware(in Input) (Plan, bool) {
	if d, ok := s.runner.(interface{ Detected() bool }); !ok || d.Detected() {
		return Plan{}, false
	}
	_, styled := s.subtitles.(StyledReader)
	in.CanEncodeVideo, in.Chain = true, transcoding.ChainProcessor
	in.Hardware = transcoding.Hardware{SoftToneMap: true, ToneFilterDoVi: true, StyledSubtitles: styled}
	plan := Decide(in)
	return plan, plan.Blocked == "" && !plan.Partial && videoTranscode(plan) == nil
}

// placeAll: the plans of each chain, best first, when every chain is used and
// the picture is encoded; nil otherwise.
func (s *Service) placeAll(in Input, plan Plan) []candidate {
	pl, ok := s.runner.(Placer)
	if !ok || videoTranscode(plan) == nil || (!pl.Placement().AllCards && !placesAll(pl)) {
		return nil
	}
	return place(in, pl.Chains(), pl.Placement())
}

// placesAll: a runner that has every chain planned whatever this server's
// own setting, while it has more than this server's (a remote worker's, ADR
// 0020 step 3d).
func placesAll(pl Placer) bool {
	a, ok := pl.(interface{ PlacesAll() bool })
	return ok && a.PlacesAll()
}

// startPlaced starts a placed conversion on the first chain with room, then
// keeps the session with that chain's plan. A refusal is kept as failed, as
// for one chain.
func (s *Service) startPlaced(ctx context.Context, rec *Record, m catalog.Playable, cands []candidate) error {
	specs := make([]transcoding.Spec, len(cands))
	for i, c := range cands {
		specs[i] = specOf(c.plan, m.SourceRoot, m.RelPath, convertFrom(rec.PositionMs, rec.DurationMs))
		s.styled(ctx, &specs[i], c.plan, m.FileID, m.Size, m.MTime)
		if m.Arrival != nil {
			specs[i].Follow = s.follow(*m.Arrival)
		}
	}
	i, err := s.runner.(Placer).StartFirst(ctx, rec.ID, specs)
	if err != nil {
		rec.PositionMs = 0 // nothing was watched
		if cerr := s.store.Create(ctx, *rec); cerr == nil {
			_ = s.store.End(context.WithoutCancel(ctx), *rec, "failed", "conversion_failed", rec.StartedAt)
		}
		s.log.Info("transcoding: no chain had room", slog.String("session", rec.ID.String()), slog.Int("candidates", len(cands)), slog.Any("error", err))
		return s.runError(err)
	}
	c := cands[i]
	rec.Plan, rec.Mode = c.plan, c.plan.Mode
	if c.plan.Placement.Reason == "only_chain" || c.plan.Placement.Reason == "best_picture" || c.plan.Placement.Reason == "preferred" ||
		c.plan.Placement.Reason == "awake" || c.plan.Placement.Reason == "least_loaded" {
		if i > 0 {
			// The first choice filled up meanwhile.
			c.plan.Placement.Reason = "best_chain_full"
		}
	}
	s.log.Info("transcoding: placed", slog.String("session", rec.ID.String()), slog.String("chain", c.plan.Placement.Chain),
		slog.String("label", c.plan.Placement.Label), slog.Bool("hybrid", c.plan.Placement.Hybrid), slog.String("reason", c.plan.Placement.Reason),
		slog.Int("tried", i+1), slog.Float64("load", c.plan.Placement.Load), slog.Int64("memory_mb", c.plan.Placement.Memory>>20),
		slog.String("chains", chainsLine(cands[0].state, cands)))
	if err := s.store.Create(ctx, *rec); err != nil {
		s.runner.Stop(rec.ID)
		return err
	}
	return nil
}

// chainsLine: each candidate chain's load as it stood, for the journal.
func chainsLine(_ transcoding.ChainState, cands []candidate) string {
	var b strings.Builder
	seen := map[string]bool{}
	for _, c := range cands {
		n := c.plan.Placement.Chain
		if seen[n] {
			continue
		}
		seen[n] = true
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%s=%.2f/%.2f,%d/%d,%dMB", n, c.state.Load, c.state.Room, c.state.Runs, c.state.MaxRuns, c.state.Memory>>20)
	}
	return b.String()
}

// canConvert: this server runs conversions itself. A runner that also carries
// those of linked servers says whether it has one of its own.
func (s *Service) canConvert() bool {
	if h, ok := s.runner.(interface{ HasLocal() bool }); ok {
		return h.HasLocal()
	}
	return s.runner != nil
}

// Preview decides without creating a session. A conversion on the hardware
// wakes it meanwhile: a title's page asks for this before its Play button.
func (s *Service) Preview(ctx context.Context, p identity.Principal, r Request) (Plan, error) {
	_, plan, err := s.plan(ctx, p, r)
	if pl, ok := s.runner.(Placer); ok && err == nil && plan.Placement != nil {
		pl.WakeChain(plan.Placement.Chain) // the chain it chose, and it alone
	} else if w, ok := s.runner.(interface{ Wake() }); ok && err == nil && plan.onHardware() {
		w.Wake()
	}
	return plan, err
}

// VideoEncoder is all an ordinary account learns of what converts a picture:
// never the encoder's name, which tells the machine's hardware.
type VideoEncoder string

const (
	EncoderHardware VideoEncoder = "hardware" // a graphics card or a video chip
	EncoderSoftware VideoEncoder = "software" // the processor
)

// VideoEncoder says what the plan converts the picture with; empty when the
// picture is kept. Decoded on the processor, encoded by the card: hardware.
func (p Plan) VideoEncoder() VideoEncoder {
	for _, t := range p.Tracks {
		if t.Kind == "video" && t.Action == "transcode" {
			if t.Encoder == "" || t.Encoder == softwareEncoder {
				return EncoderSoftware
			}
			return EncoderHardware
		}
	}
	return ""
}

// onHardware: a video converted with the card, to decode or to encode.
func (p Plan) onHardware() bool {
	for _, t := range p.Tracks {
		if t.Kind == "video" && t.Action == "transcode" && (t.HWDecode || (t.Encoder != "" && t.Encoder != "libx264")) {
			return true
		}
	}
	return false
}

// Start creates a session: Direct Play, or a conversion started before
// the answer so that the playlist is playable at once.
func (s *Service) Start(ctx context.Context, p identity.Principal, r Request) (View, error) {
	if r.Quality == "auto" && r.Client.MaxBitrate > 0 && s.adapt.lifted(adaptKey{p.AccountID, p.DeviceID, r.ItemID}, s.now().UTC()) {
		r.Client.MaxBitrate = 0
	}
	if s.remote != nil {
		m, err := s.media(ctx, p, r.ItemID, r.VersionID)
		if err != nil {
			return View{}, err
		}
		if s.remote.Owns(m.SourceRoot) {
			return s.startRemote(ctx, p, r, m)
		}
	}
	m, plan, cands, err := s.planAll(ctx, p, r)
	if err != nil {
		return View{}, err
	}
	if !s.executable(plan) {
		return View{}, &needsEngine{plan: plan}
	}
	return s.startLocal(ctx, p, r, m, plan, cands, id.New())
}

// startLocal keeps a session decided here and starts its conversion on this
// server: a file of its own, or a linked server's it reads (Remote.Here).
func (s *Service) startLocal(ctx context.Context, p identity.Principal, r Request, m catalog.Playable, plan Plan, cands []candidate, sid id.ID) (View, error) {
	s.opening.Store(sid, true)
	defer s.opening.Delete(sid)
	now := s.now().UTC().Truncate(time.Millisecond)
	if r.Quality == "auto" && first(m.Streams, ma.Video, nil) != nil {
		plan.Adaptive, plan.MediaBitrate, plan.ClientLimit = true, m.BitRate, r.Client.MaxBitrate
		plan.Adapted = s.adapt.started(adaptKey{p.AccountID, p.DeviceID, m.ItemID}, now)
	}
	// The account's lock covers its cap read and the session kept, not the
	// conversion's start: a second device of the same account waited for the
	// first one's FFmpeg (1.2 s on the N100).
	unlock := func() {}
	if plan.Mode != DirectPlay && p.Peer == "" { // a link bounds its own
		var once sync.Once
		release := s.lockAccount(p.AccountID)
		unlock = func() { once.Do(release) }
		defer unlock()
		if err := s.makeRoom(ctx, p, now, r.Follows); err != nil {
			return View{}, err
		}
	}
	start := max(0, min(r.StartPositionMs, m.Duration.Milliseconds()))
	if m.Arrival != nil {
		if reach := reachableMs(*m.Arrival, m.Duration.Milliseconds()); start > reach {
			start = reach
			plan.Reasons = append(plan.Reasons, notArrived(reach))
		}
	}
	rec := Record{ID: sid, AccountID: p.AccountID, ItemID: m.ItemID, VersionID: m.VersionID, FileID: m.FileID,
		Mode: plan.Mode, Plan: plan, State: "ready", Network: string(p.Network), DurationMs: m.Duration.Milliseconds(),
		PositionMs: start, StartedAt: now, LastActivity: now}
	if rec.Network == "" {
		rec.Network = string(identity.NetworkLocal)
	}
	if p.DeviceID != (id.ID{}) {
		d := p.DeviceID
		rec.DeviceID = &d
	}
	s.EndListening(p.AccountID, p.DeviceID)
	if len(cands) > 0 && plan.Mode != DirectPlay {
		// Placed (ADR 0061): the first chain that has room takes it, before
		// the session is kept, so that it keeps the plan of that chain.
		if err := s.startPlaced(ctx, &rec, m, cands); err != nil {
			return View{}, err
		}
	} else if err := s.store.Create(ctx, rec); err != nil {
		return View{}, err
	}
	if len(cands) == 0 {
		unlock() // kept: the account's next start counts it
	}
	if plan.Mode != DirectPlay && len(cands) == 0 {
		spec := specOf(plan, m.SourceRoot, m.RelPath, convertFrom(rec.PositionMs, rec.DurationMs))
		spec.KeepUp = s.keepUp(ctx, plan)
		s.styled(ctx, &spec, plan, m.FileID, m.Size, m.MTime)
		if m.Arrival != nil {
			spec.Follow = s.follow(*m.Arrival)
		}
		if err := s.runner.Start(ctx, rec.ID, spec); err != nil {
			rec.PositionMs = 0 // nothing was watched
			_ = s.store.End(context.WithoutCancel(ctx), rec, "failed", "conversion_failed", now)
			return View{}, s.runError(err)
		}
	}
	s.paceBegin(rec, m, r.Receiver != nil)
	s.note(ctx, rec.ID, EventStarted, rec.PositionMs, string(rec.Mode))
	s.noteFallback(ctx, rec.ID, rec.PositionMs)
	s.publishLive(ctx, rec.ID)
	return s.view(rec), nil
}

// startRemote opens a session on a title another server holds: that server
// decides and converts (ADR 0050, section 3).
func (s *Service) startRemote(ctx context.Context, p identity.Principal, r Request, m catalog.Playable) (View, error) {
	now := s.now().UTC().Truncate(time.Millisecond)
	sid := id.New()
	s.opening.Store(sid, true)
	defer func() { s.opening.Delete(sid) }() // the last one tried
	start := max(0, min(r.StartPositionMs, m.Duration.Milliseconds()))
	r.StartPositionMs = start
	here, hplan, cands := s.offerHere(ctx, p, r, m)
	r.Receiver = here
	plan, err := s.remote.Begin(ctx, p, sid, m, r)
	if err != nil {
		return View{}, err
	}
	if here != nil && s.remote.Here(sid) {
		// The other server sends the file as it is: converted here.
		v, err := s.startLocal(ctx, p, r, m, hplan, cands, sid)
		if err == nil {
			s.log.Info("federation: converted here, read from the linked server", slog.String("session", sid.String()),
				slog.Int64("source_bitrate", m.BitRate))
			return v, nil
		}
		s.log.Info("federation: not converted here after all", slog.String("session", sid.String()), slog.Any("error", err))
		s.remote.Ended(sid)
		sid, r.Receiver = id.New(), nil // startLocal has closed the first one's opening
		s.opening.Store(sid, true)
		if plan, err = s.remote.Begin(ctx, p, sid, m, r); err != nil {
			return View{}, err
		}
	}
	rec := Record{ID: sid, AccountID: p.AccountID, ItemID: m.ItemID, VersionID: m.VersionID, FileID: m.FileID,
		Mode: plan.Mode, Plan: plan, State: "ready", Network: string(p.Network), DurationMs: m.Duration.Milliseconds(),
		PositionMs: start, StartedAt: now, LastActivity: now}
	if rec.Network == "" {
		rec.Network = string(identity.NetworkLocal)
	}
	if p.DeviceID != (id.ID{}) {
		d := p.DeviceID
		rec.DeviceID = &d
	}
	s.EndListening(p.AccountID, p.DeviceID)
	if err := s.store.Create(ctx, rec); err != nil {
		s.remote.Ended(sid)
		return View{}, err
	}
	s.paceBegin(rec, m, true)
	s.note(ctx, rec.ID, EventStarted, rec.PositionMs, string(rec.Mode))
	s.publishLive(ctx, rec.ID)
	return s.view(rec), nil
}

// offerHere: whether this server would convert a linked server's file itself
// (ADR 0050, conversion where it is received), and its own plan for it. Only
// a Matroska file, and a conversion of the picture it can run now, with
// nothing it would have to take out of the file first (a styled subtitle's
// script and fonts).
func (s *Service) offerHere(ctx context.Context, p identity.Principal, r Request, m catalog.Playable) (*Receiver, Plan, []candidate) {
	// Matroska only: read through a pipe, it is entered at any cluster by
	// this server; another container would be read from its start at each seek.
	if !s.convertHere || !s.canConvert() || m.Arrival != nil || !strings.Contains(strings.ToLower(m.Container), "matroska") {
		return nil, Plan{}, nil
	}
	_, plan, cands, err := s.planAll(ctx, p, r)
	if err != nil || plan.Mode != Transcode || videoTranscode(plan) == nil || !s.executable(plan) {
		return nil, Plan{}, nil
	}
	if slices.ContainsFunc(plan.Tracks, func(t Track) bool {
		return t.Kind == "subtitle" && t.Action == "burn_in" && (t.Codec == "ass" || t.Codec == "ssa")
	}) {
		return nil, Plan{}, nil
	}
	return &Receiver{Hardware: plan.AllOnCard()}, plan, cands
}

// MediaToken is a short token for a session's media, as its views carry: for
// a linked server, which names the session and is checked by its signature.
func (s *Service) MediaToken(sessionID id.ID) string {
	return s.signer.Issue(sessionID, s.now().UTC().Add(time.Minute))
}

// makeRoom applies MaxConversionsPerAccount. A device plays one title at a
// time: its own oldest conversion, likely left behind by a closed player, gives
// way rather than make its owner wait for it to expire. The session the new
// one follows (Request.Follows), this device's own, neither gives way nor
// counts: for a few seconds the device holds both, the one still playing and
// the one prepared after it.
// lockAccount holds an account's conversion starts until the returned func.
func (s *Service) lockAccount(account id.ID) func() {
	s.startingMu.Lock()
	if s.starting == nil {
		s.starting = map[id.ID]*sync.Mutex{}
	}
	m := s.starting[account]
	if m == nil {
		m = &sync.Mutex{}
		s.starting[account] = m
	}
	s.startingMu.Unlock()
	m.Lock()
	return m.Unlock
}

func (s *Service) makeRoom(ctx context.Context, p identity.Principal, now time.Time, follows *id.ID) error {
	held, err := s.store.LiveConversions(ctx, p.AccountID, now.Add(-ExpireAfter))
	if err != nil {
		return err
	}
	if follows != nil && p.DeviceID != (id.ID{}) {
		held = slices.DeleteFunc(held, func(h HeldConversion) bool {
			return h.SessionID == *follows && h.DeviceID != nil && *h.DeviceID == p.DeviceID
		})
	}
	if len(held) < MaxConversionsPerAccount {
		return nil
	}
	for _, h := range held {
		if h.DeviceID != nil && *h.DeviceID == p.DeviceID {
			return s.Stop(ctx, p, h.SessionID)
		}
	}
	return ErrTooManyRuns
}

// checkRights ends a session whose title the account may no longer see (a
// library withdrawn, a stricter age limit).
func (s *Service) checkRights(ctx context.Context, p identity.Principal, r Record) error {
	versionID := r.VersionID
	_, err := s.media(ctx, p, r.ItemID, &versionID)
	if !errors.Is(err, catalog.ErrNotFound) {
		return nil // other failures say nothing about the rights
	}
	if r.EndedAt == nil {
		if s.runner != nil && r.Mode != DirectPlay {
			s.runner.Stop(r.ID)
		}
		if err := s.store.End(ctx, r, "stopped", "rights_withdrawn", s.now().UTC()); err != nil {
			return err
		}
		s.note(ctx, r.ID, EventEnded, r.PositionMs, "rights_withdrawn")
		s.publishEnded(r.ID, "stopped")
	}
	return ErrNotFound
}

// CanRun reports whether a session for this plan would start (plan preview).
func (s *Service) CanRun(p Plan) bool { return s.executable(p) }

// executable: what this server can run now.
func (s *Service) executable(p Plan) bool {
	return p.Executable()
}

// specOf translates a plan for the engine.
// endMargin: a conversion starts no closer to the film's end. At the very end
// no picture is left to encode, and FFmpeg fails (seen on the reference TV,
// 2026-12-12); the picture may also stop a little before the sound.
const endMargin = 2 * time.Second

// convertFrom is where a conversion asked from positionMs starts.
func convertFrom(positionMs, durationMs int64) time.Duration {
	at := time.Duration(positionMs) * time.Millisecond
	if durationMs <= 0 {
		return at
	}
	return max(0, min(at, time.Duration(durationMs)*time.Millisecond-endMargin))
}

func specOf(p Plan, root, rel string, seek time.Duration) transcoding.Spec {
	spec := transcoding.Spec{Root: root, RelPath: rel, Seek: seek, VideoIndex: -1, AudioIndex: -1}
	var burn *int
	for _, t := range p.Tracks {
		switch t.Kind {
		case "video":
			spec.VideoIndex, spec.VideoCodec = t.Stream, t.Codec
			if t.Action == "transcode" {
				spec.Encode = &transcoding.VideoEncode{Width: t.OutWidth, Height: t.OutHeight, Bitrate: t.OutBitrate, Deinterlace: t.Deinterlace,
					ToneMap: t.ToneMap, HWDecode: t.HWDecode, SoftToneMap: t.ToneMapSoftware, TonePeakNits: t.TonePeakNits, KeepHDR: t.KeepHDR, HEVC: t.HEVC, SDR10: t.SDR10,
					ToneFilter: t.ToneFilter, ToneHLG: t.ToneHLG, ToneDynamic: t.ToneDynamic,
					ToneDoVi: t.ToneDoVi, Faster: t.FasterEncode, SourceWidth: t.InWidth, SourceHeight: t.InHeight, SliceThreads: t.SliceThreads,
					SourceFrameRate: t.InFrameRate, SourceBitDepth: t.InBitDepth, SourceBitrate: t.InBitrate}
			}
		case "audio":
			spec.AudioIndex, spec.AudioCopy, spec.AudioChannels, spec.AudioDownmix = t.Stream, t.Action == "copy", t.OutChannels, t.Downmix
			spec.AudioBitrate = t.OutBitrate
			spec.AudioSampleRate = t.InSampleRate
			spec.AudioVoiceBoost = t.VoiceBoost
		case "subtitle":
			if t.Action == "burn_in" {
				burn = &t.Stream
			}
		}
	}
	if spec.Encode != nil {
		spec.Encode.BurnSubtitle = burn
		if pl := p.Placement; pl != nil {
			// Placed (ADR 0061): on its chain, or not at all.
			spec.Chain, spec.Hybrid, spec.Load, spec.Memory = pl.Chain, pl.Hybrid, pl.Load, pl.Memory
		}
	}
	return spec
}

// styled readies the styled subtitle a plan burns in: its script and fonts,
// taken out of the file at the first viewing (one read of the whole file),
// kept after. Should that fail, the picture goes without it rather than not
// at all; the player still lists the track as WebVTT.
func (s *Service) styled(ctx context.Context, spec *transcoding.Spec, p Plan, fileID id.ID, size, mtime int64) {
	if spec.Encode == nil || spec.Encode.BurnSubtitle == nil {
		return
	}
	i := slices.IndexFunc(p.Tracks, func(t Track) bool {
		return t.Kind == "subtitle" && t.Action == "burn_in" && (t.Codec == "ass" || t.Codec == "ssa")
	})
	if i < 0 {
		return
	}
	r, ok := s.subtitles.(StyledReader)
	if !ok {
		spec.Encode.BurnSubtitle = nil
		return
	}
	started := time.Now()
	st, err := r.Styled(ctx, transcoding.SubtitleSource{FileID: fileID, Size: size, MTime: mtime, Root: spec.Root, RelPath: spec.RelPath,
		Stream: p.Tracks[i].Stream}, p.Tracks[i].Fonts)
	if err != nil {
		s.log.WarnContext(ctx, "transcoding: styled subtitle not ready, played without it", slog.Int("stream", p.Tracks[i].Stream), slog.Any("error", err))
		spec.Encode.BurnSubtitle = nil
		return
	}
	if d := time.Since(started); d > time.Second {
		s.log.Info("transcoding: styled subtitle taken out", slog.Int("fonts", len(st.Fonts)), slog.Duration("took", d))
	}
	spec.Encode.BurnStyled = &st
}

// runError keeps engine details out of the answer: classified failures
// only; the logs hold the rest.
func (s *Service) runError(err error) error {
	var te *transcoding.Error
	switch {
	case errors.As(err, &te), errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, transcoding.ErrUnreadable):
		s.log.Info("file not converted: unreadable", slog.Any("error", err))
		return ErrUnreadable
	}
	s.log.Warn("conversion failed", slog.Any("error", err))
	return ErrConversion
}

// Seek restarts a conversion at a position outside what was produced
// (PATCH of a session). The playlist starts again there: the client maps
// its time with timeline_offset_ms. A Direct Play player seeks by itself.
func (s *Service) Seek(ctx context.Context, p identity.Principal, sessionID id.ID, positionMs int64) (View, error) {
	r, err := s.own(ctx, p, sessionID)
	if err != nil {
		return View{}, err
	}
	if r.Mode == DirectPlay {
		return View{}, ErrNotHLS
	}
	now := s.now().UTC()
	if r.EndedAt != nil || now.Sub(r.LastActivity) > ExpireAfter {
		return View{}, s.endedError(r.ID)
	}
	if positionMs < 0 || (r.DurationMs > 0 && positionMs > r.DurationMs) {
		return View{}, errInvalidUpdate
	}
	f, err := s.store.File(ctx, sessionID)
	if err != nil {
		return View{}, err
	}
	if !f.Online {
		return View{}, ErrStorage
	}
	spec := specOf(r.Plan, f.Root, f.RelPath, convertFrom(positionMs, r.DurationMs))
	spec.KeepUp = s.keepUp(ctx, r.Plan)
	s.styled(ctx, &spec, r.Plan, r.FileID, f.Size, f.MTime)
	if s.arrival != nil {
		a, arriving, err := s.arrival(ctx, r.FileID)
		if err != nil {
			return View{}, err
		}
		if arriving {
			// No further than what has arrived (ADR 0048, §5).
			if reach := reachableMs(a, r.DurationMs); positionMs > reach {
				positionMs = reach
				spec.Seek = time.Duration(positionMs) * time.Millisecond
				r.Plan.Reasons = append(slices.Clone(r.Plan.Reasons), notArrived(reach))
			}
			spec.Follow = s.follow(a)
		}
	}
	if err := s.runner.Start(ctx, sessionID, spec); err != nil {
		if errors.Is(err, transcoding.ErrStopped) {
			if _, ok := s.stopped.Load(sessionID); ok {
				return View{}, ErrStopped // the administrator's stop came during the restart
			}
		}
		return View{}, s.runError(err)
	}
	_ = s.store.Touch(ctx, sessionID, now)
	r.PositionMs = positionMs
	s.note(ctx, sessionID, EventSeek, positionMs, "")
	s.noteFallback(ctx, sessionID, positionMs)
	return s.view(r), nil
}

// needsEngine refuses a plan that is not Direct Play, carrying the plan
// so that clients can explain why.
type needsEngine struct{ plan Plan }

func (e *needsEngine) Error() string { return ErrNeedsEngine.Msg }
func (e *needsEngine) ErrorCode() string {
	if e.plan.Blocked != "" {
		return e.plan.Blocked
	}
	return ErrNeedsEngine.Code
}
func (e *needsEngine) HTTPStatus() int { return ErrNeedsEngine.Status }

// Plan of a refused session.
func (e *needsEngine) Plan() Plan { return e.plan }

// PlanOf returns the plan carried by a refusal, if any.
func PlanOf(err error) (Plan, bool) {
	var ne *needsEngine
	if errors.As(err, &ne) {
		return ne.plan, true
	}
	return Plan{}, false
}

// own loads a session of the caller.
func (s *Service) own(ctx context.Context, p identity.Principal, sessionID id.ID) (Record, error) {
	r, err := s.store.Get(ctx, sessionID)
	if err != nil {
		return Record{}, err
	}
	if r.AccountID != p.AccountID {
		return Record{}, ErrNotFound // another account's session does not exist for you
	}
	return r, nil
}

// Get returns a session with a fresh token (renewal).
func (s *Service) Get(ctx context.Context, p identity.Principal, sessionID id.ID) (View, error) {
	r, err := s.own(ctx, p, sessionID)
	if err != nil {
		return View{}, err
	}
	if _, stopped := s.stopped.Load(r.ID); stopped {
		return View{}, ErrStopped
	}
	if err := s.checkRights(ctx, p, r); err != nil {
		return View{}, err
	}
	if err := s.checkRemoteCap(ctx, p, r); err != nil {
		return View{}, err
	}
	return s.view(r), nil
}

// checkRemoteCap ends a session opened at home and renewed from outside above the account's
// quality away from home (audit V1, 11.1). The player starts again where it was, and the new
// session gets the cap.
func (s *Service) checkRemoteCap(ctx context.Context, p identity.Principal, r Record) error {
	if p.Network != identity.NetworkRemote || r.EndedAt != nil {
		return nil
	}
	limit := qualityHeight[string(p.Policy.RemoteMaxQuality)]
	if limit == 0 || outHeight(r.Plan) <= limit {
		return nil
	}
	if s.runner != nil && r.Mode != DirectPlay {
		s.runner.Stop(r.ID)
	}
	if err := s.store.End(ctx, r, "stopped", "remote_quality_cap", s.now().UTC()); err != nil {
		return err
	}
	s.note(ctx, r.ID, EventEnded, r.PositionMs, "remote_quality_cap")
	s.publishEnded(r.ID, "stopped")
	return ErrEnded
}

// outHeight is the height of the picture a plan sends (its Output), or, without one, of an
// encoded video track.
func outHeight(p Plan) int {
	if p.Output != nil && p.Output.Height > 0 {
		return p.Output.Height
	}
	for _, t := range p.Tracks {
		if t.Kind == "video" {
			return max(t.OutHeight, t.InHeight)
		}
	}
	return 0
}

// Stop ends a session; the position is kept.
func (s *Service) Stop(ctx context.Context, p identity.Principal, sessionID id.ID) error {
	r, err := s.own(ctx, p, sessionID)
	if err != nil {
		return err
	}
	if s.runner != nil && r.Mode != DirectPlay {
		s.runner.Stop(sessionID)
	}
	if s.remote != nil {
		s.remote.Ended(sessionID)
	}
	if r.EndedAt != nil {
		return nil
	}
	state := "stopped"
	if r.Completed {
		state = "completed"
	}
	s.lowered.Delete(r.ID)
	if err := s.store.End(ctx, r, state, "stopped_by_client", s.now().UTC()); err != nil {
		return err
	}
	s.doc.flush(ctx, s.log, r.ID)
	s.note(ctx, r.ID, EventEnded, r.PositionMs, "stopped_by_client")
	s.publishEnded(r.ID, state)
	return nil
}

// ProgressEvent is a client heartbeat (ProgressUpdate in the contract).
type ProgressEvent struct {
	PositionMs    int64
	State         string // playing, paused, buffering
	Seq           int64
	ClientEventAt time.Time
	// What the player measures, for the automatic quality.
	ThroughputBps int64
	BufferMs      *int64
	// Error: what failed in the player, if anything. Recorded even when the
	// heartbeat itself is older than the last one.
	Error *ClientError
}

// ClientError is a failure the player saw (ProgressUpdate.error).
type ClientError struct {
	Code   string // one of ClientErrorCodes
	Detail string // what the player said; cut to clientErrorDetailMax
	// Decoder: the device's picture decoder, as it names itself (no_picture).
	Decoder string
}

// ClientErrorCodes: what a player may say failed.
var ClientErrorCodes = []string{"decoder_failed", "audio_failed", "no_picture", "player_error"}

// clientErrorDetailMax bounds what a player says, in characters.
const clientErrorDetailMax = 200

// detail is what the timeline keeps: the code, then the player's words,
// printable and bounded.
func (e ClientError) detail() string {
	d := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(e.Detail))
	if r := []rune(d); len(r) > clientErrorDetailMax {
		d = string(r[:clientErrorDetailMax])
	}
	if d == "" {
		return e.Code
	}
	return e.Code + ": " + d
}

// Progress records a heartbeat. Older events are ignored (idempotent).
func (s *Service) Progress(ctx context.Context, p identity.Principal, sessionID id.ID, ev ProgressEvent) error {
	_, err := s.ProgressAdvice(ctx, p, sessionID, ev)
	return err
}

// ProgressReply is what a heartbeat brings back to the player.
type ProgressReply struct {
	// Adapt: what the automatic quality advises, if anything.
	Adapt *Advice
	// ServerBehind: the player waits for pictures the conversion has not made
	// yet, so the server does not keep up. The player says so.
	ServerBehind bool
	// Lowered: "never pause" lowered the picture's size; the player may say so.
	Lowered *Lowered
}

// ProgressAdvice is Progress, and what the player should hear back.
func (s *Service) ProgressAdvice(ctx context.Context, p identity.Principal, sessionID id.ID, ev ProgressEvent) (ProgressReply, error) {
	if ev.PositionMs < 0 || ev.Seq < 0 || ev.ClientEventAt.IsZero() || ev.ThroughputBps < 0 || (ev.BufferMs != nil && *ev.BufferMs < 0) ||
		(ev.State != "playing" && ev.State != "paused" && ev.State != "buffering") ||
		(ev.Error != nil && !slices.Contains(ClientErrorCodes, ev.Error.Code)) {
		return ProgressReply{}, errInvalidUpdate
	}
	var reply ProgressReply
	r, err := s.own(ctx, p, sessionID)
	if err != nil {
		return ProgressReply{}, err
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	if r.EndedAt != nil || now.Sub(r.LastActivity) > ExpireAfter {
		return ProgressReply{}, s.endedError(r.ID)
	}
	pos := ev.PositionMs
	if r.DurationMs > 0 {
		pos = min(pos, r.DurationMs)
	}
	state := ev.State
	if state == "buffering" {
		state = "playing"
	}
	done := r.DurationMs > 0 && float64(pos) >= completedAt*float64(r.DurationMs)
	due := state != r.State || state == "paused" || now.Sub(r.ProgressSavedAt) >= saveEvery || (done && !r.Completed)
	// Still in pause at the same place: nothing new was watched, and saving it
	// again would put it after what another device has played since.
	still := state == "paused" && r.State == "paused" && pos == r.PositionMs
	u := Update{SessionID: r.ID, PositionMs: pos, State: state, Seq: ev.Seq, ClientEventAt: ev.ClientEventAt.UTC(),
		Completed: done, Now: now,
		Save: due && !still}
	if due { // not on every heartbeat: this reads the catalogue
		if err := s.checkRights(ctx, p, r); err != nil {
			return ProgressReply{}, err
		}
	}
	firstCompletion := done && !r.Completed
	if p.Peer != "" { // nothing kept for the sharing account (ADR 0050)
		due, u.Save, firstCompletion = false, false, false
	}
	if _, err = s.store.Progress(ctx, r, u, firstCompletion); err != nil {
		return ProgressReply{}, err
	}
	if s.remote != nil {
		s.remote.Heartbeat(r.ID, pos, ev)
	}
	s.paceBeat(r, pos, ev)
	s.note(ctx, r.ID, ev.State, pos, "")
	if ev.Error != nil {
		s.note(ctx, r.ID, EventClientError, pos, ev.Error.detail())
		s.log.InfoContext(ctx, "playback: the player says it failed", slog.String("session", r.ID.String()),
			slog.String("code", ev.Error.Code), slog.Int64("position_ms", pos))
		s.learn(ctx, p, r, ev.Error, now)
	}
	if rep, ok := s.runner.(PositionReporter); ok && r.Mode != DirectPlay {
		rep.Report(r.ID, time.Duration(pos)*time.Millisecond, ev.State == "playing")
	}
	var conv *convState
	if s.runner != nil && r.Mode != DirectPlay {
		if in, ok := s.runner.Info(r.ID); ok {
			if !in.Ended {
				conv = &convState{speed: in.Speed, produced: in.Produced}
			}
			reply.Lowered = loweredOf(in)
			s.noteLowered(ctx, r.ID, pos, reply.Lowered)
		}
	}
	reply.ServerBehind = ev.State == "buffering" && r.Mode == Transcode && conv != nil && conv.behind(pos)
	if s.doc.on.Load() {
		s.doc.observe(ctx, s.log, r, ev, conv, now)
	}
	if due { // a change of state at once, the position every saveEvery
		s.publishLive(ctx, r.ID)
	}
	if !r.Plan.Adaptive {
		return reply, nil
	}
	buffer := int64(-1)
	if ev.BufferMs != nil {
		buffer = *ev.BufferMs
	}
	limit := r.Plan.ClientLimit
	if !limitHolds(r.Plan) {
		limit = 0 // a higher one would give the same plan
	}
	advice := s.adapt.observe(adaptKey{p.AccountID, p.DeviceID, r.ItemID}, now, currentRate(r.Plan), r.Plan.MediaBitrate, limit,
		Observation{Moving: ev.State != "paused", Buffering: ev.State == "buffering", ThroughputBps: ev.ThroughputBps, BufferMs: buffer})
	if advice != nil {
		s.log.InfoContext(ctx, "automatic quality: change advised", slog.String("direction", advice.Direction), slog.String("reason", advice.Reason),
			slog.Int64("from_bps", currentRate(r.Plan)), slog.Int64("to_bps", advice.MaxBitrateBps), slog.Int64("throughput_bps", ev.ThroughputBps))
	}
	reply.Adapt = advice
	return reply, nil
}

// ExpireIdle ends sessions without a heartbeat for ExpireAfter and stops
// the conversions of sessions that have ended.
func (s *Service) ExpireIdle(ctx context.Context) (int, error) {
	now := s.now().UTC()
	expired, err := s.store.ExpireIdle(ctx, now.Add(-ExpireAfter), now)
	n := len(expired)
	for _, sid := range expired {
		s.lowered.Delete(sid)
		if s.remote != nil {
			s.remote.Ended(sid)
		}
		s.note(ctx, sid, EventEnded, 0, "idle")
		s.doc.flush(ctx, s.log, sid)
		s.publishEnded(sid, "expired")
	}
	if err != nil || s.runner == nil {
		return n, err
	}
	for _, sid := range s.runner.Active() {
		// Asked before the store: a session no longer opening is kept by now,
		// or was never to be.
		if _, ok := s.opening.Load(sid); ok {
			continue
		}
		r, err := s.store.Get(ctx, sid)
		if errors.Is(err, ErrNotFound) || (err == nil && r.EndedAt != nil) {
			s.runner.Stop(sid)
		}
	}
	return n, nil
}

// Recover ends the conversions the previous server left: their process
// is gone, the client creates a new session at the saved position.
func (s *Service) Recover(ctx context.Context) (int, error) {
	return s.store.EndOrphanRuns(ctx, s.now().UTC())
}

// Media is a file ready to serve over HTTP Range.
type MediaFile struct {
	File io.Closer // to close
	// Body is what to serve: the file, or the file reporting where the
	// player reads to the read-ahead.
	Body        io.ReadSeeker
	ContentType string
	ModTime     time.Time
	ETag        string
}

var contentTypes = map[string]string{"mp4": "video/mp4", "webm": "video/webm",
	"mp3": "audio/mpeg", "flac": "audio/flac", "ogg": "audio/ogg", "wav": "audio/wav"}

// OpenFile serves a Direct Play session's file from its token. The file
// is opened through the source's confined root.
func (s *Service) OpenFile(ctx context.Context, token string) (MediaFile, error) {
	now := s.now().UTC()
	sid, err := s.signer.Verify(token, now)
	if err != nil {
		return MediaFile{}, &Error{"forbidden", 403, "invalid or expired playback token"}
	}
	f, err := s.store.File(ctx, sid)
	if err != nil {
		return MediaFile{}, &Error{"forbidden", 403, "invalid or expired playback token"}
	}
	if f.Ended || now.Sub(f.LastActivity) > ExpireAfter {
		return MediaFile{}, s.endedError(sid)
	}
	if !f.Online {
		return MediaFile{}, ErrStorage
	}
	if !f.Present {
		return MediaFile{}, ErrFileGone
	}
	r, err := s.store.Get(ctx, sid)
	if err != nil {
		return MediaFile{}, err
	}
	if r.Mode != DirectPlay {
		return MediaFile{}, ErrFileGone // this token serves the HLS outputs
	}
	if s.remote != nil && s.remote.Owns(f.Root) {
		body, err := s.remote.OpenFile(ctx, sid, f.Size)
		if err != nil {
			return MediaFile{}, err
		}
		_ = s.store.Touch(ctx, sid, now)
		ct := contentTypes[r.Plan.Delivery.Container]
		if ct == "" {
			ct = "application/octet-stream"
		}
		return MediaFile{File: body, Body: body, ContentType: ct, ModTime: time.UnixMilli(f.MTime).UTC(),
			ETag: fmt.Sprintf(`"%x-%x-%x"`, r.FileID.Bytes()[10:], f.Size, f.MTime)}, nil
	}
	root, err := storage.OpenRoot(f.Root)
	if err != nil {
		return MediaFile{}, ErrStorage
	}
	defer root.Close()
	file, err := root.Open(f.RelPath)
	if err != nil {
		return MediaFile{}, ErrFileGone
	}
	_ = s.store.Touch(ctx, sid, now) // the player fetching is activity
	ct := contentTypes[r.Plan.Delivery.Container]
	if ct == "" {
		ct = "application/octet-stream"
	}
	// Size and date of the file opened, not of the row (audit V1, 11.2): a file replaced since
	// the last scan must not be served as the old one, nor resumed into its bytes by a player
	// that kept the old ETag.
	size, mtime := f.Size, f.MTime
	if st, err := file.Stat(); err == nil {
		size, mtime = st.Size(), st.ModTime().UnixMilli()
	}
	body := s.readAhead.Track(sid.String(), f.Root, file)
	return MediaFile{File: file, Body: body, ContentType: ct, ModTime: time.UnixMilli(mtime).UTC(),
		ETag: fmt.Sprintf(`"%x-%x-%x"`, r.FileID.Bytes()[10:], size, mtime)}, nil
}

// HLSOutput is an output of a conversion, ready to serve: a file here, or a
// stream from a linked server (ADR 0050), to close.
type HLSOutput struct {
	Path        string
	Stream      io.ReadCloser
	ContentType string
}

// OpenHLS serves an output of a session's conversion from its token. The
// name is checked by the runner against its fixed output names.
func (s *Service) OpenHLS(ctx context.Context, token, name string) (HLSOutput, error) {
	now := s.now().UTC()
	sid, err := s.signer.Verify(token, now)
	if err != nil || s.runner == nil {
		return HLSOutput{}, &Error{"forbidden", 403, "invalid or expired playback token"}
	}
	f, err := s.store.File(ctx, sid)
	if err != nil {
		return HLSOutput{}, &Error{"forbidden", 403, "invalid or expired playback token"}
	}
	if f.Ended || now.Sub(f.LastActivity) > ExpireAfter {
		return HLSOutput{}, s.endedError(sid)
	}
	ct := "video/mp4"
	if name == transcoding.PlaylistName {
		ct = "application/vnd.apple.mpegurl"
	}
	if s.remote != nil && s.remote.Owns(f.Root) && !s.remote.Here(sid) {
		rc, err := s.remote.HLS(ctx, sid, name)
		if err != nil {
			return HLSOutput{}, err
		}
		_ = s.store.Touch(ctx, sid, now)
		return HLSOutput{Stream: rc, ContentType: ct}, nil
	}
	path, ok := s.runner.File(sid, name)
	if !ok {
		return HLSOutput{}, &Error{"not_found", 404, "no such output"}
	}
	_ = s.store.Touch(ctx, sid, now)
	if name == transcoding.PlaylistName {
		return HLSOutput{Path: path, ContentType: "application/vnd.apple.mpegurl"}, nil
	}
	return HLSOutput{Path: path, ContentType: "video/mp4"}, nil
}

// SubtitleOutput is a text track of a session, as WebVTT on the player's
// clock. Complete is false while the extraction runs: the client asks again
// and replaces its cues.
type SubtitleOutput struct {
	Body     []byte
	Complete bool
}

var subtitleName = regexp.MustCompile(`^s([0-9]{1,6})\.vtt$`)

// OpenSubtitle serves a text track of a session's file from its token: only
// the tracks of its plan exist. offsetMs moves the cues back for a
// conversion that starts later in the film (timeline_offset_ms).
func (s *Service) OpenSubtitle(ctx context.Context, token, name string, offsetMs int64) (SubtitleOutput, error) {
	now := s.now().UTC()
	sid, err := s.signer.Verify(token, now)
	if err != nil {
		return SubtitleOutput{}, &Error{"forbidden", 403, "invalid or expired playback token"}
	}
	f, err := s.store.File(ctx, sid)
	if err != nil {
		return SubtitleOutput{}, &Error{"forbidden", 403, "invalid or expired playback token"}
	}
	if f.Ended || now.Sub(f.LastActivity) > ExpireAfter {
		return SubtitleOutput{}, s.endedError(sid)
	}
	r, err := s.store.Get(ctx, sid)
	if err != nil {
		return SubtitleOutput{}, err
	}
	if s.remote != nil && s.remote.Owns(f.Root) {
		out, err := s.remote.Subtitle(ctx, sid, name, offsetMs)
		if err == nil {
			_ = s.store.Touch(ctx, sid, now)
		}
		return out, err
	}
	m := subtitleName.FindStringSubmatch(name)
	if m == nil {
		return SubtitleOutput{}, ErrUnknownSubtitle
	}
	stream, err := strconv.Atoi(m[1])
	if err != nil {
		return SubtitleOutput{}, ErrUnknownSubtitle
	}
	at := slices.IndexFunc(r.Plan.TextSubtitles, func(t TextSubtitle) bool { return t.Stream == stream })
	if at < 0 {
		return SubtitleOutput{}, ErrUnknownSubtitle
	}
	track := r.Plan.TextSubtitles[at]
	if track.External == "" && s.subtitles == nil {
		return SubtitleOutput{}, ErrUnknownSubtitle
	}
	if !f.Online {
		return SubtitleOutput{}, ErrStorage
	}
	if !f.Present {
		return SubtitleOutput{}, ErrFileGone
	}
	shift := time.Duration(offsetMs) * time.Millisecond
	if track.External != "" {
		b, err := readSidecar(f.Root, track.External)
		if err != nil {
			return SubtitleOutput{}, ErrUnknownSubtitle // removed or replaced since the session started
		}
		_ = s.store.Touch(ctx, sid, now)
		return SubtitleOutput{Body: shiftCues(convertSubtitle(track.Codec, b), shift), Complete: true}, nil
	}
	// The file's other text tracks come out of the same read (A-2 of
	// engine/ffmpeg/PLAN-V2.md): switching costs no second read of the film.
	var others []int
	for _, t := range r.Plan.TextSubtitles {
		if t.External == "" && t.Stream != stream {
			others = append(others, t.Stream)
		}
	}
	d, err := s.subtitles.Read(ctx, transcoding.SubtitleSource{FileID: r.FileID, Size: f.Size, MTime: f.MTime,
		Root: f.Root, RelPath: f.RelPath, Stream: stream, Others: others})
	if err != nil {
		return SubtitleOutput{}, s.runError(err)
	}
	_ = s.store.Touch(ctx, sid, now)
	return SubtitleOutput{Body: shiftCues(d.Body, shift), Complete: d.Complete}, nil
}

// readSidecar reads a subtitle file through the source's confined root, or the
// folder of saved subtitles.
func readSidecar(rootPath, rel string) ([]byte, error) {
	if savedRoot, savedRel, ok := catalog.SplitSavedRef(rel); ok {
		rootPath, rel = savedRoot, savedRel
	}
	root, err := storage.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > catalog.SidecarMaxBytes {
		return nil, ErrUnknownSubtitle
	}
	return io.ReadAll(io.LimitReader(f, catalog.SidecarMaxBytes))
}

// SubtitleView is a track the player can load at any time.
type SubtitleView struct {
	TrackID         string `json:"track_id"`
	URL             string `json:"url"`
	External        bool   `json:"external,omitempty"`
	Language        string `json:"language,omitempty"`
	Title           string `json:"title,omitempty"`
	Default         bool   `json:"default,omitempty"`
	Forced          bool   `json:"forced,omitempty"`
	HearingImpaired bool   `json:"hearing_impaired,omitempty"`
}

// View is a session as returned to its owner (PlaybackSession).
type View struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Mode     Mode   `json:"mode"`
	Delivery struct {
		Protocol   string `json:"protocol"`
		URL        string `json:"url"`
		Renditions int    `json:"renditions"`
		// Subtitles are the WebVTT tracks of the file, on the player's clock:
		// their URLs follow timeline_offset_ms.
		Subtitles []SubtitleView `json:"subtitles"`
	} `json:"delivery"`
	DurationMs int64 `json:"duration_ms"`
	PositionMs int64 `json:"position_ms"`
	// Conversions: the media time at which the playlist starts, whether all
	// the output is there, and whether a seek is needed to go further.
	TimelineOffsetMs int64 `json:"timeline_offset_ms"`
	OutputComplete   bool  `json:"output_complete"`
	SeekToContinue   bool  `json:"seek_to_continue"`
	// Speed of the production, in times real time: under 1, the player
	// will wait (0 when unknown).
	ConversionSpeed float64 `json:"conversion_speed,omitempty"`
	// SoftwareFallback: the hardware failed, the processor took over.
	SoftwareFallback bool `json:"software_fallback,omitempty"`
	// VideoEncoder: what converts the picture now; empty when it is kept.
	VideoEncoder VideoEncoder `json:"video_encoder,omitempty"`
	// Lowered: "never pause" lowered the picture to this size (keepup.go).
	Lowered  *Lowered `json:"lowered,omitempty"`
	Selected struct {
		VersionID        string  `json:"version_id"`
		AudioTrackID     string  `json:"audio_track_id,omitempty"`
		SubtitleTrackID  *string `json:"subtitle_track_id"`
		SubtitleDelivery string  `json:"subtitle_delivery"`
	} `json:"selected"`
	Reasons []Reason `json:"reasons"`
	// Output: what goes out, picture, sound and the whole stream's bitrate.
	Output         *Output   `json:"output,omitempty"`
	Support        Support   `json:"support"`
	ClientProfile  string    `json:"client_profile"`
	TokenExpiresAt time.Time `json:"token_expires_at,omitzero"`
	RenewAfterMs   int64     `json:"renew_after_ms,omitempty"`
}

// state as seen now: a session without heartbeat is stalled, then expired.
func (s *Service) state(r Record) string {
	if r.EndedAt != nil {
		return r.State
	}
	idle := s.now().Sub(r.LastActivity)
	switch {
	case idle > ExpireAfter:
		return "expired"
	case idle > StallAfter && r.State == "playing":
		return "stalled"
	}
	return r.State
}

func (s *Service) view(r Record) View { return s.buildView(r, true) }

// buildView: without a token, the view gives no access to the media.
func (s *Service) buildView(r Record, withToken bool) View {
	var v View
	now := s.now().UTC()
	v.ID, v.State, v.Mode = id.Encode(id.Session, r.ID), s.state(r), r.Mode
	v.Delivery.Protocol, v.Delivery.Renditions = r.Plan.Delivery.Protocol, 1
	v.Delivery.Subtitles = []SubtitleView{}
	base := ""
	exp := now.Add(TokenTTL).Truncate(time.Second)
	if withToken && v.State != "expired" && r.EndedAt == nil {
		base = "/api/v1/media/s/" + s.signer.Issue(r.ID, exp)
		v.Delivery.URL = base + "/file"
		if r.Mode != DirectPlay {
			v.Delivery.URL = base + "/hls/" + transcoding.PlaylistName
		}
		v.TokenExpiresAt, v.RenewAfterMs = exp, RenewAfter.Milliseconds()
	}
	v.DurationMs, v.PositionMs = r.DurationMs, r.PositionMs
	v.Output, v.VideoEncoder = r.Plan.Output, r.Plan.VideoEncoder()
	v.Selected.VersionID = id.Encode(id.Version, r.VersionID)
	if r.Plan.Audio != nil {
		v.Selected.AudioTrackID = "a" + itoa(*r.Plan.Audio)
	}
	if r.Plan.Subtitle != nil {
		t := "s" + itoa(*r.Plan.Subtitle)
		v.Selected.SubtitleTrackID = &t
	}
	v.Selected.SubtitleDelivery = r.Plan.Subtitles
	v.Reasons, v.Support, v.ClientProfile = r.Plan.Reasons, r.Plan.Support, r.Plan.ClientProfile
	if s.runner != nil && r.Mode != DirectPlay {
		if in, ok := s.runner.Info(r.ID); ok {
			v.TimelineOffsetMs = in.Offset.Milliseconds()
			v.OutputComplete = in.Ended && !in.Failed && !in.Capped
			v.SeekToContinue = in.Capped
			v.ConversionSpeed = in.Speed
			v.SoftwareFallback = in.SoftwareFallback
			if v.VideoEncoder != "" && (in.SoftwareFallback || in.Chain == transcoding.ChainProcessor) {
				v.VideoEncoder = EncoderSoftware // planned on the card, made by the processor
			}
			if l := loweredOf(in); l != nil && v.Output != nil {
				v.Lowered = l
				out := *v.Output
				out.Width, out.Height = l.Width, l.Height
				v.Output = &out
			}
		}
	}
	if base != "" {
		query := ""
		if v.TimelineOffsetMs > 0 {
			query = "?offset_ms=" + strconv.FormatInt(v.TimelineOffsetMs, 10)
		}
		for _, t := range r.Plan.TextSubtitles {
			v.Delivery.Subtitles = append(v.Delivery.Subtitles, SubtitleView{TrackID: "s" + itoa(t.Stream),
				URL: base + "/subtitles/s" + itoa(t.Stream) + ".vtt" + query, External: t.External != "", Language: t.Language, Title: t.Title,
				Default: t.Default, Forced: t.Forced, HearingImpaired: t.HearingImpaired})
		}
	}
	return v
}

// MarshalPlan stores a plan.
func MarshalPlan(p Plan) string {
	b, _ := json.Marshal(p)
	return string(b)
}

// Resume is where an account stands in a work.
type Resume struct {
	PositionMs int64 `json:"position_ms"`
	DurationMs int64 `json:"duration_ms,omitempty"`
	Completed  bool  `json:"completed"`
}

// reachableMs is the furthest position a file still downloading can be read
// from: its share of the film, less a minute, as bytes do not say seconds
// exactly (ADR 0048, §5).
func reachableMs(a catalog.Arrival, durationMs int64) int64 {
	if durationMs <= 0 {
		return 0
	}
	return max(0, int64(a.Fraction()*float64(durationMs))-60_000)
}

// notArrived is the reason a position was brought back.
func notArrived(reachMs int64) Reason {
	return Reason{Code: "not_arrived_yet", Track: "container", Params: map[string]any{"reachable_ms": reachMs}}
}

// follow describes a file still downloading to the engine: read up to its
// whole size, or until the download is over (the catalogue no longer says
// it is arriving).
func (s *Service) follow(a catalog.Arrival) *transcoding.Follow {
	fileID := a.FileID
	return &transcoding.Follow{Total: a.Total, Over: func() bool {
		if s.arrival == nil {
			return true
		}
		_, still, err := s.arrival(context.Background(), fileID)
		return err == nil && !still
	}}
}

// SessionState is a session's plan and the state of its conversion (ok false
// without one): what a linked server relays of a session held here (ADR 0050).
func (s *Service) SessionState(ctx context.Context, p identity.Principal, sessionID id.ID) (Plan, transcoding.Info, bool, error) {
	r, err := s.own(ctx, p, sessionID)
	if err != nil {
		return Plan{}, transcoding.Info{}, false, err
	}
	if r.EndedAt != nil || s.now().Sub(r.LastActivity) > ExpireAfter {
		return Plan{}, transcoding.Info{}, false, s.endedError(r.ID)
	}
	if s.runner == nil || r.Mode == DirectPlay {
		return r.Plan, transcoding.Info{}, false, nil
	}
	in, ok := s.runner.Info(r.ID)
	return r.Plan, in, ok, nil
}

// SessionItem is the item a session of p plays.
func (s *Service) SessionItem(ctx context.Context, p identity.Principal, sessionID id.ID) (id.ID, error) {
	r, err := s.own(ctx, p, sessionID)
	if err != nil {
		return id.ID{}, err
	}
	return r.ItemID, nil
}
