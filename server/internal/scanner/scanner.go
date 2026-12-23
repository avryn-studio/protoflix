// Package scanner discovers media files in library sources and reconciles
// them with what is recorded (docs/architecture/flows.md §2 and §3).
//
// Guarantees (PRODUCT.md, "the library is sacred"):
//   - a source that is not online is not scanned: nothing changes;
//   - a root that suddenly lists nothing, or a scan where most files
//     vanish at once, is aborted (unmounted share?) unless forced;
//   - a file being copied (recent mtime) is "settling" and re-checked;
//   - a renamed or moved file keeps its identity (same size and quick
//     fingerprint, unique match only);
//   - a missing file is deleted only after DeleteAfterScans full scans and
//     DeleteAfter of absence.
//
// Analysis (ffprobe) and identification come next (lot 2c).
package scanner

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Run is the record of one scan.
type Run struct {
	ID          id.ID
	SourceID    id.ID
	Full        bool
	State       string // running, completed, aborted
	AbortReason string
	Counters    Counters
	Errors      int
	StartedAt   time.Time
	FinishedAt  *time.Time
}

// Store persists files and scan runs.
type Store interface {
	LiveFiles(ctx context.Context, sourceID id.ID) ([]Known, error)
	// Apply writes ops in one transaction.
	Apply(ctx context.Context, sourceID id.ID, ops []Op, now time.Time) error
	StartRun(ctx context.Context, r Run) error
	FinishRun(ctx context.Context, r Run) error
	SetFullScan(ctx context.Context, sourceID id.ID, at time.Time) error
}

// SourceInfo is what the scanner needs about a source.
type SourceInfo struct {
	ID   id.ID
	Root string
	// Keep says which file names are indexed; nil: Indexable.
	Keep func(name string) bool
}

// Scanner scans sources.
type Scanner struct {
	store Store
	rules Rules
	log   *slog.Logger
	now   func() time.Time
	probe func(string) storage.Check
	admit Admit
	// BatchSize bounds each write transaction (the writer is shared).
	BatchSize int
}

// Options configures a Scanner.
type Options struct {
	Rules  *Rules
	Logger *slog.Logger
	Now    func() time.Time
	Probe  func(string) storage.Check // tests; default storage.Probe
	// Admit, when set, chooses among the files seen those the scan may index (an account's quota).
	Admit Admit
}

// Admit returns the files of seen the scan may index; the others are left as if absent, on the disk,
// and are asked again at the next scan. known is what the source already indexes.
type Admit func(ctx context.Context, src SourceInfo, known []Known, seen []Seen) ([]Seen, error)

