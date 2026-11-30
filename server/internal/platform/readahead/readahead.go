// Package readahead reads ahead of playback on slow disks (ADR 0029, stage 1).
//
// A spinning disk, a USB disk or a network share reads fast in long runs and
// badly in small ones: two films, an analysis and a conversion at once, and
// its head spends its time jumping from one file to the other. Here, one
// worker per disk reads in large blocks in front of each reader (a player
// fetching ranges, or FFmpeg reading its descriptor), one block at a time, at
// a low disk priority. The bytes land in the system's file cache, where the
// real reads find them. Nothing is copied or kept apart: it is the same file,
// already read.
//
// A nil *Manager is valid and does nothing.
package readahead

import (
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/fsinfo"
)

// Defaults: a block is one long read; the budget bounds what all the reads
// in progress may hold in front of their reader together.
const (
	DefaultChunk  = 16 << 20
	DefaultBudget = 256 << 20
	DefaultIdle   = 2 * time.Minute

	tick      = 500 * time.Millisecond
	slowRate  = 4 << 20 // bytes per second: a block read slower, the disk does not keep up
	pause     = 2 * time.Second
	slowTTL   = 10 * time.Minute
	wakeEvery = 30 * time.Second
	wakeHead  = 1 << 20
)

// Options configure a Manager.
type Options struct {
	Chunk  int64         // bytes per read; default DefaultChunk
	Budget int64         // bytes ahead of all readers together; default DefaultBudget
	Idle   time.Duration // a tracked reader without reads for this long is dropped; default DefaultIdle
	// Slow tells whether the disk under root gains from reading ahead.
	// Default: a spinning or USB disk, or a network share (fsinfo).
	Slow   func(root string) bool
	Logger *slog.Logger
}

// Manager runs the read-ahead of every slow disk.
type Manager struct {
	o Options

	mu      sync.Mutex
	disks   map[uint64]*disk
	tracked map[string]*follower
	slow    map[string]slowEntry
	woken   map[string]time.Time
	active  int // followers in progress, all disks

	bytes atomic.Int64 // read ahead since start
}

type slowEntry struct {
	slow bool
	at   time.Time
}

