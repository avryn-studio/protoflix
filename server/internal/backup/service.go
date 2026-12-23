package backup

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Kind of a destination.
type Kind string

// Kinds.
const (
	KindFolder Kind = "folder"
	KindS3     Kind = "s3"
)

// DefaultKeep and MaxKeep bound the number of copies kept at a destination.
const (
	DefaultKeep = 7
	MaxKeep     = 365
)

// Settings of the backups.
type Settings struct {
	PublicKey    []byte // nil: no recovery key yet, nothing is backed up
	KeyCreatedAt time.Time
	Schedule     Schedule
}

// Schedule says when: every day or every week, from an hour of the machine's clock.
type Schedule struct {
	Enabled   bool `json:"enabled"`
	EveryDays int  `json:"every_days"`
	Hour      int  `json:"hour"`
}

// Destination is where backups go, and how the last ones went.
type Destination struct {
	ID     id.ID
	Kind   Kind
	Path   string   // of a folder
	S3     S3Config // of a bucket
	Secret string   // of a bucket; sealed in the database, never given back
	Keep   int

	CreatedAt   time.Time
	LastAttempt *time.Time
	LastSuccess *time.Time
	LastSize    int64
	Copies      int
	Skipped     int // files of the last backup that could not be read
	Failures    int // in a row
	LastError   Reason
}

// ErrNotFound: no such destination.
var ErrNotFound = errors.New("backup: destination not found")

// Store keeps the settings and the destinations.
type Store interface {
	Settings(ctx context.Context) (Settings, error)
	SetKey(ctx context.Context, public []byte, at time.Time) error
	SetSchedule(ctx context.Context, s Schedule) error
	// Destinations lists them, oldest first. One whose secret cannot be opened
	// any more has an empty Secret.
	Destinations(ctx context.Context) ([]Destination, error)
	Save(ctx context.Context, d Destination) error // its settings: created or changed
	Record(ctx context.Context, d Destination) error
	Delete(ctx context.Context, d id.ID) error
}

// Options wire the service.
type Options struct {
	Store Store
	// Source of the archive; its Snapshot is made by the service at each run.
	Source Source
	// Snapshot writes a consistent, checked copy of the database into dest.
	Snapshot func(ctx context.Context, dest string) error
	// WorkDir holds the archive before it leaves.
	WorkDir string
	// Server tells this server's backups from another's: 8 characters.
	Server  string
	Version string
	Schema  int64
	// Enqueue asks the job queue for a run; hasten runs one that waits now.
	Enqueue func(ctx context.Context, requested time.Time, hasten bool) (jobID string, err error)
	// Changed tells the administrators' pages to read again.
	Changed func()
	Log     *slog.Logger
	Now     func() time.Time // its location is the schedule's
}

// Service makes the backups.
type Service struct {
	o       Options
	running sync.Mutex
}

// New returns the service.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Changed == nil {
		o.Changed = func() {}
	}
	return &Service{o: o}
}

// Error is a refusal the API gives as it is.
type Error struct {
	Code    string
	Message string
	Status  int
}

func (e *Error) Error() string { return e.Message }

// ErrorCode is the API's stable code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the API's status.
func (e *Error) HTTPStatus() int { return e.Status }

// Refusals.
var (
	ErrNoKey         = &Error{"backup_no_key", "Create the recovery key first", 409}
	ErrNoDestination = &Error{"backup_no_destination", "Add a destination first", 409}
	ErrBadKey        = &Error{"backup_bad_key", ErrBadRecoveryKey.Error(), 400}
	ErrBadSettings   = &Error{"backup_bad_settings", "These settings are not valid", 400}
	errGone          = &Error{"not_found", "Destination not found", 404}
)

// refused turns a destination's fault into an answer: its code is the reason,
// prefixed. The message never repeats an address or a key.
func refused(err error) error {
	var f *Fault
	if errors.As(err, &f) {
		return &Error{"backup_" + string(f.Reason), "The destination was refused: " + string(f.Reason), 422}
	}
	return err
}

/* ---------- Settings ---------- */

// SetRecoveryKey takes the recovery key, keeps its public half and forgets it.
func (s *Service) SetRecoveryKey(ctx context.Context, recovery string) error {
	k, err := ParseRecoveryKey(recovery)
	if err != nil {
		return ErrBadKey
	}
	if err := s.o.Store.SetKey(ctx, k.PublicKey().Bytes(), s.o.Now()); err != nil {
		return err
	}
	s.o.Changed()
	return nil
}

