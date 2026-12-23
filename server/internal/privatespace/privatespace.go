// Package privatespace is « Ma bibliothèque » (ADR 0018): the space of an
// account, filled by resumable uploads within its quota. It holds an ordinary
// library whose owner alone sees it, administrators included: catalogue,
// analysis and playback have no special case.
package privatespace

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

const (
	maxOpenUploads  = 8
	uploadExpiresIn = 7 * 24 * time.Hour
	// settled: a file moved in whole is not being written, whatever its date
	// (the scanner waits for what changed lately).
	settled = 10 * time.Minute
)

// Error is a refusal with a stable code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

// Refusals.
var (
	ErrNotFound    = &Error{"not_found", 404, "not found"}
	ErrDisabled    = &Error{"private_library_disabled", 403, "this account has no private space: the administrator sets its quota"}
	ErrQuota       = &Error{"quota_exceeded", 507, "this file does not fit in the quota of this account"}
	ErrStorageFull = &Error{"storage_full", 507, "the server's disk has no room for this file"}
	ErrTooManyOpen = &Error{"too_many_uploads", 429, "too many uploads in progress: finish or cancel one"}
	ErrBadType     = &Error{"unsupported_media_type", 415, "only video, audio, picture and book files"}
	ErrNotMedia    = &Error{"not_media", 422, "this file holds neither picture nor sound"}
	ErrOffset      = &Error{"upload_offset_mismatch", 409, "the offset is not where this upload stands: ask for it with HEAD"}
	ErrBusy        = &Error{"upload_busy", 409, "another request is writing this upload"}
	ErrTooLong     = &Error{"upload_too_long", 413, "more bytes than announced"}
	ErrBadRequest  = &Error{"validation_failed", 422, "filename and a size above 0 are required"}
	ErrNeedConfirm = &Error{"confirmation_required", 428, "deleting needs X-Confirm-Delete: item"}
)

