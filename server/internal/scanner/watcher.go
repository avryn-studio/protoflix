package scanner

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"protoflix/server/internal/platform/id"
)

// The watcher notices files added, moved or removed on local disks and asks
// for a scan: it only speeds things up. The scan decides what changed, and
// the daily reconciliation remains the source of truth (flows.md §2). So
// anything it misses is late, never lost: a change made during a running scan,
// a folder past the budget, a network share, where events do not arrive and
// polling would keep the disks of a NAS awake.
//
// Linux only. On Windows a watched folder holds a handle that stops its owner
// renaming it or a folder above; on macOS each watched file costs a descriptor.

// WatchedSource is a source to watch.
type WatchedSource struct {
	ID   id.ID
	Root string
}

// WatcherOptions tunes a Watcher. Sources and Changed are required.
type WatcherOptions struct {
	// Sources lists what to watch now: online, on a local disk.
	Sources func(ctx context.Context) ([]WatchedSource, error)
	// Changed is called when a source should be scanned.
	Changed func(ctx context.Context, source id.ID)
	// Quiet is how long a source stays calm before its scan; MaxWait bounds
	// that wait during a long series of changes.
	Quiet, MaxWait time.Duration
	// Refresh is how often Sources is read again.
	Refresh time.Duration
	// MaxDirs bounds the folders watched: each one costs kernel memory, and
	// the kernel's limit is per user.
	MaxDirs int
	Logger  *slog.Logger
}

// Watcher watches sources; see Run.
type Watcher struct {
	o       WatcherOptions
	log     *slog.Logger
	fw      *fsnotify.Watcher
	dirs    map[string]id.ID     // folder → source
	roots   map[id.ID]string     // watched sources
	refused map[id.ID]bool       // past the budget: left to the daily scan
	dirty   map[id.ID]*dirtySpan // changes waiting for calm
}

type dirtySpan struct{ first, last time.Time }

// NewWatcher fills the defaults.
func NewWatcher(o WatcherOptions) *Watcher {
	if o.Quiet <= 0 {
		o.Quiet = 20 * time.Second
	}
	if o.MaxWait <= 0 {
		o.MaxWait = 2 * time.Minute
	}
	if o.Refresh <= 0 {
		o.Refresh = time.Minute
	}
	if o.MaxDirs <= 0 {
		o.MaxDirs = 20000
	}
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Watcher{o: o, log: log, dirs: map[string]id.ID{}, roots: map[id.ID]string{},
		refused: map[id.ID]bool{}, dirty: map[id.ID]*dirtySpan{}}
}

// Run watches until ctx ends. A system without watches costs only the speed:
// it logs and waits, and scans stay daily.
func (w *Watcher) Run(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		w.log.InfoContext(ctx, "file watching is for Linux: new files appear at the daily scan or a manual one")
		<-ctx.Done()
		return nil
	}
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		w.log.WarnContext(ctx, "file watching unavailable: new files appear at the daily scan or a manual one", slog.Any("error", err))
		<-ctx.Done()
		return nil
	}
	defer fw.Close()
	w.fw = fw
	w.refresh(ctx)
	refresh := time.NewTicker(w.o.Refresh)
	defer refresh.Stop()
	tick := time.NewTicker(max(w.o.Quiet/4, 10*time.Millisecond))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-fw.Events:
			if !ok {
				return nil
			}
			w.handle(ev)
		case err, ok := <-fw.Errors:
			if !ok {
				return nil
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				w.restart() // events were lost, new folders among them
				w.refresh(ctx)
				continue
			}
			w.log.WarnContext(ctx, "file watching", slog.Any("error", err))
		case <-refresh.C:
			w.refresh(ctx)
		case <-tick.C:
			w.fire(ctx, time.Now())
		}
	}
}