// CheckRecoveryKey says whether a key typed by the administrator opens the
// backups made from now on, and its name.
func (s *Service) CheckRecoveryKey(ctx context.Context, recovery string) (keyID string, matches bool, err error) {
	k, err := ParseRecoveryKey(recovery)
	if err != nil {
		return "", false, ErrBadKey
	}
	st, err := s.o.Store.Settings(ctx)
	if err != nil {
		return "", false, err
	}
	return KeyID(k.PublicKey()), string(st.PublicKey) == string(k.PublicKey().Bytes()), nil
}

// SetSchedule changes when backups are made.
func (s *Service) SetSchedule(ctx context.Context, c Schedule) error {
	if (c.EveryDays != 1 && c.EveryDays != 7) || c.Hour < 0 || c.Hour > 23 {
		return ErrBadSettings
	}
	if err := s.o.Store.SetSchedule(ctx, c); err != nil {
		return err
	}
	s.o.Changed()
	return nil
}

// Input is a destination as the administrator gives it. An empty Secret keeps
// the one the destination has.
type Input struct {
	Kind   Kind      `json:"kind"`
	Path   string    `json:"path"`
	S3     *S3Config `json:"s3"`
	Secret string    `json:"secret_access_key"`
	Keep   int       `json:"keep"`
}

// SaveDestination adds a destination (nil at) or changes one, once a trial
// showed that backups can be written there.
func (s *Service) SaveDestination(ctx context.Context, at *id.ID, in Input) (id.ID, error) {
	if in.Keep == 0 {
		in.Keep = DefaultKeep
	}
	if in.Keep < 1 || in.Keep > MaxKeep {
		return id.Nil, ErrBadSettings
	}
	all, err := s.o.Store.Destinations(ctx)
	if err != nil {
		return id.Nil, err
	}
	d := Destination{ID: id.New(), Kind: in.Kind, CreatedAt: s.o.Now()}
	if at != nil {
		old, ok := find(all, *at)
		if !ok {
			return id.Nil, errGone
		}
		if d = old; in.Kind != "" && in.Kind != old.Kind {
			return id.Nil, ErrBadSettings
		}
	} else if len(all) >= 10 {
		return id.Nil, ErrBadSettings
	}
	d.Keep = in.Keep
	switch d.Kind {
	case KindFolder:
		if d.Path, err = CheckFolder(in.Path, s.o.Source.DataDir); err != nil {
			return id.Nil, refused(err)
		}
	case KindS3:
		if in.S3 == nil {
			return id.Nil, ErrBadSettings
		}
		was := d.S3
		if d.S3, err = in.S3.Check(); err != nil {
			return id.Nil, refused(err)
		}
		if in.Secret != "" {
			d.Secret = strings.TrimSpace(in.Secret)
		} else if at != nil && (was.Endpoint != d.S3.Endpoint || was.AccessKey != d.S3.AccessKey) {
			// The kept secret goes to the storage it was given for, nowhere else.
			return id.Nil, refused(fault(S3Invalid, errors.New("a new address or access key needs its secret key")))
		}
	default:
		return id.Nil, ErrBadSettings
	}
	for _, o := range all {
		if o.ID != d.ID && o.Kind == d.Kind && o.Path == d.Path && o.S3.Endpoint == d.S3.Endpoint && o.S3.Bucket == d.S3.Bucket && o.S3.Prefix == d.S3.Prefix {
			return id.Nil, &Error{"backup_destination_exists", "This destination is already there", 409}
		}
	}
	t, err := s.target(d)
	if err == nil {
		trial, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		err = t.Prepare(trial)
	}
	if err != nil {
		s.o.Log.InfoContext(ctx, "backup: destination refused", slog.String("kind", string(d.Kind)), slog.Any("error", err))
		return id.Nil, refused(err)
	}
	if err := s.o.Store.Save(ctx, d); err != nil {
		return id.Nil, err
	}
	s.o.Changed()
	return d.ID, nil
}

// DeleteDestination forgets a destination; the copies there stay.
func (s *Service) DeleteDestination(ctx context.Context, d id.ID) error {
	if err := s.o.Store.Delete(ctx, d); errors.Is(err, ErrNotFound) {
		return errGone
	} else if err != nil {
		return err
	}
	s.o.Changed()
	return nil
}

