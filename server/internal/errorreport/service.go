package errorreport

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"protoflix/server/internal/platform/logging"
)

// Mode is the admin's choice (ADR 0053 § 2).
type Mode string

const (
	// ModeAsk: a window asks at each important error. The default.
	ModeAsk Mode = "ask"
	// ModeNever: no window; the errors page still offers the report.
	ModeNever Mode = "never"
	// ModeAuto: reports leave without a window, at most once an hour. Only
	// when the server has somewhere to send them (Options.Send).
	ModeAuto Mode = "auto"
)

// Decision is the admin's answer for one error.
type Decision string

const (
	// Copied: the admin took the report (lot 0: copied it).
	Copied Decision = "copied"
	// Declined: "Ne pas envoyer".
	Declined Decision = "declined"
	// Sent: the server sent the report to the project (lot 1).
	Sent Decision = "sent"
)

// ErrUnavailable: sending is asked of a server that has nowhere to send
// (PROTOFLIX_ERROR_REPORTS_URL=off).
var ErrUnavailable = errors.New("errorreport: sending not available on this server")

// ErrSendingOff: sending is asked while the admin has not switched it on.
var ErrSendingOff = errors.New("errorreport: sending to the project is switched off")

// ErrUnknown: a mode or a decision that does not exist.
var ErrUnknown = errors.New("errorreport: unknown value")

// Options configure the service.
type Options struct {
	// Recent is the store of the logs' latest errors.
	Recent *logging.Recent
	// StatePath is the small JSON file that keeps the choice and the
	// answers. Empty: kept in memory only (tests).
	StatePath string
	// Version of the server: the answers are forgotten when it changes, a
	// new version may fail differently at the same place.
	Version string
	// Publish tells the admins an important error waits for their answer
	// (error_report.pending, no content).
	Publish func()
	// Every bounds the windows: at most one every Every (default 10 min).
	Every time.Duration
	// Env describes the server for a report (read again every 5 min).
	Env func(context.Context) Env
	// Send hands a report to the project (an HTTPSender). Nil: reports can
	// only be copied, whatever the admin chooses. Set, it is used only once
	// the admin switched sending on (SetSending).
	Send func(context.Context, Report) error
	// Reception names where reports go, for the admin (protoflix.club).
	Reception string
	// AutoEvery spaces automatic sending (default 1 h).
	AutoEvery time.Duration
	Logger    *slog.Logger
	Now       func() time.Time
}

// Service remembers the choice and the answers, and tells the admins when
// an important error appears.
type Service struct {
	o  Options
	mu sync.Mutex
	st state
	// lastPublish and timer space the notices.
	lastPublish time.Time
	timer       *time.Timer
	// autoTimer: an automatic sending is due.
	autoTimer *time.Timer
	lastAuto  time.Time

	envMu sync.Mutex
	env   Env
	envAt time.Time
}

// state is the file's content. Never a report: only fingerprints.
type state struct {
	Mode Mode `json:"mode"`
	// Sending: the admin switched on sending to the project (off by default).
	Sending bool `json:"sending"`
	// Schema of the reports the choice was made for: automatic sending was
	// consented for one list of fields, a new list asks again.
	Schema  int                 `json:"schema"`
	Version string              `json:"version"`
	Answers map[string]Decision `json:"answers"`
}

