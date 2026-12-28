package scanner

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/id"
)

// Windows follows a folder and all it holds from its root alone, so nothing
// below the root is held open: its owner renames, moves and deletes there as
// if nobody watched. fsnotify knows how but keeps it for its own tests, hence
// these few calls. Only the folders above the root cannot be renamed while it
// is watched.

// tree is one watched source. Two readers share the work, because Windows does
// not say whether a name that went away was a file or a folder.
type tree struct {
	src     id.ID
	root    string
	path    string // the root as Windows names it: changes when it is moved
	readers []*reader
}

// reader listens to one kind of change. The kernel writes in ov and buf while
// a read is pending: they live and die with it, on the heap.
type reader struct {
	tree   *tree
	dirs   bool
	handle windows.Handle
	stop   windows.Handle // event: leave
	quit   chan struct{}  // the same, for a send that nobody takes
	done   chan struct{}
	ov     windows.Overlapped
	buf    [16 << 10]uint32 // 64 KiB, aligned as asked
}

// treeEvent says a source changed, or with err that it can no longer be read.
type treeEvent struct {
	tree *tree
	err  error
}

func (w *Watcher) runRoots(ctx context.Context) error {
	events := make(chan treeEvent, 16)
	trees := map[id.ID]*tree{}
	defer func() {
		for _, t := range trees {
			t.close()
		}
	}()
	failed := map[id.ID]bool{} // told once, tried again at each refresh
	w.refreshTrees(ctx, trees, failed, events)
	refresh := time.NewTicker(w.o.Refresh)
	defer refresh.Stop()
	tick := time.NewTicker(max(w.o.Quiet/4, 10*time.Millisecond))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-events:
			t := ev.tree
			if trees[t.src] != t {
				continue // closed since
			}
			if ev.err == nil {
				w.mark(t.src)
				continue
			}
			// Deleted, or its disk is gone: refresh looks for its return.
			w.log.InfoContext(ctx, "file watching: a folder went away", slog.String("root", t.root), slog.Any("error", ev.err))
			t.close()
			delete(trees, t.src)
			delete(w.dirty, t.src)
		case <-refresh.C:
			w.refreshTrees(ctx, trees, failed, events)
		case <-tick.C:
			w.fire(ctx, time.Now())
		}
	}
}

// refreshTrees is refresh for whole trees.
func (w *Watcher) refreshTrees(ctx context.Context, trees map[id.ID]*tree, failed map[id.ID]bool, events chan<- treeEvent) {
	list, err := w.o.Sources(ctx)
	if err != nil {
		if ctx.Err() == nil {
			w.log.WarnContext(ctx, "file watching: reading the sources", slog.Any("error", err))
		}
		return
	}
	wanted := make(map[id.ID]string, len(list))
	for _, s := range list {
		wanted[s.ID] = s.Root
	}
	for src, t := range trees {
		if root, ok := wanted[src]; !ok || root != t.root || t.moved() {
			t.close()
			delete(trees, src)
			delete(w.dirty, src)
		}
	}
	for src := range failed {
		if _, ok := wanted[src]; !ok {
			delete(failed, src)
		}
	}
	for src, root := range wanted {
		if trees[src] != nil {
			continue
		}
		t, err := openTree(src, root, events)
		if err != nil {
			if !failed[src] {
				w.log.WarnContext(ctx, "this source is not watched: new files appear at the daily scan or a manual one",
					slog.String("root", root), slog.Any("error", err))
			}
			failed[src] = true
			continue
		}
		delete(failed, src)
		trees[src] = t
		w.mark(src)
	}
}

func openTree(src id.ID, root string, events chan<- treeEvent) (*tree, error) {
	t := &tree{src: src, root: root}
	for _, dirs := range []bool{false, true} {
		r, err := openReader(t, dirs)
		if err != nil {
			t.close()
			return nil, err
		}
		t.readers = append(t.readers, r)
		go r.run(events)
	}
	t.path = finalPath(t.readers[0].handle)
	return t, nil
}