// refresh follows the sources. A source newly watched is scanned: it may have
// changed while the server was stopped or the disk away.
func (w *Watcher) refresh(ctx context.Context) {
	list, err := w.o.Sources(ctx)
	if err != nil {
		if ctx.Err() == nil {
			w.log.WarnContext(ctx, "file watching: reading the sources", slog.Any("error", err))
		}
		return
	}
	wanted := make(map[id.ID]bool, len(list))
	for _, s := range list {
		wanted[s.ID] = true
		if w.refused[s.ID] {
			continue
		}
		if cur, on := w.dirs[s.Root]; on && cur == s.ID {
			continue
		}
		w.roots[s.ID] = s.Root
		if err := w.addTree(s.ID, s.Root); err != nil {
			w.refuse(s.ID, err)
			continue
		}
		w.mark(s.ID)
	}
	for src := range w.roots {
		if !wanted[src] {
			w.forget(src)
			delete(w.dirty, src)
		}
	}
	for src := range w.refused {
		if !wanted[src] {
			delete(w.refused, src) // a later return gets a new chance
		}
	}
}

var errTooManyDirs = errors.New("too many folders to watch")

// addTree watches a folder and those under it, skipping what the scanner
// skips. Links are not followed. An unreadable folder is passed over, like in
// a scan; a limit reached stops everything.
func (w *Watcher) addTree(src id.ID, root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if p != root && ignoredDir(d.Name()) {
			return fs.SkipDir
		}
		if _, known := w.dirs[p]; known {
			return nil
		}
		if len(w.dirs) >= w.o.MaxDirs {
			return errTooManyDirs
		}
		if err := w.fw.Add(p); err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
				return fs.SkipDir
			}
			return err // ENOSPC: the kernel's limit
		}
		w.dirs[p] = src
		return nil
	})
}

func ignoredDir(name string) bool {
	return strings.HasPrefix(name, ".") || skipDirs[strings.ToLower(name)]
}

// refuse gives up on a source: half a tree would look reliable and is not.
func (w *Watcher) refuse(src id.ID, err error) {
	w.log.Warn("this source is not watched: new files appear at the daily scan or a manual one",
		slog.String("root", w.roots[src]), slog.Any("error", err))
	w.forget(src)
	w.refused[src] = true
}

func (w *Watcher) forget(src id.ID) {
	for p, s := range w.dirs {
		if s == src {
			_ = w.fw.Remove(p)
			delete(w.dirs, p)
		}
	}
	delete(w.roots, src)
}

func (w *Watcher) restart() {
	for src := range w.roots {
		w.forget(src)
	}
}

func (w *Watcher) mark(src id.ID) {
	now := time.Now()
	if d := w.dirty[src]; d != nil {
		d.last = now
		return
	}
	w.dirty[src] = &dirtySpan{first: now, last: now}
}

// handle reads one event. Writes are ignored: a copy sends them by the
// thousand, and its creation already asked for the scan, which comes back
// by itself as long as the file is still being written.
func (w *Watcher) handle(ev fsnotify.Event) {
	if !ev.Has(fsnotify.Create) && !ev.Has(fsnotify.Remove) && !ev.Has(fsnotify.Rename) {
		return
	}
	name := filepath.Base(ev.Name)
	if src, isDir := w.dirs[ev.Name]; isDir && !ev.Has(fsnotify.Create) {
		// A watched folder went away, with all it held.
		prefix := ev.Name + string(filepath.Separator)
		for p := range w.dirs {
			if p == ev.Name || strings.HasPrefix(p, prefix) {
				_ = w.fw.Remove(p)
				delete(w.dirs, p)
			}
		}
		if _, alive := w.roots[src]; alive {
			w.mark(src)
		}
		return
	}
	src, known := w.dirs[filepath.Dir(ev.Name)]
	if !known {
		return
	}
	if ev.Has(fsnotify.Create) {
		st, err := os.Lstat(ev.Name)
		if err == nil && st.IsDir() {
			if ignoredDir(name) {
				return
			}
			if err := w.addTree(src, ev.Name); err != nil {
				w.refuse(src, err)
				return
			}
			w.mark(src)
			return
		}
	}
	if Indexable(name) {
		w.mark(src)
	}
}

// fire asks for the scans whose changes have calmed down.
func (w *Watcher) fire(ctx context.Context, now time.Time) {
	for src, d := range w.dirty {
		if now.Sub(d.last) >= w.o.Quiet || now.Sub(d.first) >= w.o.MaxWait {
			delete(w.dirty, src)
			w.o.Changed(ctx, src)
		}
	}
}