func find(all []Destination, d id.ID) (Destination, bool) {
	for _, x := range all {
		if x.ID == d {
			return x, true
		}
	}
	return Destination{}, false
}

func (s *Service) target(d Destination) (Target, error) {
	if d.Kind == KindFolder {
		return &Folder{Path: d.Path, Mark: s.o.Server}, nil
	}
	if d.Secret == "" {
		return nil, fault(SecretUnreadable, errors.New("the secret key must be entered again"))
	}
	return NewS3(d.S3, d.Secret)
}

/* ---------- What the page reads ---------- */

// View is the state of the backups. No secret in it.
type View struct {
	Key          *KeyView          `json:"key"`
	Schedule     Schedule          `json:"schedule"`
	NextAt       *time.Time        `json:"next_at"`
	Running      bool              `json:"running"`
	Destinations []DestinationView `json:"destinations"`
}

// KeyView names the recovery key.
type KeyView struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
}

// DestinationView is a destination and how its backups go.
type DestinationView struct {
	ID          string     `json:"id"`
	Kind        Kind       `json:"kind"`
	Label       string     `json:"label"`
	Path        string     `json:"path,omitempty"`
	S3          *S3Config  `json:"s3,omitempty"`
	Keep        int        `json:"keep"`
	LastAttempt *time.Time `json:"last_attempt_at"`
	LastSuccess *time.Time `json:"last_success_at"`
	LastSize    int64      `json:"last_size_bytes"`
	Copies      int        `json:"copies"`
	Skipped     int        `json:"skipped_files"`
	Failures    int        `json:"failures"`
	LastError   Reason     `json:"last_error,omitempty"`
	NextAt      *time.Time `json:"next_at"`
}

func label(d Destination) string {
	if d.Kind == KindFolder {
		return d.Path
	}
	host := d.S3.Endpoint
	if u, err := url.Parse(host); err == nil {
		host = u.Host
	}
	l := d.S3.Bucket
	if d.S3.Prefix != "" {
		l += "/" + d.S3.Prefix
	}
	return l + " (" + host + ")"
}

// View reads the state.
func (s *Service) View(ctx context.Context) (View, error) {
	st, err := s.o.Store.Settings(ctx)
	if err != nil {
		return View{}, err
	}
	all, err := s.o.Store.Destinations(ctx)
	if err != nil {
		return View{}, err
	}
	v := View{Schedule: st.Schedule, Destinations: []DestinationView{}}
	if s.running.TryLock() {
		s.running.Unlock()
	} else {
		v.Running = true
	}
	if pub, err := ecdh.X25519().NewPublicKey(st.PublicKey); err == nil {
		v.Key = &KeyView{ID: KeyID(pub), CreatedAt: st.KeyCreatedAt.UTC()}
	}
	for _, d := range all {
		dv := DestinationView{ID: id.Encode(id.BackupDestination, d.ID), Kind: d.Kind, Label: label(d), Path: d.Path, Keep: d.Keep,
			LastAttempt: d.LastAttempt, LastSuccess: d.LastSuccess, LastSize: d.LastSize, Copies: d.Copies, Skipped: d.Skipped,
			Failures: d.Failures, LastError: d.LastError}
		if d.Kind == KindS3 {
			cfg := d.S3
			dv.S3 = &cfg
		}
		if v.Key != nil && st.Schedule.Enabled {
			next := nextAt(st.Schedule, d, s.o.Now()).UTC()
			dv.NextAt = &next
			if v.NextAt == nil || next.Before(*v.NextAt) {
				v.NextAt = &next
			}
		}
		v.Destinations = append(v.Destinations, dv)
	}
	return v, nil
}

/* ---------- When ---------- */

// nextAt is when a destination wants its next backup: at the chosen hour, a day
// or a week after the last success; the day after a failure, whatever the pace.
func nextAt(c Schedule, d Destination, now time.Time) time.Time {
	after := d.CreatedAt
	if d.LastSuccess != nil {
		after = d.LastSuccess.AddDate(0, 0, c.EveryDays-1)
	}
	if d.LastAttempt != nil && (d.LastSuccess == nil || d.LastAttempt.After(*d.LastSuccess)) {
		after = *d.LastAttempt
	}
	after = after.In(now.Location())
	at := time.Date(after.Year(), after.Month(), after.Day(), c.Hour, 0, 0, 0, now.Location())
	if !at.After(after) {
		at = time.Date(after.Year(), after.Month(), after.Day()+1, c.Hour, 0, 0, 0, now.Location())
	}
	return at
}

