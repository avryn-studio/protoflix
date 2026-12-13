// Package offline keeps titles on a phone, to watch without a network
// (mobile plan, step 7).
//
// A copy is the file itself when the phone plays it as it is (the playback
// decision says so, with every rule of a real playback), or else an MP4 a job
// makes for it in the cache: H.264 and AAC at the quality asked. The phone
// downloads it with HTTP Range, and on its return to a network sends what was
// watched meanwhile. Copies are an account's right of their own
// (offline_allowed), and are re-checked at every download: a title that is
// no longer the account's cannot be fetched.
package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// JobConvert is the job that makes a converted copy.
const JobConvert = "offline.convert"

// MaxCopies bounds the copies of one account: a phone holds a few films, not a library.
const MaxCopies = 50

// Modes, states and qualities, as stored and as the API gives them.
const (
	ModeOriginal  = "original"
	ModeConverted = "converted"

	Preparing = "preparing"
	Ready     = "ready"
	Failed    = "failed"
)

// Quality is what the phone asks for: the file as it is when it plays it,
// or a conversion of this size.
type Quality struct {
	Name    string
	Height  int
	Bitrate int64 // video, bits/s
}

// Qualities, by name. "original" falls back to "high" when the phone cannot play the file.
var Qualities = map[string]Quality{
	"original": {Name: "original"},
	"high":     {Name: "high", Height: 1080, Bitrate: 6_000_000},
	"medium":   {Name: "medium", Height: 720, Bitrate: 3_000_000},
	"low":      {Name: "low", Height: 480, Bitrate: 1_200_000},
}

// Copy is one stored copy.
type Copy struct {
	ID        id.ID
	Account   id.ID
	Item      id.ID
	File      id.ID
	Version   id.ID
	Mode      string
	Quality   string
	State     string
	Job       *id.ID
	Size      int64
	Error     string
	CreatedAt time.Time
	ReadyAt   *time.Time
}

// ProgressEntry is what was watched without a network.
type ProgressEntry struct {
	Item       id.ID
	PositionMs int64
	DurationMs int64
	Completed  bool
	At         time.Time
}

// Store keeps copies and records offline progress.
type Store interface {
	// Add keeps a new copy, or returns the existing one for the same file and quality.
	Add(ctx context.Context, c Copy) (Copy, bool, error)
	Get(ctx context.Context, account, copyID id.ID) (Copy, error)
	List(ctx context.Context, account id.ID) ([]Copy, error)
	Count(ctx context.Context, account id.ID) (int, error)
	SetJob(ctx context.Context, copyID, job id.ID) error
	MarkReady(ctx context.Context, copyID id.ID, size int64, at time.Time) error
	MarkFailed(ctx context.Context, copyID id.ID, code string) error
	Delete(ctx context.Context, account, copyID id.ID) error
	// Exists reports whether a copy is still wanted (its job checks before and after).
	Exists(ctx context.Context, copyID id.ID) (bool, error)
	// IDs lists every copy, for the cache's cleaning.
	IDs(ctx context.Context) (map[id.ID]bool, error)
	// SaveProgress records offline progress; the latest event wins, as for a playback.
	SaveProgress(ctx context.Context, account id.ID, entries []ProgressEntry, now time.Time) error
}

// ErrNotFound is refused for a copy that is not the account's.
var ErrNotFound = errors.New("offline: copy not found")

// Errors of a request.
var (
	ErrForbidden  = errors.New("offline: this account may not keep copies")
	ErrTooMany    = errors.New("offline: too many copies")
	ErrNotReady   = errors.New("offline: the copy is not ready")
	ErrBadQuality = errors.New("offline: unknown quality")
	ErrCannotMake = errors.New("offline: this server cannot convert (FFmpeg missing)")
	// ErrNoSpace: converting would leave the disk of the copies, often the database's, too full.
	ErrNoSpace = errors.New("offline: not enough room on the server's disk for the copy")
	// A title a linked server shares (ADR 0050): kept only if that server
	// allows copying it, and only as it is.
	ErrLinkedNoCopy = errors.New("offline: the server sharing this title does not allow copying it")
	ErrLinkedAsIs   = errors.New("offline: a shared title is kept only as it is, and this device cannot play it so")
)

