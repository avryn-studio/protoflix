// Package library manages libraries and their sources (directories), and
// watches the health of those sources.
//
// Rules (docs/architecture/flows.md §1 and §10):
//   - only admins create, change or delete libraries; an account sees the
//     libraries its policy allows, without any filesystem path;
//   - a root is validated (absolute, not a system area, not the server's
//     data directory, no overlap with another source) and probed before it
//     is accepted;
//   - a source that is down is "unavailable": its titles stay, nothing is
//     ever deleted because a disk or a share went away;
//   - deleting a library or a source needs an explicit confirmation and
//     never touches the files on disk.
package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/fsinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Kind of library.
type Kind string

// Kinds an admin can create (private libraries come with ADR 0018).
const (
	Movies Kind = "movies"
	Series Kind = "series"
	Music  Kind = "music"
	// Private: an account's own (ADR 0018). Nobody creates it by hand, and no
	// list of libraries shows it to anyone else, administrators included.
	Private  Kind = "private"
	Personal Kind = "personal"
	// Books: EPUB and PDF, read here (ADR 0073).
	Books Kind = "books"
)

func (k Kind) valid() bool {
	return k == Movies || k == Series || k == Music || k == Personal || k == Books
}

// Source is a directory of a library.
type Source struct {
	ID             id.ID
	LibraryID      id.ID
	Root           string // absolute path: admin views only
	State          storage.State
	StateSince     time.Time
	StateDetail    string // admin views only
	Filesystem     string // e.g. "local", "network (cifs)"
	LastSeenOnline *time.Time
	LastFullScan   *time.Time
}

// Library groups sources of one kind.
type Library struct {
	ID      id.ID
	Name    string
	Kind    Kind
	Sources []Source
	// AcceptsDownloads: accounts allowed to download may send files here.
	// Seeing a library is not the right to add to it.
	AcceptsDownloads bool
	// PreviewsEnabled: seek bar images are made for its files.
	PreviewsEnabled bool
	CreatedAt       time.Time
}

// Store persists libraries. Implementations return ErrNotFound.
type Store interface {
	Atomic(ctx context.Context, fn func(Store) error) error
	CreateLibrary(ctx context.Context, l Library) error
	GetLibrary(ctx context.Context, libraryID id.ID) (Library, error)
	ListLibraries(ctx context.Context) ([]Library, error) // with sources
	// PrivateLibrary finds an account's own library; ErrNotFound if none.
	PrivateLibrary(ctx context.Context, account id.ID) (Library, error)
	// LibraryForJobs reads any library, private ones too: jobs only.
	LibraryForJobs(ctx context.Context, libraryID id.ID) (Library, error)
	CreatePrivateLibrary(ctx context.Context, l Library, account id.ID) error
	// OwnerOf says whose library it is; nil: a shared one.
	OwnerOf(ctx context.Context, libraryID id.ID) (*id.ID, error)
	RenameLibrary(ctx context.Context, libraryID id.ID, name string, at time.Time) (bool, error)
	SetAcceptsDownloads(ctx context.Context, libraryID id.ID, accepts bool, at time.Time) (bool, error)
	SetPreviewsEnabled(ctx context.Context, libraryID id.ID, enabled bool, at time.Time) (bool, error)
	DeleteLibrary(ctx context.Context, libraryID id.ID) (bool, error)
	CreateSource(ctx context.Context, s Source, at time.Time) error
	AllSources(ctx context.Context) ([]Source, error)
	DeleteSource(ctx context.Context, libraryID, sourceID id.ID) (bool, error)
	UpdateSourceState(ctx context.Context, s Source) error
	// MoveSource gives a source another folder, its files kept as they are
	// in the catalogue.
	MoveSource(ctx context.Context, sourceID id.ID, root string) error
	CountLibraries(ctx context.Context, ids []id.ID) (int, error)
	// FileStats returns present files and bytes per library.
	FileStats(ctx context.Context) (map[id.ID]Stats, error)
	// SourceHasFiles says whether a source holds files the catalogue knows
	// as there.
	SourceHasFiles(ctx context.Context, sourceID id.ID) (bool, error)
	// ItemCounts counts the works of each library under an age limit
	// (catalog.AgeLimitValue).
	ItemCounts(ctx context.Context, ageLimit int64) (map[id.ID]Counts, error)
	// FederatedVisible lists the libraries received from linked servers that
	// an account sees (ADR 0050). Every other method ignores them.
	FederatedVisible(ctx context.Context, account id.ID) ([]id.ID, error)
}