func openReader(t *tree, dirs bool) (*reader, error) {
	name, err := windows.UTF16PtrFromString(t.root)
	if err != nil {
		return nil, err
	}
	r := &reader{tree: t, dirs: dirs, quit: make(chan struct{}), done: make(chan struct{})}
	// Shared for deletion too: the root itself can be renamed or removed.
	r.handle, err = windows.CreateFile(name, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	if r.stop, err = windows.CreateEvent(nil, 1, 0, nil); err == nil {
		if r.ov.HEvent, err = windows.CreateEvent(nil, 1, 0, nil); err == nil {
			// The first read is asked here: a disk that cannot be watched says so now.
			if err = r.ask(); err == nil {
				return r, nil
			}
		}
	}
	r.release()
	return nil, err
}

func (r *reader) ask() error {
	mask := uint32(windows.FILE_NOTIFY_CHANGE_FILE_NAME)
	if r.dirs {
		mask = windows.FILE_NOTIFY_CHANGE_DIR_NAME
	}
	return windows.ReadDirectoryChanges(r.handle, (*byte)(unsafe.Pointer(&r.buf)), uint32(unsafe.Sizeof(r.buf)), true, mask, nil, &r.ov, 0)
}

func (r *reader) run(events chan<- treeEvent) {
	defer close(r.done)
	for {
		// The stop comes first: Windows reports the lowest that is signalled.
		got, err := windows.WaitForMultipleObjects([]windows.Handle{r.stop, r.ov.HEvent}, false, windows.INFINITE)
		if err != nil || got == windows.WAIT_OBJECT_0 {
			_ = windows.CancelIoEx(r.handle, &r.ov)
			var n uint32
			_ = windows.GetOverlappedResult(r.handle, &r.ov, &n, true) // the kernel is done with buf
			if err != nil {
				r.send(events, err)
			}
			return
		}
		var n uint32
		err = windows.GetOverlappedResult(r.handle, &r.ov, &n, false)
		// ERROR_NOTIFY_ENUM_DIR, or nothing written: too many changes for the
		// buffer. Which ones is lost, the scan finds them.
		lost := err == windows.ERROR_NOTIFY_ENUM_DIR || err == nil && n == 0
		if err != nil && !lost {
			r.send(events, err)
			return
		}
		if (lost || r.matters(n)) && !r.send(events, nil) {
			return
		}
		if err := r.ask(); err != nil {
			r.send(events, err)
			return
		}
	}
}

func (r *reader) send(events chan<- treeEvent, err error) bool {
	select {
	case events <- treeEvent{r.tree, err}:
		return true
	case <-r.quit:
		return false
	}
}

// matters reads the names received, relative to the root.
func (r *reader) matters(n uint32) bool {
	const header = 12 // next entry, action, length of the name in bytes
	words := r.buf[:]
	for at := uint32(0); at+header <= n; {
		next, size := words[at/4], words[at/4+2]
		if size > n-at-header {
			return true // unreadable: let the scan look
		}
		name := unsafe.Slice((*uint16)(unsafe.Pointer(&words[at/4+3])), size/2)
		if watchedChange(windows.UTF16ToString(name), r.dirs) {
			return true
		}
		if next == 0 {
			return false
		}
		at += next
	}
	return false
}

// watchedChange tells whether a name added, renamed or removed concerns the
// catalogue: the same rules as a scan.
func watchedChange(rel string, dir bool) bool {
	parts := strings.Split(rel, `\`)
	last := len(parts) - 1
	for _, p := range parts[:last] {
		if ignoredDir(p) {
			return false
		}
	}
	if dir {
		return !ignoredDir(parts[last])
	}
	return Indexable(parts[last])
}

func (r *reader) release() {
	for _, h := range []windows.Handle{r.handle, r.stop, r.ov.HEvent} {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
}

// close ends the watch and gives the folder back before returning.
func (t *tree) close() {
	for _, r := range t.readers {
		close(r.quit)
		_ = windows.SetEvent(r.stop)
		<-r.done
		r.release()
	}
	t.readers = nil
}

// moved: a folder renamed keeps its watch, under a name that is no longer the
// source's.
func (t *tree) moved() bool { return finalPath(t.readers[0].handle) != t.path }

// finalPath is the full name of an open folder, "" when Windows cannot tell.
func finalPath(h windows.Handle) string {
	buf := make([]uint16, 32<<10)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || int(n) > len(buf) {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