// keepFree is the room a conversion leaves on the disk of the copies, which often holds the database
// too: 10 GiB, as for the downloads (audit V1, 11.5).
const keepFree = 10 << 30

// FreeBytes says how much room is left at a path; storage.FreeBytes, replaced in tests.
var FreeBytes = storage.FreeBytes

// roomFor says whether size more bytes fit in dir, keeping keepFree. Unknown room: yes.
func roomFor(dir string, size int64) bool {
	free, ok := FreeBytes(dir)
	return !ok || free-size >= keepFree
}

// Options wire the service.
type Options struct {
	Store Store
	// Media finds the file of an item for an account, rights checked (catalog.Service.Playable).
	Media func(ctx context.Context, p identity.Principal, item id.ID, version *id.ID) (catalog.Playable, error)
	// Plan decides as a playback would (playback.Service.Preview).
	Plan func(ctx context.Context, p identity.Principal, r playback.Request) (playback.Plan, error)
	Jobs *jobs.Queue
	// Dir holds the converted copies (in the cache, outside the transcode folder emptied at start).
	Dir string
	// CanConvert: FFmpeg is there.
	CanConvert bool
	// Linked says whether a file stands for one a linked server shares, and
	// what that server allows for it (view, play, copy); OpenLinked reads it
	// from there (ADR 0050). Nil: no links.
	Linked     func(ctx context.Context, fileID id.ID) (linked bool, level string, err error)
	OpenLinked func(ctx context.Context, fileID id.ID, size int64) (io.ReadSeekCloser, error)
	Logger     *slog.Logger
	Now        func() time.Time
}

// Service serves an account's copies.
type Service struct {
	o Options
}

// New returns a service; Run keeps its folder clean.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// Request asks for a copy of an item, for the phone that declares client.
type Request struct {
	Item    id.ID
	Version *id.ID
	Quality string
	Client  playback.ClientCaps
}