// New returns a Manager.
func New(o Options) *Manager {
	if o.Chunk <= 0 {
		o.Chunk = DefaultChunk
	}
	if o.Budget <= 0 {
		o.Budget = DefaultBudget
	}
	if o.Budget < 2*o.Chunk {
		o.Budget = 2 * o.Chunk
	}
	if o.Idle <= 0 {
		o.Idle = DefaultIdle
	}
	if o.Slow == nil {
		o.Slow = slowDisk
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	return &Manager{o: o, disks: map[uint64]*disk{}, tracked: map[string]*follower{}, slow: map[string]slowEntry{},
		woken: map[string]time.Time{}}
}

func slowDisk(root string) bool {
	info, err := fsinfo.Detect(root)
	return err == nil && (info.Kind == fsinfo.Network || info.Drive.Slow())
}

// Slow tells, from a cache of a few minutes, whether root is on a slow disk.
func (m *Manager) Slow(root string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	e, ok := m.slow[root]
	m.mu.Unlock()
	if ok && time.Since(e.at) < slowTTL {
		return e.slow
	}
	s := m.o.Slow(root)
	m.mu.Lock()
	if len(m.slow) > 1000 {
		clear(m.slow)
	}
	m.slow[root] = slowEntry{s, time.Now()}
	m.mu.Unlock()
	return s
}

// ReadAhead is how many bytes were read ahead since the server started.
func (m *Manager) ReadAhead() int64 {
	if m == nil {
		return 0
	}
	return m.bytes.Load()
}

// follower is one reader being read ahead of. Only its disk's worker touches
// from and done.
type follower struct {
	f    *os.File // a descriptor of its own: a duplicate, same file
	size int64
	pos  func() int64 // where the reader is; negative when unknown

	from, done int64 // read ahead from from to done, since the last jump

	at      atomic.Int64 // tracked: where the last read ended
	seen    atomic.Int64 // tracked: when, in Unix nanoseconds; 0 for a follow
	stopped atomic.Bool
	key     string
	read    int64
}

// Follow reads ahead of whoever reads f through its shared position: FFmpeg,
// given a descriptor of the same open file (ADR 0028). The duplicate kept here
// moves with it. stop ends it, and must be called; f stays the caller's.
func (m *Manager) Follow(root string, f *os.File) (stop func()) {
	if m == nil || !m.Slow(root) {
		return func() {}
	}
	d, err := dup(f)
	if err != nil {
		return func() {}
	}
	fl := &follower{f: d, pos: func() int64 {
		p, err := d.Seek(0, io.SeekCurrent)
		if err != nil {
			return -1
		}
		return p
	}}
	if !m.add(fl, d) {
		return func() {}
	}
	return func() { fl.stopped.Store(true) }
}

// Track reads ahead of a player fetching ranges of one file, under key (a
// playback session): every request opens the file again, and each read
// through the returned reader says where the player is. The read-ahead ends
// a while after the last read.
func (m *Manager) Track(key, root string, f *os.File) io.ReadSeeker {
	if m == nil || !m.Slow(root) {
		return f
	}
	m.mu.Lock()
	fl := m.tracked[key]
	if fl != nil && fl.stopped.Load() {
		fl = nil
	}
	m.mu.Unlock()
	if fl == nil {
		d, err := dup(f)
		if err != nil {
			return f
		}
		nf := &follower{f: d, key: key}
		nf.pos = func() int64 { return nf.at.Load() }
		nf.at.Store(-1)
		nf.seen.Store(time.Now().UnixNano())
		// Two requests of one session at once: one follower.
		m.mu.Lock()
		if old := m.tracked[key]; old != nil && !old.stopped.Load() {
			fl = old
		} else {
			m.tracked[key] = nf
		}
		m.mu.Unlock()
		if fl != nil {
			_ = d.Close()
		} else if fl = nf; !m.add(nf, d) {
			m.mu.Lock()
			if m.tracked[key] == nf {
				delete(m.tracked, key)
			}
			m.mu.Unlock()
			return f
		}
	}
	return &tracked{f: f, fl: fl}
}

// add starts reading ahead for fl on its disk; false when it cannot.
func (m *Manager) add(fl *follower, f *os.File) bool {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		_ = f.Close()
		return false
	}
	fl.size = st.Size()
	dev := device(st)
	m.mu.Lock()
	d := m.disks[dev]
	if d == nil {
		d = &disk{m: m, dev: dev, kick: make(chan struct{}, 1)}
		m.disks[dev] = d
		go d.run()
	}
	d.followers = append(d.followers, fl)
	m.active++
	m.mu.Unlock()
	d.wake()
	return true
}

// window is how far ahead of its reader each follower reads: the budget
// shared out, never less than two blocks.
func (m *Manager) window() int64 {
	m.mu.Lock()
	n := int64(max(m.active, 1))
	m.mu.Unlock()
	return max(m.o.Budget/n, 2*m.o.Chunk)
}

// tracked reports the position of each read to its follower.
type tracked struct {
	f   *os.File
	fl  *follower
	off int64
}

func (t *tracked) Read(p []byte) (int, error) {
	n, err := t.f.Read(p)
	t.off += int64(n)
	t.fl.at.Store(t.off)
	t.fl.seen.Store(time.Now().UnixNano())
	return n, err
}

func (t *tracked) Seek(offset int64, whence int) (int64, error) {
	off, err := t.f.Seek(offset, whence)
	if err == nil {
		t.off = off
	}
	return off, err
}

// disk reads ahead for every follower on one device, one block at a time.
type disk struct {
	m         *Manager
	dev       uint64
	followers []*follower // under m.mu
	next      int         // round robin, worker only
	kick      chan struct{}
}

func (d *disk) wake() {
	select {
	case d.kick <- struct{}{}:
	default:
	}
}