// Counts are the works of a library an account can open. PendingMatches, for
// administrators, are those waiting for a decision.
type Counts struct {
	Items          int
	PendingMatches int
}

// Stats counts the present files of a library.
type Stats struct {
	Files int
	Bytes int64
	// LastScan is the end of the last scan that went through, of any kind.
	LastScan *time.Time
}

// ScanRequest asks for a scan of one source; it returns the job ID.
type ScanRequest func(ctx context.Context, src Source, full, force bool) (string, error)

// Error is a library domain error (implements httpapi.CodedError).
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }
func (e *Error) Is(t error) bool   { o, ok := t.(*Error); return ok && o.Code == e.Code }

// Errors.
var (
	ErrNotFound   = &Error{"not_found", http.StatusNotFound, "library not found"}
	ErrForbidden  = &Error{"forbidden", http.StatusForbidden, "not allowed"}
	ErrNameTaken  = &Error{"conflict", http.StatusConflict, "a library already has this name"}
	ErrConfirm    = &Error{"confirmation_required", http.StatusPreconditionRequired, "this deletion must be confirmed"}
	ErrReadOnly   = &Error{"library_read_only", http.StatusConflict, "the server may not write to this library's folder"}
	ErrLastSource = &Error{"conflict", http.StatusConflict, "a library needs at least one source; delete the library instead"}
)

func invalid(field, msg string) error {
	return &Error{Code: "validation_failed", Status: http.StatusUnprocessableEntity, Msg: field + ": " + msg}
}

// Service implements the library use cases.
type Service struct {
	store      Store
	dataDir    string
	privateDir string
	bus        *events.Bus
	log        *slog.Logger
	now        func() time.Time
	probe      func(root string) storage.Check
	scan       ScanRequest
	isMedia    func(name string) bool

	previews func(ctx context.Context, src Source) error
	places   func() []Place

	changeMu      sync.Mutex
	changeEvery   time.Duration
	changeLast    map[id.ID]time.Time
	changePending map[id.ID]bool
	// changeHeard: told at once of every change, before the event (catalogue totals).
	changeHeard func(libraryID id.ID)

	counts keptCounts
}

// Options configures a Service.
type Options struct {
	DataDir    string      // refused as (or inside) a library
	PrivateDir string      // same
	Bus        *events.Bus // optional
	Logger     *slog.Logger
	Now        func() time.Time
	Probe      func(root string) storage.Check // tests; default storage.Probe
	// Scan enqueues a scan; called with full=true for every new source.
	Scan ScanRequest
	// IsMedia says whether a file name would be indexed (folder browser's
	// counts: the scanner's rule). Nil: no counts.
	IsMedia func(name string) bool
	// CatalogEventEvery bounds the catalogue events of a library (tests;
	// default catalogEventEvery).
	CatalogEventEvery time.Duration
	// Previews queues the seek bar images of a source. Nil: this server cannot make any.
	Previews func(ctx context.Context, src Source) error
	// Places are starting points of the folder browser besides the disks: what the
	// administrator opened to the server on Windows (winapp). Nil: none.
	Places func() []Place
}

// Place is a folder, or a share of another machine, to offer first.
type Place struct {
	Path    string
	Network bool
}

// NewService returns the library service.
func NewService(store Store, o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Probe == nil {
		o.Probe = storage.Probe
	}
	if o.CatalogEventEvery <= 0 {
		o.CatalogEventEvery = catalogEventEvery
	}
	return &Service{store: store, dataDir: o.DataDir, privateDir: o.PrivateDir, bus: o.Bus, log: o.Logger, now: o.Now, probe: o.Probe, scan: o.Scan, isMedia: o.IsMedia,
		previews: o.Previews, places: o.Places, changeEvery: o.CatalogEventEvery, changeLast: map[id.ID]time.Time{}, changePending: map[id.ID]bool{}}
}