// New reads the state file, if any, and starts listening to the store.
func New(o Options) *Service {
	if o.Every <= 0 {
		o.Every = 10 * time.Minute
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Publish == nil {
		o.Publish = func() {}
	}
	if o.AutoEvery <= 0 {
		o.AutoEvery = time.Hour
	}
	if o.Env == nil {
		o.Env = func(context.Context) Env { return Env{Version: o.Version} }
	}
	s := &Service{o: o, st: state{Mode: ModeAsk, Schema: Schema, Version: o.Version, Answers: map[string]Decision{}}}
	if o.StatePath != "" {
		if b, err := os.ReadFile(o.StatePath); err == nil {
			var st state
			if json.Unmarshal(b, &st) == nil {
				switch {
				case st.Mode == ModeAsk || st.Mode == ModeNever:
					s.st.Mode = st.Mode
				// Automatic sending holds only for the fields it was chosen for,
				// and only while the server can send.
				case st.Mode == ModeAuto && st.Schema == Schema && o.Send != nil && st.Sending:
					s.st.Mode = ModeAuto
				}
				// The switch holds for the fields it was turned on for.
				s.st.Sending = st.Sending && st.Schema == Schema && o.Send != nil
				if st.Version == o.Version && st.Answers != nil {
					s.st.Answers = st.Answers
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			o.Logger.Warn("error reports: state not read", slog.Any("error", err))
		}
	}
	if o.Recent != nil {
		o.Recent.OnNew(s.seen)
		if s.st.Mode == ModeAuto {
			s.scheduleAuto()
		}
	}
	return s
}

// Sending says what a report can do here: "send" when the admin switched
// sending on (and the server has somewhere to send), else "copy".
func (s *Service) Sending() string {
	if s.canSend() {
		return "send"
	}
	return "copy"
}

func (s *Service) canSend() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.Send != nil && s.st.Sending
}

// Reception says where reports would go ("" when this server cannot send
// at all), and whether the admin switched sending on.
func (s *Service) Reception() (string, bool) {
	if s.o.Send == nil {
		return "", false
	}
	return s.o.Reception, s.canSend()
}

// SetSending is the admin's switch: send reports to the project, or only
// copy them. Off, automatic sending goes back to asking.
func (s *Service) SetSending(on bool) error {
	if s.o.Send == nil {
		return ErrUnavailable
	}
	s.mu.Lock()
	s.st.Sending, s.st.Schema = on, Schema
	if !on && s.st.Mode == ModeAuto {
		s.st.Mode = ModeAsk
	}
	err := s.saveLocked()
	s.mu.Unlock()
	return err
}

// Report builds the report of a group, with the server's description.
func (s *Service) Report(ctx context.Context, g logging.Group) Report {
	s.envMu.Lock()
	if s.envAt.IsZero() || s.o.Now().Sub(s.envAt) > 5*time.Minute {
		s.env, s.envAt = s.o.Env(ctx), s.o.Now()
	}
	env := s.env
	s.envMu.Unlock()
	return Build(g, env)
}

// SendGroups sends the reports of these groups now (the admin's "Envoyer"),
// and records them sent. Groups the store no longer holds are skipped.
func (s *Service) SendGroups(ctx context.Context, ids []string) (int, error) {
	if s.o.Send == nil {
		return 0, ErrUnavailable
	}
	if !s.canSend() {
		return 0, ErrSendingOff
	}
	sent := 0
	var done []string
	var firstErr error
	for _, id := range ids {
		g, ok := s.o.Recent.Get(id)
		if !ok {
			continue
		}
		if err := s.o.Send(ctx, s.Report(ctx, g)); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		sent++
		done = append(done, id)
	}
	if len(done) > 0 {
		if err := s.Answer(done, Sent); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return sent, firstErr
}

// scheduleAuto sends the waiting important errors once AutoEvery has passed
// since the last automatic sending.
func (s *Service) scheduleAuto() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoTimer != nil || s.st.Mode != ModeAuto {
		return
	}
	wait := s.o.AutoEvery - s.o.Now().Sub(s.lastAuto)
	if s.lastAuto.IsZero() || wait < 0 {
		wait = 0
	}
	s.autoTimer = time.AfterFunc(wait, s.autoSend)
}

func (s *Service) autoSend() {
	s.mu.Lock()
	s.autoTimer = nil
	s.lastAuto = s.o.Now()
	auto := s.st.Mode == ModeAuto
	s.mu.Unlock()
	if !auto {
		return
	}
	var ids []string
	for _, g := range s.pending() {
		ids = append(ids, g.ID)
	}
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if n, err := s.SendGroups(ctx, ids); err != nil {
		// Warn, not Error: an error here would itself become a report to send.
		s.o.Logger.Warn("error reports: automatic sending incomplete", slog.Int("sent", n), slog.Any("error", err))
	}
}

// Important says whether a group is worth a window: an error, not a warning,
// and at least once the server's own (not only requests their client gave up).
// Errors the client caused (4xx) are not logged at that level.
func Important(g logging.Group) bool {
	return g.Level == slog.LevelError.String() && g.Counted > 0
}

// Mode returns the admin's choice.
func (s *Service) Mode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Mode
}

// SetMode changes it.
func (s *Service) SetMode(m Mode) error {
	switch m {
	case ModeAsk, ModeNever:
	case ModeAuto:
		if s.o.Send == nil {
			return ErrUnavailable
		}
		if !s.canSend() {
			return ErrSendingOff
		}
	default:
		return ErrUnknown
	}
	s.mu.Lock()
	s.st.Mode, s.st.Schema = m, Schema
	err := s.saveLocked()
	s.mu.Unlock()
	switch {
	case err != nil:
	case m == ModeAsk:
		s.notify()
	case m == ModeAuto:
		s.scheduleAuto()
	}
	return err
}

// Pending returns the important errors no answer was given for, in this
// version, the most recent first. Empty when the admin chose ModeNever.
func (s *Service) Pending() []logging.Group {
	if s.Mode() != ModeAsk {
		return []logging.Group{} // no window: never asked, or sent without asking
	}
	return s.pending()
}

// pending: the important errors without an answer, whatever the mode.
func (s *Service) pending() []logging.Group {
	out := []logging.Group{}
	if s.o.Recent == nil {
		return out
	}
	s.mu.Lock()
	answers := make(map[string]bool, len(s.st.Answers))
	for k := range s.st.Answers {
		answers[k] = true
	}
	s.mu.Unlock()
	for _, g := range s.o.Recent.Snapshot(slog.LevelError).Groups {
		if Important(g) && !answers[g.ID] {
			out = append(out, g)
		}
	}
	return out
}

// Answer records the admin's decision for these groups.
func (s *Service) Answer(ids []string, d Decision) error {
	if d != Copied && d != Declined && d != Sent {
		return ErrUnknown
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if id != "" && len(id) <= 64 {
			s.st.Answers[id] = d
		}
	}
	// Bounded: the oldest answers go first, they concern errors long gone.
	if len(s.st.Answers) > 2000 {
		keys := make([]string, 0, len(s.st.Answers))
		for k := range s.st.Answers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys[:len(keys)-2000] {
			delete(s.st.Answers, k)
		}
	}
	return s.saveLocked()
}

// seen is called by the store with each group at its first counted line.
func (s *Service) seen(g logging.Group) {
	if !Important(g) {
		return
	}
	s.mu.Lock()
	mode, answered := s.st.Mode, s.st.Answers[g.ID] != ""
	s.mu.Unlock()
	switch {
	case answered:
	case mode == ModeAsk:
		s.notify()
	case mode == ModeAuto:
		s.scheduleAuto()
	}
}

// notify publishes at most once every Every; a notice that comes too soon
// is sent when the time is up, once.
func (s *Service) notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	wait := s.o.Every - now.Sub(s.lastPublish)
	if s.lastPublish.IsZero() || wait <= 0 {
		s.lastPublish = now
		go s.o.Publish()
		return
	}
	if s.timer != nil {
		return // one is already due
	}
	s.timer = time.AfterFunc(wait, func() {
		s.mu.Lock()
		s.timer = nil
		s.lastPublish = s.o.Now()
		s.mu.Unlock()
		s.o.Publish()
	})
}

// saveLocked writes the state file atomically. Called with mu held.
func (s *Service) saveLocked() error {
	if s.o.StatePath == "" {
		return nil
	}
	b, err := json.Marshal(s.st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.o.StatePath), 0o700); err != nil {
		return err
	}
	tmp := s.o.StatePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.o.StatePath)
}