func (d *disk) run() {
	lowerPriority()
	buf := make([]byte, d.m.o.Chunk)
	timer := time.NewTimer(tick)
	defer timer.Stop()
	for {
		fl, at, ok := d.pick()
		if !ok {
			return
		}
		if fl == nil {
			timer.Reset(tick)
			select {
			case <-d.kick:
			case <-timer.C:
			}
			continue
		}
		n := min(int64(len(buf)), fl.size-at)
		start := time.Now()
		got, err := fl.f.ReadAt(buf[:n], at)
		took := time.Since(start)
		if got > 0 && fl.done == at {
			fl.done += int64(got)
			fl.read += int64(got)
			d.m.bytes.Add(int64(got))
		}
		if err != nil && err != io.EOF {
			fl.stopped.Store(true)
		}
		if n > 0 && took > time.Duration(n)*time.Second/slowRate {
			// Under 4 MB/s: the disk is busy or failing; the real reads come first.
			time.Sleep(pause)
		}
	}
}

// pick drops what has ended and chooses, in turn, a follower whose reader is
// nearer than a window: nil when none needs a block now, ok false when the
// disk has no follower left (the worker ends).
func (d *disk) pick() (*follower, int64, bool) {
	m := d.m
	now := time.Now().UnixNano()
	m.mu.Lock()
	keep := d.followers[:0]
	for _, fl := range d.followers {
		if s := fl.seen.Load(); s != 0 && time.Duration(now-s) > m.o.Idle {
			fl.stopped.Store(true)
		}
		if fl.stopped.Load() {
			_ = fl.f.Close()
			m.active--
			if fl.key != "" && m.tracked[fl.key] == fl {
				delete(m.tracked, fl.key)
			}
			m.o.Logger.Debug("read-ahead ended", slog.Uint64("device", d.dev), slog.Int64("bytes", fl.read))
			continue
		}
		keep = append(keep, fl)
	}
	clear(d.followers[len(keep):])
	d.followers = keep
	if len(keep) == 0 {
		delete(m.disks, d.dev)
		m.mu.Unlock()
		return nil, 0, false
	}
	list := append([]*follower(nil), keep...)
	m.mu.Unlock()

	window := m.window()
	for i := range list {
		fl := list[(d.next+i)%len(list)]
		p := fl.pos()
		if p < 0 {
			continue
		}
		if p < fl.from || p > fl.done {
			// A jump, or the reader went past: start again where it is.
			p -= p % (64 << 10)
			fl.from, fl.done = p, p
		}
		if fl.done < fl.size && fl.done < p+window {
			d.next = (d.next + i + 1) % len(list)
			return fl, fl.done, true
		}
	}
	return nil, 0, true
}

// Wake reads a little of a file on a slow disk, in the background: someone
// opened its page, and the disk wakes up while they read the summary instead
// of after they press Play. At most once per root every half minute.
func (m *Manager) Wake(root, rel string) {
	if m == nil || !fs.ValidPath(rel) || rel == "." || !m.Slow(root) {
		return
	}
	now := time.Now()
	m.mu.Lock()
	if now.Sub(m.woken[root]) < wakeEvery {
		m.mu.Unlock()
		return
	}
	if len(m.woken) > 1000 {
		clear(m.woken)
	}
	m.woken[root] = now
	m.mu.Unlock()
	go wake(root, filepath.FromSlash(rel))
}

func wake(root, rel string) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return
	}
	defer r.Close()
	// Opening anything but a file could block (a pipe under a link).
	if st, err := r.Stat(rel); err != nil || !st.Mode().IsRegular() {
		return
	}
	f, err := r.Open(rel)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	buf := make([]byte, wakeHead)
	// The head serves the start; the middle is almost never in the cache,
	// so the disk does wake.
	_, _ = f.ReadAt(buf, 0)
	if mid := st.Size() / 2 &^ 4095; mid > wakeHead {
		_, _ = f.ReadAt(buf[:4096], mid)
	}
}
