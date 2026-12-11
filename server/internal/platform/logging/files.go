package logging

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/sharedfile"
)

// Files writes the log to files in a folder, besides the journal (ADR 0053):
// protoflix.log for the current lines, protoflix-<time>.log.gz for the older
// ones. A file is set aside when it reaches MaxSize or turns Rotate old,
// then compressed. Files older than Keep go, and the oldest go first when
// the folder holds more than MaxTotal. The lines are those of the journal,
// in slog's JSON. A write that fails never stops the journal's.
type Files struct {
	o      FileOptions
	mu     sync.Mutex
	f      *os.File
	size   int64
	opened time.Time
	// wg: the compressions under way, waited for by Close.
	wg sync.WaitGroup
}

// FileOptions configure OpenFiles. Zero values take the defaults.
type FileOptions struct {
	Dir string
	// MaxSize of one file before it is set aside (10 MiB).
	MaxSize int64
	// Rotate: the age at which a file is set aside (24 h).
	Rotate time.Duration
	// Keep: how long a set-aside file stays (14 days).
	Keep time.Duration
	// MaxTotal: what the folder may hold in all (200 MiB).
	MaxTotal int64
	Now      func() time.Time
}

// Defaults of FileOptions.
const (
	DefaultFileSize  = 10 << 20
	DefaultRotate    = 24 * time.Hour
	DefaultKeep      = 14 * 24 * time.Hour
	DefaultFileTotal = 200 << 20
)

const (
	currentName = "protoflix.log"
	stamp       = "20060102-150405.000"
)