// View is a copy as the API gives it.
type View struct {
	ID        string     `json:"id"`
	ItemID    string     `json:"item_id"`
	VersionID string     `json:"version_id"`
	Mode      string     `json:"mode"`
	Quality   string     `json:"quality"`
	State     string     `json:"state"`
	Progress  *float64   `json:"progress"`
	SizeBytes int64      `json:"size_bytes"`
	Container string     `json:"container"`
	Error     string     `json:"error,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ReadyAt   *time.Time `json:"ready_at"`
}

func allowed(p identity.Principal) bool { return p.IsAdmin() || p.Policy.OfflineAllowed }

// Ask makes a copy, or returns the one already asked for this file and quality.
func (s *Service) Ask(ctx context.Context, p identity.Principal, r Request) (View, error) {
	if !allowed(p) {
		return View{}, ErrForbidden
	}
	q, ok := Qualities[r.Quality]
	if r.Quality == "" {
		q, ok = Qualities["original"], true
	}
	if !ok {
		return View{}, ErrBadQuality
	}
	media, err := s.o.Media(ctx, p, r.Item, r.Version)
	if err != nil {
		return View{}, err
	}
	n, err := s.o.Store.Count(ctx, p.AccountID)
	if err != nil {
		return View{}, err
	}
	if n >= MaxCopies {
		return View{}, ErrTooMany
	}
	linked := false
	if s.o.Linked != nil {
		var lv string
		if linked, lv, err = s.o.Linked(ctx, media.FileID); err != nil {
			return View{}, err
		}
		if linked && lv != "copy" {
			return View{}, ErrLinkedNoCopy
		}
	}
	if linked {
		q = Qualities["original"] // what is made over there stays as it is
	}
	mode := ModeConverted
	if q.Name == "original" {
		version := media.VersionID
		plan, err := s.o.Plan(ctx, p, playback.Request{ItemID: r.Item, VersionID: &version, Quality: "original", Client: r.Client})
		if err == nil && plan.Mode == playback.DirectPlay {
			mode = ModeOriginal
		} else if linked {
			return View{}, ErrLinkedAsIs
		} else {
			q = Qualities["high"] // the phone cannot play it as it is: the best conversion
		}
	}
	now := s.o.Now().UTC()
	c := Copy{ID: id.NewAt(now), Account: p.AccountID, Item: media.ItemID, File: media.FileID, Version: media.VersionID,
		Mode: mode, Quality: q.Name, State: Preparing, CreatedAt: now}
	if mode == ModeOriginal {
		c.State, c.Size, c.ReadyAt = Ready, media.Size, &now
	} else if !s.o.CanConvert {
		return View{}, ErrCannotMake
	} else if !roomFor(s.o.Dir, media.Size) {
		// A conversion is at most about the original's size: refused before it fills the disk.
		return View{}, ErrNoSpace
	}
	got, created, err := s.o.Store.Add(ctx, c)
	if err == nil && !created {
		if got = s.settle(ctx, got); got.State == Failed {
			got, created, err = s.o.Store.Add(ctx, c) // replaces it: asking again is trying again
		}
	}
	if err != nil {
		return View{}, err
	}
	if created && got.Mode == ModeConverted {
		if err := s.enqueue(ctx, got, media, q); err != nil {
			_ = s.o.Store.MarkFailed(ctx, got.ID, "not_queued")
			return View{}, err
		}
		got, _ = s.o.Store.Get(ctx, p.AccountID, got.ID)
	}
	return s.view(ctx, got, media.Container), nil
}

// payload is a conversion job's: what to read and how to write it. Never shown to a client.
type payload struct {
	Copy string                  `json:"copy"`
	Spec transcoding.ConvertSpec `json:"spec"`
}

func (s *Service) enqueue(ctx context.Context, c Copy, media catalog.Playable, q Quality) error {
	spec := ConvertSpec(media, q)
	owner := c.Account
	j, _, err := s.o.Jobs.Enqueue(ctx, jobs.EnqueueRequest{Type: JobConvert, Label: "Copie pour un téléphone",
		LabelKey: JobConvert, Payload: payload{Copy: id.Encode(id.OfflineCopy, c.ID), Spec: spec}, Priority: s.fairPriority(ctx, c), MaxAttempts: 2,
		IdempotencyKey: "offline:" + id.Encode(id.OfflineCopy, c.ID), Owner: &owner})
	if err != nil {
		return err
	}
	return s.o.Store.SetJob(ctx, c.ID, j.ID)
}

// fairPriority: conversions run one at a time, so an account's copies come after the first
// ones of the others. Each copy already waiting for the account lowers the next one by one
// step, from 20 down to 1 (audit V1, 11.5): fifty copies asked at once no longer make every
// other account wait behind them.
func (s *Service) fairPriority(ctx context.Context, c Copy) int {
	copies, err := s.o.Store.List(ctx, c.Account)
	if err != nil {
		return 20
	}
	waiting := 0
	for _, o := range copies {
		if o.ID != c.ID && o.State == Preparing && o.Mode == ModeConverted {
			waiting++
		}
	}
	return max(1, 20-waiting)
}

// ConvertSpec chooses what to keep and what to encode for a quality: the
// default audio track and the main picture; a picture that already fits is copied.
// Fitting includes the rate: a quality's rate is a ceiling the account is shown
// as a size, so a copied picture never goes above it either.
func ConvertSpec(media catalog.Playable, q Quality) transcoding.ConvertSpec {
	spec := transcoding.ConvertSpec{Root: media.SourceRoot, RelPath: media.RelPath, VideoIndex: -1, AudioIndex: -1,
		Duration: media.Duration, Height: q.Height, VideoBitrate: q.Bitrate, AudioChannels: 2}
	var video, audio *ma.Stream
	for i := range media.Streams {
		st := &media.Streams[i]
		switch st.Kind {
		case ma.Video:
			if video == nil {
				video = st
			}
		case ma.Audio:
			if audio == nil || (st.Default && !audio.Default) {
				audio = st
			}
		}
	}
	if video != nil {
		spec.VideoIndex = video.Index
		fits := video.Codec == "h264" && video.BitDepth <= 8 && video.HDR == ma.SDR && !video.Interlaced &&
			(q.Height == 0 || video.Height <= q.Height) && video.BitRate > 0 && video.BitRate <= q.Bitrate
		spec.CopyVideo = fits
		spec.Deinterlace = video.Interlaced
		spec.ToneMap = video.HDR != ma.SDR && video.HDR != ""
		spec.HLG = video.HDR == ma.HLG
		spec.DoVi = video.HDR == ma.DolbyVision && video.DVProfile == 5
		if q.Height > 0 && video.Height > 0 && video.Height < q.Height {
			spec.Height = 0 // never made larger
		}
	}
	if audio != nil {
		spec.AudioIndex = audio.Index
		spec.CopyAudio = audio.Codec == "aac" && audio.Channels > 0 && audio.Channels <= 2
		spec.AudioSampleRate = audio.SampleRate
	}
	return spec
}

// List returns the account's copies, newest first.
func (s *Service) List(ctx context.Context, p identity.Principal) ([]View, error) {
	list, err := s.o.Store.List(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(list))
	for _, c := range list {
		c = s.settle(ctx, c)
		out = append(out, s.view(ctx, c, ""))
	}
	return out, nil
}

// Get returns one of the account's copies.
func (s *Service) Get(ctx context.Context, p identity.Principal, copyID id.ID) (View, error) {
	c, err := s.o.Store.Get(ctx, p.AccountID, copyID)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, s.settle(ctx, c), ""), nil
}

// queueDelay: a copy is tied to its job right after it is kept; without one
// for this long, the server stopped in between, or the job is gone.
const queueDelay = time.Minute

// settle marks failed a copy still being prepared that nothing prepares any
// more. The handler says how a conversion ended, but not every job ends in
// it: one cancelled from the tasks page, or given up after the server stopped
// in the middle of it, left its copy "preparing" for good, and asking again
// returned that one.
func (s *Service) settle(ctx context.Context, c Copy) Copy {
	if c.State != Preparing || c.Mode != ModeConverted || s.o.Jobs == nil {
		return c
	}
	code := "conversion_failed"
	if c.Job == nil {
		if s.o.Now().Sub(c.CreatedAt) < queueDelay {
			return c
		}
		code = "not_queued"
	} else if j, err := s.o.Jobs.Get(ctx, *c.Job); err == nil && !j.State.Terminal() || err != nil && !errors.Is(err, jobs.ErrNotFound) {
		return c
	}
	// Read again: the copy may have become ready just before its job ended.
	now, err := s.o.Store.Get(ctx, c.Account, c.ID)
	if err != nil || now.State != Preparing {
		if err == nil {
			c = now
		}
		return c
	}
	if err := s.o.Store.MarkFailed(ctx, c.ID, code); err != nil {
		s.o.Logger.WarnContext(ctx, "offline: a copy left without its job could not be marked failed", slog.Any("error", err))
		return c
	}
	now.State, now.Error = Failed, code
	return now
}

func (s *Service) view(ctx context.Context, c Copy, container string) View {
	v := View{ID: id.Encode(id.OfflineCopy, c.ID), ItemID: id.Encode(id.Item, c.Item), VersionID: id.Encode(id.Version, c.Version),
		Mode: c.Mode, Quality: c.Quality, State: c.State, SizeBytes: c.Size, Error: c.Error, CreatedAt: c.CreatedAt, ReadyAt: c.ReadyAt,
		Container: "mp4"}
	if c.Mode == ModeOriginal {
		v.Container = container
	}
	if c.State == Preparing && c.Job != nil && s.o.Jobs != nil {
		if j, err := s.o.Jobs.Get(ctx, *c.Job); err == nil && j.Progress != nil {
			f := *j.Progress
			v.Progress = &f
		}
	}
	return v
}

// File is a copy opened for download.
type File struct {
	Body    io.ReadSeekCloser
	Size    int64
	ModTime time.Time
	Name    string // a file name for the phone, with its extension
	Type    string
}

// Open opens a ready copy for download, the account's rights to the title checked again.
func (s *Service) Open(ctx context.Context, p identity.Principal, copyID id.ID) (File, error) {
	if !allowed(p) {
		return File{}, ErrForbidden
	}
	c, err := s.o.Store.Get(ctx, p.AccountID, copyID)
	if err != nil {
		return File{}, err
	}
	if c.State != Ready {
		return File{}, ErrNotReady
	}
	version := c.Version
	media, err := s.o.Media(ctx, p, c.Item, &version)
	if err != nil {
		return File{}, err
	}
	if c.Mode == ModeConverted {
		f, err := os.Open(filepath.Join(s.o.Dir, fileName(c.ID)))
		if err != nil {
			return File{}, ErrNotReady
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return File{}, err
		}
		return File{Body: f, Size: st.Size(), ModTime: st.ModTime(), Name: fileName(c.ID), Type: "video/mp4"}, nil
	}
	if s.o.Linked != nil {
		if linked, lv, err := s.o.Linked(ctx, media.FileID); err != nil {
			return File{}, err
		} else if linked {
			if lv != "copy" {
				return File{}, ErrLinkedNoCopy
			}
			body, err := s.o.OpenLinked(ctx, media.FileID, media.Size)
			if err != nil {
				return File{}, err
			}
			ext := extOf(media.Container)
			return File{Body: body, Size: media.Size, ModTime: time.UnixMilli(media.MTime), Name: id.Encode(id.OfflineCopy, c.ID) + ext, Type: contentType(ext)}, nil
		}
	}
	root, err := storage.OpenRoot(media.SourceRoot)
	if err != nil {
		return File{}, err
	}
	f, err := root.Open(media.RelPath)
	root.Close()
	if err != nil {
		return File{}, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return File{}, err
	}
	ext := strings.ToLower(filepath.Ext(media.RelPath))
	return File{Body: f, Size: st.Size(), ModTime: st.ModTime(), Name: id.Encode(id.OfflineCopy, c.ID) + ext, Type: contentType(ext)}, nil
}

// extOf names a received file, kept here without its name, by its container.
func extOf(container string) string {
	c := strings.ToLower(container)
	switch {
	case strings.Contains(c, "matroska"):
		return ".mkv"
	case strings.Contains(c, "webm"):
		return ".webm"
	case strings.Contains(c, "mp4"), strings.Contains(c, "mov"):
		return ".mp4"
	}
	return ""
}

func contentType(ext string) string {
	switch ext {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mkv":
		return "video/x-matroska"
	case ".webm":
		return "video/webm"
	}
	return "application/octet-stream"
}

// Remove deletes a copy: its job stops, its converted file goes.
func (s *Service) Remove(ctx context.Context, p identity.Principal, copyID id.ID) error {
	c, err := s.o.Store.Get(ctx, p.AccountID, copyID)
	if err != nil {
		return err
	}
	if c.Job != nil && c.State == Preparing && s.o.Jobs != nil {
		_, _ = s.o.Jobs.Cancel(ctx, *c.Job)
	}
	if err := s.o.Store.Delete(ctx, p.AccountID, copyID); err != nil {
		return err
	}
	if c.Mode == ModeConverted {
		_ = os.Remove(filepath.Join(s.o.Dir, fileName(c.ID)))
	}
	return nil
}

// SaveProgress records what the account watched without a network.
func (s *Service) SaveProgress(ctx context.Context, p identity.Principal, entries []ProgressEntry) error {
	now := s.o.Now().UTC()
	for i := range entries {
		// A clock ahead of the server's cannot win over what happens next.
		if entries[i].At.After(now) {
			entries[i].At = now
		}
	}
	return s.o.Store.SaveProgress(ctx, p.AccountID, entries, now)
}

// Run cleans the folder at start and once a day: a converted file whose copy is gone, a part left by a crash.
func (s *Service) Run(ctx context.Context) {
	s.clean(ctx)
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.clean(ctx)
		}
	}
}

func (s *Service) clean(ctx context.Context) {
	known, err := s.o.Store.IDs(ctx)
	if err != nil {
		return
	}
	entries, err := os.ReadDir(s.o.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		base := strings.TrimSuffix(strings.TrimSuffix(name, ".mp4"), ".part")
		u, err := id.Decode(id.OfflineCopy, base)
		info, _ := e.Info()
		if e.IsDir() {
			// A conversion's folder: what tells its age is the file it writes.
			if written, err := os.Stat(filepath.Join(s.o.Dir, name, base+".part.mp4")); err == nil {
				info = written
			}
		}
		partial := strings.HasSuffix(name, ".part.mp4") || (e.IsDir() && strings.HasSuffix(name, workSuffix))
		stale := partial && info != nil && s.o.Now().Sub(info.ModTime()) > 24*time.Hour
		if err != nil || !known[u] || stale {
			if err := os.RemoveAll(filepath.Join(s.o.Dir, name)); err == nil {
				s.o.Logger.InfoContext(ctx, "offline: stray file removed", slog.String("file", name))
			}
		}
	}
}

// workSuffix names the folder of a conversion under way.
const workSuffix = ".part"

// fileName is a converted copy's file in the folder.
func fileName(c id.ID) string { return id.Encode(id.OfflineCopy, c) + ".mp4" }

// Converter makes a converted copy (ffmpeg.Engine.Convert).
type Converter interface {
	Convert(ctx context.Context, s transcoding.ConvertSpec, dir, name string, progress func(float64)) error
}

// Handler runs the conversion jobs: written beside, renamed once whole.
func Handler(store Store, conv Converter, dir string, now func() time.Time) jobs.Handler {
	return func(ctx context.Context, l jobs.Lease, progress jobs.Progress) (json.RawMessage, error) {
		var pl payload
		if err := json.Unmarshal(l.Payload, &pl); err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		copyID, err := id.Decode(id.OfflineCopy, pl.Copy)
		if err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		if ok, err := store.Exists(ctx, copyID); err != nil || !ok {
			return nil, err // removed meanwhile: nothing to do
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
		// Closed again: before jobs had a folder each, the media service's
		// account was given this one (mediaexec.Confine).
		_ = os.Chmod(dir, 0o750)
		// Room checked again when the conversion starts: others may have filled the disk since.
		if !roomFor(dir, 0) {
			_ = store.MarkFailed(context.WithoutCancel(ctx), copyID, "no_space")
			return nil, jobs.Permanent("no_space", ErrNoSpace)
		}
		// The engine writes in a folder of this job only, not beside the other
		// copies (audit V1, zone 12.1).
		work := filepath.Join(dir, id.Encode(id.OfflineCopy, copyID)+workSuffix)
		_ = os.RemoveAll(work) // a previous attempt's
		if err := os.Mkdir(work, 0o700); err != nil {
			return nil, err
		}
		defer os.RemoveAll(work)
		part := id.Encode(id.OfflineCopy, copyID) + ".part.mp4"
		err = conv.Convert(ctx, pl.Spec, work, part, func(f float64) { progress(f) })
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, transcoding.ErrUnreadable) || l.Attempt >= l.MaxAttempts {
				_ = store.MarkFailed(context.WithoutCancel(ctx), copyID, "conversion_failed")
				return nil, jobs.Permanent("conversion_failed", err)
			}
			return nil, err
		}
		final := filepath.Join(dir, fileName(copyID))
		if err := os.Rename(filepath.Join(work, part), final); err != nil {
			return nil, err
		}
		st, err := os.Stat(final)
		if err != nil {
			return nil, err
		}
		if ok, _ := store.Exists(ctx, copyID); !ok { // removed during the conversion
			_ = os.Remove(final)
			return nil, nil
		}
		if err := store.MarkReady(ctx, copyID, st.Size(), now().UTC()); err != nil {
			return nil, err
		}
		return json.RawMessage(fmt.Sprintf(`{"size_bytes":%d}`, st.Size())), nil
	}
}