// Tick asks for a backup when one is due. A server that was off at the time
// catches up when it starts.
func (s *Service) Tick(ctx context.Context) error {
	st, err := s.o.Store.Settings(ctx)
	if err != nil || !st.Schedule.Enabled || st.PublicKey == nil {
		return err
	}
	all, err := s.o.Store.Destinations(ctx)
	if err != nil {
		return err
	}
	now := s.o.Now()
	for _, d := range all {
		if !nextAt(st.Schedule, d, now).After(now) {
			// Under way already: the queue keeps one run at a time.
			_, err := s.o.Enqueue(ctx, now, false)
			return err
		}
	}
	return nil
}

// Run watches the clock until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.sweep()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.WarnContext(ctx, "backup: schedule not read", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// BackUpNow asks for a backup to every destination.
func (s *Service) BackUpNow(ctx context.Context) (string, error) {
	st, err := s.o.Store.Settings(ctx)
	if err != nil {
		return "", err
	}
	if st.PublicKey == nil {
		return "", ErrNoKey
	}
	all, err := s.o.Store.Destinations(ctx)
	if err != nil {
		return "", err
	}
	if len(all) == 0 {
		return "", ErrNoDestination
	}
	return s.o.Enqueue(ctx, s.o.Now(), true)
}

/* ---------- A run ---------- */

const workPrefix = "offsite-work-"

// sweep removes what a stop left: the clear copy of the database among them.
func (s *Service) sweep() {
	old, _ := filepath.Glob(filepath.Join(s.o.WorkDir, workPrefix+"*"))
	for _, p := range old {
		_ = os.RemoveAll(p)
	}
}

// Report of a run.
type Report struct {
	Sent    int   `json:"sent"`
	Failed  int   `json:"failed"`
	Size    int64 `json:"size_bytes"`
	Files   int   `json:"files"`
	Skipped int   `json:"skipped_files"`
}

// Do makes one archive and sends it to the destinations that have had none
// since requested: a second try leaves alone those the first one served. The
// error holds the first failure, by its reason.
func (s *Service) Do(ctx context.Context, requested time.Time, progress func(float64)) (Report, error) {
	var rep Report
	if !s.running.TryLock() {
		return rep, errors.New("a backup is already under way")
	}
	defer s.o.Changed()
	defer s.running.Unlock()
	if progress == nil {
		progress = func(float64) {}
	}
	st, err := s.o.Store.Settings(ctx)
	if err != nil {
		return rep, err
	}
	if st.PublicKey == nil {
		return rep, ErrNoKey
	}
	pub, err := ecdh.X25519().NewPublicKey(st.PublicKey)
	if err != nil {
		return rep, err
	}
	all, err := s.o.Store.Destinations(ctx)
	if err != nil {
		return rep, err
	}
	now := s.o.Now()
	var todo []Destination
	for _, d := range all {
		if d.LastSuccess == nil || d.LastSuccess.Before(requested) {
			d.LastAttempt = &now
			if err := s.o.Store.Record(ctx, d); err != nil {
				return rep, err
			}
			todo = append(todo, d)
		}
	}
	if len(todo) == 0 {
		return rep, nil
	}
	s.o.Changed()

	if err := os.MkdirAll(s.o.WorkDir, 0o700); err != nil {
		return rep, err
	}
	s.sweep()
	work, err := os.MkdirTemp(s.o.WorkDir, workPrefix)
	if err != nil {
		return rep, err
	}
	defer os.RemoveAll(work)

	a, w, err := s.archive(ctx, work, pub, now)
	if err != nil {
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		err = fault(ReasonOf(err, ArchiveFailed), err)
		for _, d := range todo {
			s.failed(ctx, d, err)
		}
		rep.Failed = len(todo)
		return rep, err
	}
	rep.Size, rep.Files, rep.Skipped = a.Size, w.Files, len(w.Skipped)
	progress(0.5)

	var first error
	for i, d := range todo {
		if err := s.sendTo(ctx, d, a, len(w.Skipped)); err != nil {
			if ctx.Err() != nil {
				return rep, ctx.Err() // the server stops, the job was cancelled: no failure of the destination
			}
			s.failed(ctx, d, err)
			rep.Failed++
			if first == nil {
				first = err
			}
		} else {
			rep.Sent++
		}
		s.o.Changed()
		progress(0.5 + 0.5*float64(i+1)/float64(len(todo)))
	}
	return rep, first
}