func (s *Service) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// Exist reports whether all ids are shared libraries (identity policies).
func (s *Service) Exist(ctx context.Context, ids []id.ID) (bool, error) {
	n, err := s.store.CountLibraries(ctx, ids)
	return n == len(ids), err
}

// Visible reports whether p may see library l.
func Visible(p identity.Principal, libraryID id.ID) bool {
	if p.IsAdmin() || p.Policy.AllLibraries {
		return true
	}
	for _, l := range p.Policy.LibraryIDs {
		if l == libraryID {
			return true
		}
	}
	return false
}

// closedTo says a library is another account's private space: it opens to its owner alone, through
// their own routes, administrators included (ADR 0018). Its id may be seen elsewhere (a job, an event):
// no route of shared libraries reads or changes it for anyone else (audit V1, 2.2).
func (s *Service) closedTo(ctx context.Context, p identity.Principal, libraryID id.ID) error {
	owner, err := s.store.OwnerOf(ctx, libraryID)
	if err != nil {
		return err
	}
	if owner != nil && *owner != p.AccountID {
		return ErrNotFound
	}
	return nil
}

// List returns the libraries p may see. Sources are included for admins only.
func (s *Service) List(ctx context.Context, p identity.Principal) ([]Library, error) {
	all, err := s.store.ListLibraries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Library, 0, len(all))
	for _, l := range all {
		if !Visible(p, l.ID) {
			continue
		}
		if !p.IsAdmin() {
			l.Sources = nil
		}
		out = append(out, l)
	}
	return out, nil
}

// Get returns one library, or ErrNotFound when p may not see it.
func (s *Service) Get(ctx context.Context, p identity.Principal, libraryID id.ID) (Library, error) {
	if !Visible(p, libraryID) {
		return Library{}, ErrNotFound
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return Library{}, err
	}
	l, err := s.store.GetLibrary(ctx, libraryID)
	if err != nil {
		return Library{}, err
	}
	if !p.IsAdmin() {
		l.Sources = nil
	}
	return l, nil
}

// Stable reasons a folder is refused, besides those of storage: API
// contract, added to, never renamed.
const (
	ReasonOverlapsSource   = "overlaps_source"
	ReasonOverlapsRequest  = "overlaps_request"
	ReasonUnavailable      = "unavailable"
	ReasonPermissionDenied = "permission_denied"
	ReasonIOError          = "io_error"
)

// pathRefusal splits a storage refusal into its code and its text.
func pathRefusal(err error) (code, text string) {
	var pe *storage.PathError
	if errors.As(err, &pe) {
		return pe.Code, pe.Detail
	}
	return "invalid_path", err.Error()
}

// PathCheck is the result of TestPath.
type PathCheck struct {
	Path  string // normalised
	Check storage.Check
	// Problem explains why the path cannot be used, in plain words;
	// ProblemCode is its stable form, for clients to translate.
	Problem     string
	ProblemCode string
	// Write: whether downloads could be filed there; it never refuses a folder.
	Write WriteCheck
}

// TestPath validates and probes a folder before it is added (admin).
func (s *Service) TestPath(ctx context.Context, p identity.Principal, path string) (PathCheck, error) {
	if !p.IsAdmin() {
		return PathCheck{}, ErrForbidden
	}
	pc, err := s.checkRoot(ctx, path, nil)
	// Also for a folder a library already has: opening it to downloads asks how.
	if err == nil && (pc.Problem == "" || pc.ProblemCode == ReasonOverlapsSource) {
		pc.Write = writeCheck(pc.Path, pc.Check.Filesystem.Kind)
	}
	return pc, err
}