// OpenFiles opens (or continues) the current file in o.Dir, made 0750.
func OpenFiles(o FileOptions) (*Files, error) {
	if o.Dir == "" {
		return nil, errors.New("logging: no folder for the log files")
	}
	if o.MaxSize <= 0 {
		o.MaxSize = DefaultFileSize
	}
	if o.Rotate <= 0 {
		o.Rotate = DefaultRotate
	}
	if o.Keep <= 0 {
		o.Keep = DefaultKeep
	}
	if o.MaxTotal <= 0 {
		o.MaxTotal = DefaultFileTotal
	}
	if o.MaxTotal < 2*o.MaxSize {
		o.MaxTotal = 2 * o.MaxSize
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if err := os.MkdirAll(o.Dir, 0o750); err != nil {
		return nil, err
	}
	fs := &Files{o: o}
	if err := fs.open(); err != nil {
		return nil, err
	}
	// A previous run may have stopped before compressing or pruning.
	fs.wg.Add(1)
	go func() {
		defer fs.wg.Done()
		fs.compressLeft()
		fs.prune()
	}()
	return fs, nil
}

// Dir is the folder of the files.
func (fs *Files) Dir() string { return fs.o.Dir }

func (fs *Files) open() error {
	p := filepath.Join(fs.o.Dir, currentName)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	fs.f, fs.size, fs.opened = f, st.Size(), fs.o.Now()
	if st.Size() > 0 {
		// Continued: its age counts from its last line, at the latest.
		fs.opened = st.ModTime()
		if fs.opened.After(fs.o.Now()) {
			fs.opened = fs.o.Now()
		}
	}
	return nil
}

// Write appends one log line (slog writes a record in one call).
func (fs *Files) Write(p []byte) (int, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.f == nil {
		return 0, os.ErrClosed
	}
	if fs.size > 0 && (fs.size+int64(len(p)) > fs.o.MaxSize || fs.o.Now().Sub(fs.opened) >= fs.o.Rotate) {
		if err := fs.rotate(); err != nil && fs.f == nil {
			return 0, err
		}
	}
	n, err := fs.f.Write(p)
	fs.size += int64(n)
	return n, err
}

// rotate sets the current file aside and opens a new one. Called with mu
// held. When the rename fails, the current file goes on.
func (fs *Files) rotate() error {
	cur := filepath.Join(fs.o.Dir, currentName)
	aside := filepath.Join(fs.o.Dir, "protoflix-"+fs.o.Now().UTC().Format(stamp)+".log")
	if err := fs.f.Close(); err != nil {
		fs.f = nil
		return fs.open()
	}
	fs.f = nil
	err := sharedfile.Rename(cur, aside)
	if oerr := fs.open(); oerr != nil {
		return oerr
	}
	if err != nil {
		return err
	}
	fs.wg.Add(1)
	go func() {
		defer fs.wg.Done()
		if compress(aside) == nil {
			fs.prune()
		}
	}()
	return nil
}

// Close closes the current file once the compressions are done.
func (fs *Files) Close() error {
	fs.mu.Lock()
	var err error
	if fs.f != nil {
		err = fs.f.Close()
		fs.f = nil
	}
	fs.mu.Unlock()
	fs.wg.Wait()
	return err
}

// compress writes p.gz and removes p.
func compress(p string) error {
	in, err := sharedfile.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := p + ".gz.tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(out)
	_, err = io.Copy(z, in)
	if cerr := z.Close(); err == nil {
		err = cerr
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = sharedfile.Rename(tmp, p+".gz")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	in.Close()
	return os.Remove(p)
}

// compressLeft compresses the set-aside files a previous run left plain.
func (fs *Files) compressLeft() {
	for _, a := range fs.aside() {
		if strings.HasSuffix(a.name, ".log") {
			compress(filepath.Join(fs.o.Dir, a.name))
		}
	}
}

type asideFile struct {
	name string
	size int64
	mod  time.Time
}

// aside lists the set-aside files, the oldest first (their names sort by time).
func (fs *Files) aside() []asideFile {
	es, err := os.ReadDir(fs.o.Dir)
	if err != nil {
		return nil
	}
	var out []asideFile
	for _, e := range es {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(n, "protoflix-") || !(strings.HasSuffix(n, ".log") || strings.HasSuffix(n, ".log.gz")) {
			continue
		}
		in, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, asideFile{n, in.Size(), in.ModTime()})
	}
	slices.SortFunc(out, func(a, b asideFile) int { return strings.Compare(a.name, b.name) })
	return out
}

// prune removes the files older than Keep, then the oldest while the folder
// holds more than MaxTotal.
func (fs *Files) prune() {
	fs.mu.Lock()
	cur := fs.size
	fs.mu.Unlock()
	files := fs.aside()
	total := cur
	for _, a := range files {
		total += a.size
	}
	limit := fs.o.Now().Add(-fs.o.Keep)
	for _, a := range files {
		if a.mod.After(limit) && total <= fs.o.MaxTotal {
			break
		}
		if os.Remove(filepath.Join(fs.o.Dir, a.name)) == nil {
			total -= a.size
		}
	}
}

// Tail returns the last n lines of the log, at most max bytes in all, read
// from the current file and, when it holds fewer, the set-aside ones.
func (fs *Files) Tail(n, max int) ([]string, error) {
	if n <= 0 || max <= 0 {
		return nil, nil
	}
	fs.mu.Lock()
	files := []string{currentName}
	fs.mu.Unlock()
	as := fs.aside()
	for i := len(as) - 1; i >= 0; i-- {
		files = append(files, as[i].name)
	}
	var out []string
	size := 0
	for _, name := range files {
		lines, err := readLines(filepath.Join(fs.o.Dir, name))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue // compressed or pruned meanwhile
			}
			return out, fmt.Errorf("logging: read %s: %w", name, err)
		}
		for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
			if size+len(lines[i]) > max {
				slices.Reverse(out)
				return out, nil
			}
			size += len(lines[i]) + 1
			out = append(out, lines[i])
		}
		if len(out) >= n {
			break
		}
	}
	slices.Reverse(out)
	return out, nil
}

// readLines reads a log file, plain or compressed. A file of the current
// run is at most MaxSize; a compressed one is read through.
func readLines(p string) ([]string, error) {
	f, err := sharedfile.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(p, ".gz") {
		z, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		r = z
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var out []string
	for sc.Scan() {
		if l := bytes.TrimSpace(sc.Bytes()); len(l) > 0 {
			out = append(out, string(l))
		}
	}
	return out, sc.Err()
}