// archive makes the sealed file in work, and removes the clear copy.
func (s *Service) archive(ctx context.Context, work string, pub *ecdh.PublicKey, now time.Time) (Archive, Written, error) {
	src := s.o.Source
	src.Snapshot = filepath.Join(work, "database")
	if st, err := os.Stat(filepath.Join(src.DataDir, src.Database)); err == nil {
		if free, ok := storage.FreeBytes(work); ok && free < 2*st.Size()+256<<20 {
			return Archive{}, Written{}, fault(ServerDiskFull, fmt.Errorf("%d bytes free", free))
		}
	}
	if err := s.o.Snapshot(ctx, src.Snapshot); err != nil {
		return Archive{}, Written{}, workFault(err)
	}
	a := Archive{Name: backupName(s.o.Server, now), Path: filepath.Join(work, "archive")}
	f, err := os.OpenFile(a.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return a, Written{}, workFault(err)
	}
	h := sha256.New()
	w, err := WriteArchive(ctx, io.MultiWriter(f, h), pub, Manifest{CreatedAt: now.UTC(), ServerVersion: s.o.Version, SchemaVersion: s.o.Schema}, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	_ = os.Remove(src.Snapshot)
	if err != nil {
		return a, w, workFault(err)
	}
	st, err := os.Stat(a.Path)
	if err != nil {
		return a, w, err
	}
	a.Size, a.SHA256 = st.Size(), [32]byte(h.Sum(nil))
	if n := len(w.Skipped); n > 0 {
		s.o.Log.WarnContext(ctx, "backup: files that could not be read are not in it", slog.Int("count", n), slog.Any("files", w.Skipped[:min(n, 20)]))
	}
	return a, w, nil
}

func workFault(err error) error {
	if diskFull(err) {
		return fault(ServerDiskFull, err)
	}
	return err
}

func (s *Service) sendTo(ctx context.Context, d Destination, a Archive, skipped int) error {
	t, err := s.target(d)
	if err != nil {
		return err
	}
	if err := t.Put(ctx, a); err != nil {
		return err
	}
	done := s.o.Now()
	d.LastSuccess, d.LastSize, d.Skipped, d.Failures, d.LastError = &done, a.Size, skipped, 0, ""
	// Old copies go only now that a new one is there. Not being able to remove
	// them does not undo the backup.
	copies, err := s.prune(ctx, t, d.Keep, a.Name)
	if err != nil {
		s.o.Log.WarnContext(ctx, "backup: old copies not removed", slog.String("destination", label(d)), slog.Any("error", err))
	}
	d.Copies = copies
	if err := s.o.Store.Record(ctx, d); err != nil {
		return err
	}
	s.o.Log.InfoContext(ctx, "backup done", slog.String("destination", label(d)), slog.String("file", a.Name), slog.Int64("bytes", a.Size), slog.Int("copies", copies))
	return nil
}

// prune keeps the newest keep copies of this server, the one just made always.
func (s *Service) prune(ctx context.Context, t Target, keep int, made string) (int, error) {
	list, err := t.List(ctx, ServerPrefix(s.o.Server))
	if err != nil {
		return 1, err
	}
	left := len(list)
	for _, c := range list {
		if left <= keep {
			break
		}
		if c.Name == made {
			continue
		}
		if err := t.Remove(ctx, c.Name); err != nil {
			return left, err
		}
		left--
	}
	return left, nil
}

func (s *Service) failed(ctx context.Context, d Destination, err error) {
	d.Failures++
	d.LastError = ReasonOf(err, WriteFailed)
	s.o.Log.WarnContext(ctx, "backup: failed", slog.String("destination", label(d)), slog.String("reason", string(d.LastError)),
		slog.Int("failures", d.Failures), slog.Any("error", err))
	if rerr := s.o.Store.Record(ctx, d); rerr != nil {
		s.o.Log.WarnContext(ctx, "backup: failure not recorded", slog.Any("error", rerr))
	}
}