func (s *Service) checkRoot(ctx context.Context, path string, alsoNew []string) (PathCheck, error) {
	root, err := storage.NormalizeRoot(path, s.dataDir)
	if err == nil && s.privateDir != "" {
		// The accounts' private spaces, when they are not in the data directory.
		_, err = storage.NormalizeRoot(path, s.privateDir)
	}
	if err != nil {
		code, text := pathRefusal(err)
		return PathCheck{Path: path, Problem: text, ProblemCode: code}, nil
	}
	pc := PathCheck{Path: root}
	existing, err := s.store.AllSources(ctx)
	if err != nil {
		return pc, err
	}
	for _, src := range existing {
		if storage.Overlaps(root, src.Root) {
			pc.Problem, pc.ProblemCode = "this folder overlaps a source already used by a library", ReasonOverlapsSource
			return pc, nil
		}
	}
	for _, other := range alsoNew {
		if storage.Overlaps(root, other) {
			pc.Problem, pc.ProblemCode = "two folders of this request overlap", ReasonOverlapsRequest
			return pc, nil
		}
	}
	pc.Check = s.probe(root)
	switch pc.Check.State {
	case storage.Unavailable:
		pc.Problem, pc.ProblemCode = "the folder does not exist or is not reachable (is the disk or share mounted?)", ReasonUnavailable
	case storage.PermissionDenied:
		pc.Problem, pc.ProblemCode = "the server's account cannot read this folder (fix its permissions)", ReasonPermissionDenied
	case storage.IOError:
		pc.Problem, pc.ProblemCode = "the folder answers with input/output errors", ReasonIOError
	}
	return pc, nil
}