// Upload is an upload in progress.
type Upload struct {
	ID        id.ID
	Account   id.ID
	Filename  string
	Size      int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// OwnFile is a file of the catalogue in the account's space.
type OwnFile struct {
	ID      id.ID
	RelPath string
	Root    string
}

// Store keeps the uploads.
type Store interface {
	CreateUpload(ctx context.Context, u Upload) error
	Upload(ctx context.Context, uploadID id.ID) (Upload, error)
	Uploads(ctx context.Context, account id.ID) ([]Upload, error)
	TouchUpload(ctx context.Context, uploadID id.ID, at time.Time) error
	DeleteUpload(ctx context.Context, uploadID id.ID) error
	ExpiredUploads(ctx context.Context, before time.Time) ([]Upload, error)
	CreatePhoto(ctx context.Context, p Photo) error
	Photos(ctx context.Context, account id.ID, offset, limit int) ([]Photo, int, error)
	Photo(ctx context.Context, account, photoID id.ID) (Photo, error)
	DeletePhoto(ctx context.Context, account, photoID id.ID) error
	// OwnFiles lists the files under an item of this account's own library;
	// none: not the account's, or nothing left.
	OwnFiles(ctx context.Context, account, itemID id.ID) ([]OwnFile, error)
	MarkDeleted(ctx context.Context, files []id.ID, at time.Time) error
}

// Libraries is what the space needs of the libraries.
type Libraries interface {
	DeletePrivate(ctx context.Context, account id.ID) error
	EnsurePrivate(ctx context.Context, account id.ID, root string) (library.Library, library.Source, error)
	PrivateOf(ctx context.Context, account id.ID) (library.Library, library.Source, bool, error)
	ScanPrivate(ctx context.Context, src library.Source)
	CatalogChanged(libraryID id.ID)
}

// Options configure a Service.
type Options struct {
	Dir     string // every account's folder, and uploads in progress
	MinFree int64  // room to leave on the disk
	// MaxTotal caps all the spaces together, 0 for none: quotas are promises the
	// disk may not be able to keep at once.
	MaxTotal int64
	// ThumbDir holds the small copies of photos: a cache, made again if lost.
	ThumbDir string
	// MakeThumbnail makes one: nil without FFmpeg.
	MakeThumbnail func(ctx context.Context, root, rel string, width int) ([]byte, error)
	Prober        ma.Prober
	IsMedia       func(name string) bool
	// CheckBook checks a book sent (EPUB, PDF); known is false for any other name.
	CheckBook func(name, file string) (known bool, err error)
	Free      func(path string) (int64, bool)
	Now       func() time.Time
	Logger    *slog.Logger
}

// Service runs the private spaces.
type Service struct {
	store Store
	libs  Libraries
	o     Options
	mu    sync.Mutex
	busy  map[id.ID]bool
	// thumbs bounds the processes making thumbnails.
	thumbs chan struct{}
}

// New returns a Service.
func New(store Store, libs Libraries, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Free == nil {
		o.Free = storage.FreeBytes
	}
	if o.MinFree <= 0 {
		o.MinFree = 5 << 30
	}
	if err := os.MkdirAll(filepath.Join(o.Dir, ".incoming"), 0o700); err != nil {
		return nil, fmt.Errorf("private space: %w", err)
	}
	return &Service{store: store, libs: libs, o: o, busy: map[id.ID]bool{}, thumbs: make(chan struct{}, maxThumbnails)}, nil
}

// accountDir is opaque: no name of a person on the disk.
// AccountDir is the folder of an account's files, for the export of its data.
func (s *Service) AccountDir(account id.ID) string { return s.accountDir(account) }

func (s *Service) accountDir(account id.ID) string {
	return filepath.Join(s.o.Dir, hex.EncodeToString(account.Bytes()))
}

func (s *Service) partPath(uploadID id.ID) string {
	return filepath.Join(s.o.Dir, ".incoming", hex.EncodeToString(uploadID.Bytes())+".part")
}

// Usage is what an account's files take on the disk, the only truth: nothing
// to reconcile. What its library still holds in an older folder (the private
// spaces moved since) counts too: it is shown to the account all the same.
func (s *Service) Usage(ctx context.Context, account id.ID) int64 {
	dirs := []string{filepath.Clean(s.accountDir(account))}
	if s.libs != nil {
		lib, _, _, err := s.libs.PrivateOf(ctx, account)
		if err != nil {
			s.o.Logger.WarnContext(ctx, "private space: older folders not counted", slog.Any("error", err))
		}
		for _, src := range lib.Sources {
			if d := filepath.Clean(src.Root); !slices.ContainsFunc(dirs, func(o string) bool { return storage.Overlaps(d, o) }) {
				dirs = append(dirs, d)
			}
		}
	}
	var total int64
	for _, d := range dirs {
		total += dirSize(d)
	}
	return total
}

// Settle brings the libraries of the private spaces to their folders, once at
// startup: a data directory copied elsewhere kept the paths of the old one,
// and its videos did not play.
func (s *Service) Settle(ctx context.Context) error {
	entries, err := os.ReadDir(s.o.Dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		b, err := hex.DecodeString(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}
		account, err := id.FromBytes(b)
		if err != nil {
			continue
		}
		dir := s.accountDir(account)
		if filepath.Base(dir) != e.Name() {
			continue
		}
		if _, _, ok, err := s.libs.PrivateOf(ctx, account); err != nil {
			return err
		} else if !ok {
			continue // photos alone, or an account gone
		}
		if _, _, err := s.libs.EnsurePrivate(ctx, account, dir); err != nil {
			return err
		}
	}
	return nil
}

// UploadState is an upload as its owner sees it.
type UploadState struct {
	ID        string    `json:"id"`
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	Offset    int64     `json:"offset_bytes"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Space is the state of an account's space.
type Space struct {
	LibraryID     string        `json:"library_id,omitempty"`
	QuotaBytes    int64         `json:"quota_bytes"`
	UsedBytes     int64         `json:"used_bytes"`
	ReservedBytes int64         `json:"reserved_bytes"`
	Uploads       []UploadState `json:"uploads"`
}

func (s *Service) offsetOf(uploadID id.ID) int64 {
	st, err := os.Stat(s.partPath(uploadID))
	if err != nil {
		return 0
	}
	return st.Size()
}

func (s *Service) state(u Upload) UploadState {
	return UploadState{ID: id.Encode(id.Upload, u.ID), Filename: u.Filename, SizeBytes: u.Size, Offset: s.offsetOf(u.ID), UpdatedAt: u.UpdatedAt}
}

// SpaceOf says where the caller stands.
func (s *Service) SpaceOf(ctx context.Context, p identity.Principal) (Space, error) {
	out := Space{QuotaBytes: p.Policy.PrivateQuotaBytes, UsedBytes: s.Usage(ctx, p.AccountID), Uploads: []UploadState{}}
	lib, _, ok, err := s.libs.PrivateOf(ctx, p.AccountID)
	if err != nil {
		return out, err
	}
	if ok {
		out.LibraryID = id.Encode(id.Library, lib.ID)
	}
	ups, err := s.store.Uploads(ctx, p.AccountID)
	if err != nil {
		return out, err
	}
	for _, u := range ups {
		out.ReservedBytes += u.Size
		out.Uploads = append(out.Uploads, s.state(u))
	}
	return out, nil
}

// Create opens an upload. Everything that can be known is checked before a
// byte arrives; its size stays reserved until the end.
func (s *Service) Create(ctx context.Context, p identity.Principal, filename string, size int64) (UploadState, error) {
	if p.Policy.PrivateQuotaBytes <= 0 {
		return UploadState{}, ErrDisabled
	}
	name := storage.SafeName(filename)
	if filename == "" || name == "" || size <= 0 {
		return UploadState{}, ErrBadRequest
	}
	photo := isPhotoName(name)
	if !photo && s.o.IsMedia != nil && !s.o.IsMedia(name) {
		return UploadState{}, ErrBadType
	}
	if photo && size > maxPhoto {
		return UploadState{}, ErrPhotoTooLarge
	}
	s.mu.Lock() // two uploads at once must not share the same room
	defer s.mu.Unlock()
	ups, err := s.store.Uploads(ctx, p.AccountID)
	if err != nil {
		return UploadState{}, err
	}
	if len(ups) >= maxOpenUploads {
		return UploadState{}, ErrTooManyOpen
	}
	reserved := int64(0)
	for _, u := range ups {
		reserved += u.Size
	}
	if s.Usage(ctx, p.AccountID)+reserved+size > p.Policy.PrivateQuotaBytes {
		return UploadState{}, ErrQuota
	}
	if left, err := s.totalLeft(ctx); err != nil {
		return UploadState{}, err
	} else if size > left {
		return UploadState{}, ErrStorageFull
	}
	if free, known := s.o.Free(s.o.Dir); known {
		// What every open upload still has to write, every account's: two members whose quotas add up to
		// more than the disk must not both be let in (audit V1, 3.3).
		pending, err := s.pendingBytes(ctx)
		if err != nil {
			return UploadState{}, err
		}
		if free-pending-size < s.o.MinFree {
			return UploadState{}, ErrStorageFull
		}
	}
	now := s.o.Now().UTC().Truncate(time.Millisecond)
	u := Upload{ID: id.New(), Account: p.AccountID, Filename: name, Size: size, CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateUpload(ctx, u); err != nil {
		return UploadState{}, err
	}
	return s.state(u), nil
}

// pendingBytes is what the open uploads of every account have yet to write.
func (s *Service) pendingBytes(ctx context.Context) (int64, error) {
	ups, err := s.store.ExpiredUploads(ctx, s.o.Now().Add(100*365*24*time.Hour)) // all of them
	if err != nil {
		return 0, err
	}
	var n int64
	for _, u := range ups {
		n += max(u.Size-s.offsetOf(u.ID), 0)
	}
	return n, nil
}

// freeCheckEvery: how often a write in progress looks at the disk again.
const freeCheckEvery = 64 << 20

// guardedWriter stops a write once the disk falls to its reserve: others write too, and the check made
// before the copy does not hold for its whole length (audit V1, 3.3).
type guardedWriter struct {
	w       io.Writer
	since   int64
	enough  func() bool
	stopped bool
}

func (g *guardedWriter) Write(b []byte) (int, error) {
	if g.since+int64(len(b)) > freeCheckEvery {
		if !g.enough() {
			g.stopped = true
			return 0, ErrStorageFull
		}
		g.since = 0
	}
	n, err := g.w.Write(b)
	g.since += int64(n)
	return n, err
}

// DownloadTarget returns the account's own library for what it downloads,
// created if this is its first file.
func (s *Service) DownloadTarget(ctx context.Context, p identity.Principal) (id.ID, error) {
	if p.Policy.PrivateQuotaBytes <= 0 {
		return id.Nil, ErrDisabled
	}
	dir := s.accountDir(p.AccountID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return id.Nil, err
	}
	lib, _, err := s.libs.EnsurePrivate(ctx, p.AccountID, dir)
	return lib.ID, err
}

// Room says how many bytes an account can still receive: its quota, less its
// files and the uploads under way. A download's own part is not counted, as it
// is still outside the space.
func (s *Service) Room(ctx context.Context, account id.ID, quota int64) (int64, error) {
	ups, err := s.store.Uploads(ctx, account)
	if err != nil {
		return 0, err
	}
	left := quota - s.Usage(ctx, account)
	for _, u := range ups {
		left -= u.Size
	}
	total, err := s.totalLeft(ctx)
	if err != nil {
		return 0, err
	}
	return min(left, total), nil
}

// totalLeft is what the cap on all spaces together still leaves.
func (s *Service) totalLeft(ctx context.Context) (int64, error) {
	if s.o.MaxTotal <= 0 {
		return math.MaxInt64, nil
	}
	// All of them: none has been idle since the far future.
	ups, err := s.store.ExpiredUploads(ctx, s.o.Now().Add(100*365*24*time.Hour))
	if err != nil {
		return 0, err
	}
	left := s.o.MaxTotal
	for _, u := range ups {
		left -= u.Size
	}
	entries, err := os.ReadDir(s.o.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	for _, e := range entries {
		if e.IsDir() && e.Name() != ".incoming" {
			left -= dirSize(filepath.Join(s.o.Dir, e.Name()))
		}
	}
	return left, nil
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if st, err := d.Info(); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}

// RemoveAccount removes an account's space for good: what it was sending, its
// library and its files.
func (s *Service) RemoveAccount(ctx context.Context, account id.ID) error {
	ups, err := s.store.Uploads(ctx, account)
	if err != nil {
		return err
	}
	for _, u := range ups {
		if err := s.store.DeleteUpload(ctx, u.ID); err != nil {
			return err
		}
		if err := os.Remove(s.partPath(u.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := s.libs.DeletePrivate(ctx, account); err != nil {
		return err
	}
	if s.o.ThumbDir != "" {
		if err := os.RemoveAll(s.thumbDir(account)); err != nil {
			return err
		}
	}
	return os.RemoveAll(s.accountDir(account))
}

// claim marks an upload busy: one request at a time writes, aborts or purges it.
func (s *Service) claim(uploadID id.ID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[uploadID] {
		return false
	}
	s.busy[uploadID] = true
	return true
}

func (s *Service) release(uploadID id.ID) {
	s.mu.Lock()
	delete(s.busy, uploadID)
	s.mu.Unlock()
}

// own finds an upload of the caller; another's does not exist for it.
func (s *Service) own(ctx context.Context, p identity.Principal, uploadID id.ID) (Upload, error) {
	u, err := s.store.Upload(ctx, uploadID)
	if err != nil {
		return Upload{}, err
	}
	if u.Account != p.AccountID {
		return Upload{}, ErrNotFound
	}
	return u, nil
}

// Offset says how far an upload stands.
func (s *Service) Offset(ctx context.Context, p identity.Principal, uploadID id.ID) (UploadState, error) {
	u, err := s.own(ctx, p, uploadID)
	if err != nil {
		return UploadState{}, err
	}
	return s.state(u), nil
}

// Append writes a piece at its offset. What arrives before a cut is kept: the
// client asks where it stands and goes on. The last byte makes the file enter
// the library, after its type is checked.
func (s *Service) Append(ctx context.Context, p identity.Principal, uploadID id.ID, offset int64, body io.Reader) (UploadState, bool, error) {
	// Claimed before it is read: an abort or a purge between the two would otherwise free
	// the upload while this request writes it again (audit V1, 3.3).
	if !s.claim(uploadID) {
		return UploadState{}, false, ErrBusy
	}
	defer s.release(uploadID)
	u, err := s.own(ctx, p, uploadID)
	if err != nil {
		return UploadState{}, false, err
	}

	part := s.partPath(uploadID)
	have := s.offsetOf(uploadID)
	if offset != have {
		return s.state(u), false, ErrOffset
	}
	if free, known := s.o.Free(s.o.Dir); known && free-(u.Size-have) < s.o.MinFree {
		return s.state(u), false, ErrStorageFull
	}
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return s.state(u), false, err
	}
	guard := &guardedWriter{w: f, enough: func() bool {
		free, known := s.o.Free(s.o.Dir)
		return !known || free >= s.o.MinFree
	}}
	n, copyErr := io.Copy(guard, io.LimitReader(body, u.Size-have))
	syncErr := f.Sync()
	if err := f.Close(); err != nil && syncErr == nil {
		syncErr = err
	}
	now := s.o.Now().UTC().Truncate(time.Millisecond)
	if n > 0 {
		_ = s.store.TouchUpload(context.WithoutCancel(ctx), uploadID, now)
	}
	if syncErr != nil {
		return s.state(u), false, syncErr
	}
	if have+n < u.Size {
		if copyErr != nil {
			return s.state(u), false, copyErr // the client knows, and resumes
		}
		return s.state(u), false, nil
	}
	var extra [1]byte
	if m, _ := io.ReadFull(body, extra[:]); m > 0 {
		return s.state(u), false, ErrTooLong
	}
	if err := s.finish(context.WithoutCancel(ctx), u); err != nil {
		return UploadState{ID: id.Encode(id.Upload, u.ID), Filename: u.Filename, SizeBytes: u.Size}, false, err
	}
	st := UploadState{ID: id.Encode(id.Upload, u.ID), Filename: u.Filename, SizeBytes: u.Size, Offset: u.Size, UpdatedAt: now}
	return st, true, nil
}

// finish checks the real type and moves the file into the account's library.
func (s *Service) finish(ctx context.Context, u Upload) error {
	if isPhotoName(u.Filename) {
		return s.finishPhoto(ctx, u)
	}
	part := s.partPath(u.ID)
	if err := s.fits(ctx, u.Filename, part); err != nil {
		if errors.Is(err, ErrNotMedia) {
			_ = os.Remove(part)
			_ = s.store.DeleteUpload(ctx, u.ID)
		}
		return err // not checked (a timeout...): kept whole, sending its end again checks it again
	}
	dir := s.accountDir(u.Account)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_, src, err := s.libs.EnsurePrivate(ctx, u.Account, dir)
	if err != nil {
		return err
	}
	// Named as sent, made safe: the name and the tags identify it.
	final, err := storage.Import(dir, part, u.Filename)
	if err != nil {
		return err
	}
	past := s.o.Now().Add(-settled)
	_ = os.Chtimes(filepath.Join(dir, final), past, past)
	if err := s.store.DeleteUpload(ctx, u.ID); err != nil {
		return err
	}
	s.libs.ScanPrivate(ctx, src)
	return nil
}

// fits checks the real content of what was sent.
func (s *Service) fits(ctx context.Context, name, file string) error {
	if s.o.CheckBook != nil {
		if known, err := s.o.CheckBook(name, file); known {
			if _, disk := errors.AsType[*fs.PathError](err); disk {
				return err // the disk, not the book: what was sent is kept
			}
			if err != nil {
				return ErrNotMedia
			}
			return nil
		}
	}
	return s.isMedia(ctx, file)
}

func (s *Service) isMedia(ctx context.Context, file string) error {
	if s.o.Prober == nil {
		return nil // no ffprobe here: the analysis will say
	}
	root, err := storage.OpenRoot(filepath.Dir(file))
	if err != nil {
		return err
	}
	defer root.Close()
	a, err := s.o.Prober.Probe(ctx, root, filepath.Base(file))
	if err != nil {
		if errors.Is(err, ma.ErrUnreadable) {
			return ErrNotMedia
		}
		return err
	}
	for _, st := range a.Streams {
		if st.Kind == ma.Video || st.Kind == ma.Audio {
			return nil
		}
	}
	return ErrNotMedia
}

// Abort cancels an upload and frees what it reserved.
func (s *Service) Abort(ctx context.Context, p identity.Principal, uploadID id.ID) error {
	if _, err := s.own(ctx, p, uploadID); err != nil {
		return err
	}
	if !s.claim(uploadID) {
		return ErrBusy
	}
	defer s.release(uploadID)
	if err := s.store.DeleteUpload(ctx, uploadID); err != nil {
		return err
	}
	_ = os.Remove(s.partPath(uploadID))
	return nil
}

// DeleteItem removes a work of the caller's space from the disk: this cannot
// be undone, the caller has confirmed. Only ever within its own library.
func (s *Service) DeleteItem(ctx context.Context, p identity.Principal, itemID id.ID, confirm string) error {
	if confirm != "item" {
		return ErrNeedConfirm
	}
	files, err := s.store.OwnFiles(ctx, p.AccountID, itemID)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return ErrNotFound
	}
	ids := make([]id.ID, 0, len(files))
	for _, f := range files {
		root, err := storage.OpenRoot(f.Root)
		if err != nil {
			return err
		}
		err = root.Remove(path.Clean(f.RelPath))
		root.Close()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		ids = append(ids, f.ID)
	}
	if err := s.store.MarkDeleted(ctx, ids, s.o.Now().UTC().Truncate(time.Millisecond)); err != nil {
		return err
	}
	if lib, _, ok, err := s.libs.PrivateOf(ctx, p.AccountID); err == nil && ok {
		s.libs.CatalogChanged(lib.ID)
	}
	return nil
}

// Purge removes the uploads abandoned for a week.
func (s *Service) Purge(ctx context.Context) (int, error) {
	old, err := s.store.ExpiredUploads(ctx, s.o.Now().Add(-uploadExpiresIn))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range old {
		if !s.claim(u.ID) {
			continue
		}
		err := s.store.DeleteUpload(ctx, u.ID)
		if err == nil {
			_ = os.Remove(s.partPath(u.ID))
			n++
		}
		s.release(u.ID)
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