// New returns a scanner.
func New(store Store, o Options) *Scanner {
	r := DefaultRules
	if o.Rules != nil {
		r = *o.Rules
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Probe == nil {
		o.Probe = storage.Probe
	}
	return &Scanner{store: store, rules: r, log: o.Logger, now: o.Now, probe: o.Probe, admit: o.Admit, BatchSize: 300}
}

// ErrSourceOffline means the source is not online: nothing was scanned.
var ErrSourceOffline = errors.New("scanner: source is not online; nothing scanned")

// Scan scans one source. progress, if set, receives the number of files
// examined so far. The returned run tells what happened; an aborted run
// changed nothing.
func (s *Scanner) Scan(ctx context.Context, src SourceInfo, full, force bool, progress func(seen int)) (Run, error) {
	now := s.now().UTC().Truncate(time.Millisecond)
	run := Run{ID: id.New(), SourceID: src.ID, Full: full, State: "running", StartedAt: now}
	if c := s.probe(src.Root); c.State != storage.Online {
		return run, fmt.Errorf("%w (%s)", ErrSourceOffline, c.State)
	}
	if err := s.store.StartRun(ctx, run); err != nil {
		return run, err
	}
	finish := func(state, reason string) (Run, error) {
		t := s.now().UTC().Truncate(time.Millisecond)
		run.State, run.AbortReason, run.FinishedAt = state, reason, &t
		return run, s.store.FinishRun(context.WithoutCancel(ctx), run)
	}

	root, err := storage.OpenRoot(src.Root)
	if err != nil {
		run.Errors++
		return finish("aborted", "root_unreadable")
	}
	defer root.Close()

	seen, unread, err := walk(ctx, root, src.Keep, progress)
	run.Errors += len(unread)
	if err != nil {
		if ctx.Err() != nil {
			r, _ := finish("aborted", "cancelled")
			return r, ctx.Err()
		}
		return finish("aborted", "walk_failed")
	}
	known, err := s.store.LiveFiles(ctx, src.ID)
	if err != nil {
		return run, err
	}
	if s.admit != nil {
		if seen, err = s.admit(ctx, src, known, seen); err != nil {
			return run, err
		}
	}

	known = outside(known, unread)
	fp := func(rel string, size int64) ([]byte, error) { return fingerprint(root, rel, size) }
	ops, counters, abort := Plan(known, seen, s.now().UTC(), full, force, s.rules, fp)
	run.Counters = counters
	if abort != "" {
		s.log.WarnContext(ctx, "scan aborted to protect the library", slog.String("source_id", id.Encode(id.Source, src.ID)),
			slog.String("reason", abort), slog.Int("seen", counters.Seen), slog.Int("vanished", counters.Missing))
		return finish("aborted", abort)
	}
	for i := 0; i < len(ops); i += s.BatchSize {
		end := min(i+s.BatchSize, len(ops))
		if err := s.store.Apply(ctx, src.ID, ops[i:end], s.now().UTC().Truncate(time.Millisecond)); err != nil {
			run.Errors++
			r, _ := finish("aborted", "write_failed")
			return r, err
		}
	}
	if full {
		if err := s.store.SetFullScan(ctx, src.ID, now); err != nil {
			return run, err
		}
	}
	return finish("completed", "")
}

// ---------- walking ----------

// skipDirs are housekeeping folders of NAS and operating systems.
var skipDirs = map[string]bool{
	"@eadir": true, "#recycle": true, "#snapshot": true, "$recycle.bin": true, "system volume information": true,
	"lost+found": true, ".trash": true, ".trashes": true, ".snapshot": true, "@recycle": true,
}

// mediaExt are the files indexed today (video and audio). Subtitles,
// images and NFO files are attached to media in lot 2c.
var mediaExt = map[string]bool{
	".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".wmv": true, ".ts": true, ".m2ts": true,
	".mts": true, ".webm": true, ".mpg": true, ".mpeg": true, ".flv": true, ".ogv": true, ".3gp": true,
	".mp3": true, ".flac": true, ".m4a": true, ".aac": true, ".ogg": true, ".opus": true, ".wav": true, ".wma": true,
	".alac": true, ".aiff": true, ".aif": true, ".m4b": true, ".oga": true, ".ape": true, ".wv": true, ".mka": true,
	".dsf": true, ".dff": true, ".mpc": true, ".tta": true,
	// Formats our FFmpeg reads since 2026-11-30 (engine/ffmpeg/components.sh,
	// « Plus de formats lus »): older films and TV recordings...
	".rm": true, ".rmvb": true, ".vob": true, ".asf": true, ".divx": true, ".dv": true, ".m2t": true, ".trp": true,
	".wtv": true, ".dvr-ms": true, ".ty": true, ".nuv": true, ".pva": true, ".nsv": true, ".ivr": true,
	".bik": true, ".smk": true,
	// ...and audio: lossless, MiniDisc, DSD, bare film soundtracks.
	".tak": true, ".shn": true, ".oma": true, ".aea": true, ".wsd": true, ".vqf": true, ".spx": true,
	".mp2": true, ".ac3": true, ".eac3": true, ".dts": true, ".thd": true, ".amr": true, ".au": true,
	".caf": true, ".w64": true,
}

// tempSuffix marks files still being written by common tools.
var tempSuffix = []string{".part", ".partial", ".!qb", ".!ut", ".crdownload", ".download", ".tmp", ".temp"}

// Indexable reports whether a file name is a media file the scanner keeps.
func Indexable(name string) bool { return whole(name) && mediaExt[path.Ext(strings.ToLower(name))] }

// bookExt are the books, indexed in libraries of books and private spaces only: a PDF
// beside a film is a leaflet, not a title (ADR 0073).
var bookExt = map[string]bool{".epub": true, ".pdf": true}

// IndexableBook reports whether a file name is a book.
func IndexableBook(name string) bool { return whole(name) && bookExt[path.Ext(strings.ToLower(name))] }

// IndexableAny reports whether some kind of library keeps a file name.
func IndexableAny(name string) bool { return Indexable(name) || IndexableBook(name) }

// whole: neither hidden nor still being written.
func whole(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, ".") {
		return false
	}
	for _, t := range tempSuffix {
		if strings.HasSuffix(lower, t) {
			return false
		}
	}
	return true
}

// walk lists the media files. unread are the folders and files that did not
// answer: nothing is known of them, nor of what is below.
func walk(ctx context.Context, root *storage.Root, keep func(string) bool, progress func(int)) (seen []Seen, unread []string, err error) {
	if keep == nil {
		keep = Indexable
	}
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if p == "." {
				return err // the root itself: abort
			}
			unread = append(unread, p) // unreadable folder or link leaving the source: skip it
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if p != "." && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return fs.SkipDir
			}
			return nil
		}
		if !keep(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			unread = append(unread, p)
			return nil
		}
		if !info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0 {
			return nil
		}
		seen = append(seen, Seen{RelPath: p, Size: info.Size(), MTime: info.ModTime().UTC().Truncate(time.Millisecond)})
		if progress != nil && len(seen)%500 == 0 {
			progress(len(seen))
		}
		return nil
	})
	return seen, unread, err
}

// outside leaves out of known what lies at or below a path that did not answer:
// not seen there does not mean gone, so the scan changes nothing of it.
func outside(known []Known, unread []string) []Known {
	if len(unread) == 0 {
		return known
	}
	closed := make(map[string]bool, len(unread))
	for _, p := range unread {
		closed[p] = true
	}
	kept := make([]Known, 0, len(known))
	for _, k := range known {
		in := closed[k.RelPath]
		for dir := path.Dir(k.RelPath); !in && dir != "."; dir = path.Dir(dir) {
			in = closed[dir]
		}
		if !in {
			kept = append(kept, k)
		}
	}
	return kept
}

// fingerprintChunk is read at each end of a file.
const fingerprintChunk = 64 << 10

// fingerprint hashes the size and the first and last 64 KiB: cheap on a
// NAS (128 KiB per new file), strong enough to recognise a moved file when
// combined with an exact size and a unique match.
func fingerprint(root *storage.Root, rel string, size int64) ([]byte, error) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	var sz [8]byte
	binary.BigEndian.PutUint64(sz[:], uint64(size))
	h.Write(sz[:])
	buf := make([]byte, fingerprintChunk)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	h.Write(buf[:n])
	if size > 2*fingerprintChunk {
		if _, err := f.Seek(-fingerprintChunk, io.SeekEnd); err != nil {
			return nil, err
		}
		n, err = io.ReadFull(f, buf)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		h.Write(buf[:n])
	}
	return h.Sum(nil), nil
}