// Create adds a library with its sources (admin). Every folder must pass
// TestPath.
func (s *Service) Create(ctx context.Context, p identity.Principal, name string, kind Kind, paths []string) (Library, error) {
	if !p.IsAdmin() {
		return Library{}, ErrForbidden
	}
	name = strings.TrimSpace(name)
	if err := checkName(name); err != nil {
		return Library{}, err
	}
	if !kind.valid() {
		return Library{}, invalid("kind", "expected movies, series, music, books or personal")
	}
	if len(paths) == 0 || len(paths) > 32 {
		return Library{}, invalid("paths", "1 to 32 folders")
	}
	now := s.clock()
	lib := Library{ID: id.New(), Name: name, Kind: kind, CreatedAt: now}
	var roots []string
	for _, path := range paths {
		pc, err := s.checkRoot(ctx, path, roots)
		if err != nil {
			return Library{}, err
		}
		if pc.Problem != "" {
			return Library{}, invalid("paths", fmt.Sprintf("%s: %s", path, pc.Problem))
		}
		roots = append(roots, pc.Path)
		lib.Sources = append(lib.Sources, sourceFromCheck(lib.ID, pc, now))
	}
	err := s.store.Atomic(ctx, func(st Store) error {
		if err := st.CreateLibrary(ctx, lib); err != nil {
			return err
		}
		for _, src := range lib.Sources {
			if err := st.CreateSource(ctx, src, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Library{}, err
	}
	s.publish(ctx, lib)
	for _, src := range lib.Sources {
		s.requestScan(ctx, src, true, false)
	}
	return lib, nil
}

// requestScan enqueues a scan, logging (not failing) when it cannot: the
// daily reconciliation catches up.
func (s *Service) requestScan(ctx context.Context, src Source, full, force bool) string {
	if s.scan == nil {
		return ""
	}
	jobID, err := s.scan(ctx, src, full, force)
	if err != nil {
		s.log.WarnContext(ctx, "scan not enqueued", slog.String("source_id", id.Encode(id.Source, src.ID)), slog.Any("error", err))
	}
	return jobID
}

// RequestScan enqueues a scan of every source of a library (admin) and
// returns the job IDs. force skips the mass-disappearance safeguard.
func (s *Service) RequestScan(ctx context.Context, p identity.Principal, libraryID id.ID, full, force bool) ([]string, error) {
	if !p.IsAdmin() {
		return nil, ErrForbidden
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return nil, err
	}
	lib, err := s.store.GetLibrary(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, src := range lib.Sources {
		if j := s.requestScan(ctx, src, full, force); j != "" {
			ids = append(ids, j)
		}
	}
	return ids, nil
}

// Source returns a source by ID (internal: scan jobs).
func (s *Service) Source(ctx context.Context, sourceID id.ID) (Source, error) {
	all, err := s.store.AllSources(ctx)
	if err != nil {
		return Source{}, err
	}
	for _, src := range all {
		if src.ID == sourceID {
			return src, nil
		}
	}
	return Source{}, ErrNotFound
}

// All returns every library (internal: jobs).
func (s *Service) All(ctx context.Context) ([]Library, error) { return s.store.ListLibraries(ctx) }

// LibraryOf returns a source and its library (internal: jobs).
func (s *Service) LibraryOf(ctx context.Context, sourceID id.ID) (Library, Source, error) {
	src, err := s.Source(ctx, sourceID)
	if err != nil {
		return Library{}, Source{}, err
	}
	l, err := s.store.LibraryForJobs(ctx, src.LibraryID)
	return l, src, err
}

// VisibleIDs lists the libraries p may read: what it is granted, and its own.
func (s *Service) VisibleIDs(ctx context.Context, p identity.Principal) ([]id.ID, error) {
	ls, err := s.List(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]id.ID, 0, len(ls)+1)
	for _, l := range ls {
		out = append(out, l.ID)
	}
	own, err := s.store.PrivateLibrary(ctx, p.AccountID)
	if err == nil {
		out = append(out, own.ID)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if p.Peer != "" {
		return out, nil // what was received is never passed on (ADR 0050)
	}
	fed, err := s.store.FederatedVisible(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	return append(out, fed...), nil
}

// PrivateOf finds an account's own library.
func (s *Service) PrivateOf(ctx context.Context, account id.ID) (Library, Source, bool, error) {
	l, err := s.store.PrivateLibrary(ctx, account)
	if errors.Is(err, ErrNotFound) {
		return Library{}, Source{}, false, nil
	}
	if err != nil {
		return Library{}, Source{}, false, err
	}
	if len(l.Sources) == 0 {
		return l, Source{}, false, nil
	}
	return l, l.Sources[0], true, nil
}

// EnsurePrivate returns an account's own library, created on its first
// upload, and its source at root. The private spaces may have moved (another
// setting, a data directory copied elsewhere): the source follows when its
// folder is gone, and is kept beside a new one while it is there.
func (s *Service) EnsurePrivate(ctx context.Context, account id.ID, root string) (Library, Source, error) {
	l, _, _, err := s.PrivateOf(ctx, account)
	if err != nil {
		return Library{}, Source{}, err
	}
	now := s.clock()
	if l.ID != id.Nil {
		for _, src := range l.Sources {
			if storage.Overlaps(src.Root, root) { // the same, whatever the case on Windows
				return l, src, nil
			}
		}
		for _, src := range l.Sources {
			if _, err := os.Stat(src.Root); !errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err := s.store.MoveSource(ctx, src.ID, root); err != nil {
				return Library{}, Source{}, err
			}
			s.log.InfoContext(ctx, "library: a private space follows its folder", slog.String("library_id", l.ID.String()))
			src.Root = root
			return l, src, nil
		}
		src := Source{ID: id.New(), LibraryID: l.ID, Root: root, State: storage.Online, StateSince: now, LastSeenOnline: &now}
		if err := s.store.CreateSource(ctx, src, now); err != nil {
			return Library{}, Source{}, err
		}
		l.Sources = append(l.Sources, src)
		return l, src, nil
	}
	l = Library{ID: id.New(), Name: "private:" + account.String(), Kind: Private, CreatedAt: now}
	src := Source{ID: id.New(), LibraryID: l.ID, Root: root, State: storage.Online, StateSince: now, LastSeenOnline: &now}
	err = s.store.Atomic(ctx, func(st Store) error {
		if err := st.CreatePrivateLibrary(ctx, l, account); err != nil {
			return err
		}
		return st.CreateSource(ctx, src, now)
	})
	if err != nil {
		return Library{}, Source{}, err
	}
	return l, src, nil
}

// OwnerOf says whose library it is, nil for a shared one (internal: rights of
// jobs and of what acts for an account).
func (s *Service) OwnerOf(ctx context.Context, libraryID id.ID) (*id.ID, error) {
	return s.store.OwnerOf(ctx, libraryID)
}

// IsPrivateSource says whether a source is an account's own folder (internal:
// its emptiness is the truth, not a disk gone).
func (s *Service) IsPrivateSource(ctx context.Context, src Source) bool {
	owner, err := s.store.OwnerOf(ctx, src.LibraryID)
	return err == nil && owner != nil
}

// DeletePrivate removes an account's own library, if it has one.
func (s *Service) DeletePrivate(ctx context.Context, account id.ID) error {
	l, _, ok, err := s.PrivateOf(ctx, account)
	if err != nil || !ok {
		return err
	}
	if _, err := s.store.DeleteLibrary(ctx, l.ID); err != nil {
		return err
	}
	s.CatalogChanged(l.ID)
	return nil
}

// ScanPrivate looks at an account's folder after a new file.
func (s *Service) ScanPrivate(ctx context.Context, src Source) {
	s.requestScan(ctx, src, false, false)
}

// Sources returns every source (internal: periodic reconciliation).
func (s *Service) Sources(ctx context.Context) ([]Source, error) { return s.store.AllSources(ctx) }

// Stats returns present files and bytes per library (admin views).
func (s *Service) Stats(ctx context.Context) (map[id.ID]Stats, error) { return s.store.FileStats(ctx) }

// ItemCounts counts the works per library under an age limit.
func (s *Service) ItemCounts(ctx context.Context, ageLimit int64) (map[id.ID]Counts, error) {
	kept, gen, ok := s.counts.get(ageLimit)
	if ok {
		return kept, nil
	}
	counts, err := s.store.ItemCounts(ctx, ageLimit)
	if err == nil {
		s.counts.put(ageLimit, counts, gen)
	}
	return counts, err
}

func sourceFromCheck(libraryID id.ID, pc PathCheck, now time.Time) Source {
	src := Source{ID: id.New(), LibraryID: libraryID, Root: pc.Path, State: pc.Check.State, StateSince: now,
		Filesystem: describeFS(pc.Check)}
	if pc.Check.State == storage.Online {
		t := now
		src.LastSeenOnline = &t
	}
	return src
}

// describeFS is the source's filesystem as stored: "local (hdd)",
// "network (nfs)". The disk in brackets says what DiskOf reads back.
func describeFS(c storage.Check) string {
	name := c.Filesystem.Name
	if c.Filesystem.Kind == fsinfo.Local {
		name = string(c.Filesystem.Drive)
	}
	if name == "" {
		return c.Filesystem.Kind.String()
	}
	return fmt.Sprintf("%s (%s)", c.Filesystem.Kind, name)
}

// DiskOf tells which disk holds a source, from its stored filesystem:
// "ssd", "hdd", "usb", "network" or "unknown" (ADR 0029).
func DiskOf(filesystem string) string {
	switch {
	case strings.HasPrefix(filesystem, "network"):
		return "network"
	case filesystem == "local (ssd)":
		return "ssd"
	case filesystem == "local (hdd)":
		return "hdd"
	case filesystem == "local (usb)":
		return "usb"
	}
	return "unknown"
}

func checkName(name string) error {
	n := utf8.RuneCountInString(name)
	if n < 1 || n > 80 {
		return invalid("name", "1 to 80 characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return invalid("name", "control characters are not allowed")
		}
	}
	return nil
}

// Rename changes a library's name (admin).
func (s *Service) Rename(ctx context.Context, p identity.Principal, libraryID id.ID, name string) (Library, error) {
	if !p.IsAdmin() {
		return Library{}, ErrForbidden
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return Library{}, err
	}
	name = strings.TrimSpace(name)
	if err := checkName(name); err != nil {
		return Library{}, err
	}
	ok, err := s.store.RenameLibrary(ctx, libraryID, name, s.clock())
	if err != nil {
		return Library{}, err
	}
	if !ok {
		return Library{}, ErrNotFound
	}
	lib, err := s.store.GetLibrary(ctx, libraryID)
	if err == nil {
		s.publish(ctx, lib)
	}
	return lib, err
}

// SetPreviewsEnabled turns the seek bar images of a library on or off (admin).
// Those made stay served; turning on starts on the files already there.
func (s *Service) SetPreviewsEnabled(ctx context.Context, p identity.Principal, libraryID id.ID, enabled bool) (Library, error) {
	if !p.IsAdmin() {
		return Library{}, ErrForbidden
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return Library{}, err
	}
	ok, err := s.store.SetPreviewsEnabled(ctx, libraryID, enabled, s.clock())
	if err != nil {
		return Library{}, err
	}
	if !ok {
		return Library{}, ErrNotFound
	}
	lib, err := s.store.GetLibrary(ctx, libraryID)
	if err != nil {
		return Library{}, err
	}
	if enabled && s.previews != nil {
		sources, err := s.store.AllSources(ctx)
		if err != nil {
			return Library{}, err
		}
		for _, src := range sources {
			if src.LibraryID == libraryID && src.State == storage.Online {
				if err := s.previews(ctx, src); err != nil {
					return Library{}, err
				}
			}
		}
	}
	s.publish(ctx, lib)
	return lib, nil
}

// downloadsFit refuses to open to downloads a library whose folder the server
// may not write to: each of them would stop on it.
func (s *Service) downloadsFit(ctx context.Context, libraryID id.ID) error {
	lib, err := s.store.GetLibrary(ctx, libraryID)
	if err != nil {
		return nil // unknown: told by what follows
	}
	for _, src := range lib.Sources {
		if src.State == storage.Online { // the one downloads are filed in
			if writeCheck(src.Root, fsinfo.Uncertain).Problem != "" {
				return ErrReadOnly
			}
			return nil
		}
	}
	return nil
}

// SetAcceptsDownloads opens or closes a library to downloads (admin).
func (s *Service) SetAcceptsDownloads(ctx context.Context, p identity.Principal, libraryID id.ID, accepts bool) (Library, error) {
	if !p.IsAdmin() {
		return Library{}, ErrForbidden
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return Library{}, err
	}
	if accepts {
		if l, err := s.store.GetLibrary(ctx, libraryID); err == nil && l.Kind == Books {
			return Library{}, invalid("accepts_downloads", "a library of books takes no download")
		}
		if err := s.downloadsFit(ctx, libraryID); err != nil {
			return Library{}, err
		}
	}
	ok, err := s.store.SetAcceptsDownloads(ctx, libraryID, accepts, s.clock())
	if err != nil {
		return Library{}, err
	}
	if !ok {
		return Library{}, ErrNotFound
	}
	lib, err := s.store.GetLibrary(ctx, libraryID)
	if err == nil {
		s.publish(ctx, lib)
	}
	return lib, err
}

// Delete removes a library from ProtoFlix (admin). confirm must equal the
// library's public ID. Files on disk are never touched.
func (s *Service) Delete(ctx context.Context, p identity.Principal, libraryID id.ID, confirm string) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return err
	}
	if confirm != id.Encode(id.Library, libraryID) {
		return ErrConfirm
	}
	ok, err := s.store.DeleteLibrary(ctx, libraryID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	s.log.InfoContext(ctx, "library deleted", slog.String("library_id", confirm), slog.String("by", id.Encode(id.Account, p.AccountID)))
	if s.bus != nil {
		s.bus.Publish("libraries", "deleted", map[string]string{"id": confirm}, events.Audience{Admins: true})
	}
	s.CatalogChanged(libraryID)
	return nil
}

// AddSource adds a folder to a library (admin).
func (s *Service) AddSource(ctx context.Context, p identity.Principal, libraryID id.ID, path string) (Source, error) {
	if !p.IsAdmin() {
		return Source{}, ErrForbidden
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return Source{}, err
	}
	if _, err := s.store.GetLibrary(ctx, libraryID); err != nil {
		return Source{}, err
	}
	pc, err := s.checkRoot(ctx, path, nil)
	if err != nil {
		return Source{}, err
	}
	if pc.Problem != "" {
		return Source{}, invalid("path", pc.Problem)
	}
	now := s.clock()
	src := sourceFromCheck(libraryID, pc, now)
	if err := s.store.CreateSource(ctx, src, now); err != nil {
		return Source{}, err
	}
	s.requestScan(ctx, src, true, false)
	if lib, err := s.store.GetLibrary(ctx, libraryID); err == nil {
		s.publish(ctx, lib)
	}
	return src, nil
}

// RemoveSource removes a folder from a library (admin, confirmed with the
// source's public ID). The last source cannot be removed.
func (s *Service) RemoveSource(ctx context.Context, p identity.Principal, libraryID, sourceID id.ID, confirm string) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	if err := s.closedTo(ctx, p, libraryID); err != nil {
		return err
	}
	if confirm != id.Encode(id.Source, sourceID) {
		return ErrConfirm
	}
	err := s.store.Atomic(ctx, func(st Store) error {
		lib, err := st.GetLibrary(ctx, libraryID)
		if err != nil {
			return err
		}
		if len(lib.Sources) <= 1 {
			return ErrLastSource
		}
		ok, err := st.DeleteSource(ctx, libraryID, sourceID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return err
	}
	if lib, err := s.store.GetLibrary(ctx, libraryID); err == nil {
		s.publish(ctx, lib)
	}
	s.CatalogChanged(libraryID)
	return nil
}

// ---------- source health ----------

// seenEvery limits how often an unchanged online source rewrites its
// last-seen time (one write per source per period on the single writer).
const seenEvery = time.Hour

// ProbeSources checks every source and records state changes. It never
// deletes anything; a source going down only changes its state.
func (s *Service) ProbeSources(ctx context.Context) (changed int, err error) {
	sources, err := s.store.AllSources(ctx)
	if err != nil {
		return 0, err
	}
	libs := map[id.ID]bool{}
	for _, src := range sources {
		if ctx.Err() != nil {
			return changed, ctx.Err()
		}
		c := s.probe(src.Root)
		if c.State == storage.Online && c.Sampled == 0 {
			// An empty root where films were is a disk gone, not a library
			// emptied: its mount point is left behind, empty. Taken for online,
			// it would let a download write under it, on the system's own disk,
			// and every film would fail to play (2026-11-11, the Pixel's USB SSD).
			// An account's own folder is the exception: the server made it in its
			// data folder, no disk is mounted there, so empty means emptied.
			if had, err := s.store.SourceHasFiles(ctx, src.ID); err == nil && had && !s.IsPrivateSource(ctx, src) {
				c.State = storage.Unavailable
				c.Err = errors.New("the folder is empty, where films were: disk unplugged or share not mounted")
			}
		}
		now := s.clock()
		next := src
		next.Filesystem = describeFS(c)
		next.StateDetail = ""
		if c.Err != nil {
			next.StateDetail = trimDetail(c.Err.Error())
		}
		stateChanged := c.State != src.State
		if stateChanged {
			next.State, next.StateSince = c.State, now
		}
		if c.State == storage.Online && (src.LastSeenOnline == nil || now.Sub(*src.LastSeenOnline) >= seenEvery || stateChanged) {
			next.LastSeenOnline = &now
		}
		if !stateChanged && next.LastSeenOnline == src.LastSeenOnline && next.Filesystem == src.Filesystem && next.StateDetail == src.StateDetail {
			continue
		}
		if err := s.store.UpdateSourceState(ctx, next); err != nil {
			return changed, err
		}
		if stateChanged {
			changed++
			libs[src.LibraryID] = true
			lvl := slog.LevelInfo
			if c.State != storage.Online {
				lvl = slog.LevelWarn
			}
			s.log.Log(ctx, lvl, "library source state changed", slog.String("source_id", id.Encode(id.Source, src.ID)),
				slog.String("from", string(src.State)), slog.String("to", string(c.State)))
			if c.State == storage.Online && s.IsPrivateSource(ctx, src) {
				// Back from a state an older server gave an emptied folder: its
				// files must go now, not at the daily reconciliation.
				s.requestScan(ctx, next, false, false)
			}
		}
	}
	for l := range libs {
		if lib, err := s.store.GetLibrary(ctx, l); err == nil {
			s.publish(ctx, lib)
		}
		s.CatalogChanged(l) // what the works of a source can do has changed
	}
	return changed, nil
}

func trimDetail(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

// publish sends the same view as GET /libraries, counts included: clients
// apply it to what they hold. Admin view (with paths) to admins; accounts
// reload the list on their own. All admins get one event, so no age limit
// applies to its count. Without the counts it is not sent: a view with zeros
// would be worse than none, and the next reload corrects a missed one.
func (s *Service) publish(ctx context.Context, l Library) {
	if s.bus == nil {
		return
	}
	ctx = context.WithoutCancel(ctx) // the change is made, whoever asked for it left
	stats, err := s.store.FileStats(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "library event not sent", slog.Any("error", err))
		return
	}
	counts, err := s.store.ItemCounts(ctx, noAgeLimit)
	if err != nil {
		s.log.WarnContext(ctx, "library event not sent", slog.Any("error", err))
		return
	}
	s.bus.Publish("libraries", "updated", AdminView(l, stats[l.ID], counts[l.ID]), events.Audience{Admins: true})
}

// noAgeLimit is catalog.AgeLimitValue of an account without limit.
const noAgeLimit = 99

// IsNotFound reports a missing or invisible library or source.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
