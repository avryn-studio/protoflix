package transcoding

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// SubtitleSource is a text subtitle track of a file. Size and MTime are part
// of the cache key: a replaced file gets new subtitles.
type SubtitleSource struct {
	FileID        id.ID
	Size, MTime   int64
	Root, RelPath string
	Stream        int
	// Others: the file's other text tracks. Extraction reads the whole file
	// for one track: those not cached yet come out of the same run
	// (SubtitleGroupExtractor), rather than a whole read each when the viewer
	// switches (PLAN-V2.md, A-2). Not part of the key.
	Others []int
}

// Cue is one subtitle of a file.
type Cue struct {
	StartMs, EndMs int64
	Text           string
}

// SubtitleExtractor writes a track as WebVTT in dir, under a fixed name. It
// blocks until the end; the file grows meanwhile, one cue at a time.
type SubtitleExtractor interface {
	ExtractSubtitle(ctx context.Context, src SubtitleSource, dir, name string) error
}

// SubtitleGroupExtractor writes several tracks of one file in one run, each
// under its own name in dir. The cache uses it when the extractor has it.
type SubtitleGroupExtractor interface {
	ExtractSubtitles(ctx context.Context, src SubtitleSource, streams []int, dir string, names []string) error
}

// maxGroup bounds the tracks of one run: a file with dozens of text tracks
// gets the rest on demand.
const maxGroup = 16

// SubtitleData is WebVTT made of whole cues. Complete is false while the
// extraction runs: the body is what is known so far.
type SubtitleData struct {
	Body     []byte
	Complete bool
}

// SubtitleOptions configure a SubtitleCache.
type SubtitleOptions struct {
	Dir        string        // kept across restarts: extraction reads the whole file
	MaxRuns    int           // concurrent extractions; default 2
	MaxTotal   int64         // cache size, oldest use removed first; default 1 GiB
	Timeout    time.Duration // of one extraction; default 2 h
	Wait       time.Duration // a request waits this long for the end; default 3 s
	RetryAfter time.Duration // a failed track is not retried before; default 10 min
	Logger     *slog.Logger
}

const (
	subtitleVersion = "v1" // changes when the same input gives another output
	partSuffix      = ".part"
	emptyWebVTT     = "WEBVTT\n\n"
	touchEvery      = time.Hour
	maxFailedKept   = 1000
)

// jobSuffix names the folder of one extraction, the only one its engine may
// write to: the cache's own folder holds every track (audit V1, zone 12.1).
const jobSuffix = ".job"

type subtitleJob struct {
	done chan struct{}
	err  error
	part string // the growing file, in the folder of the run that makes it
}

// groupMember is one track of a run.
type groupMember struct {
	src SubtitleSource
	key string
	job *subtitleJob
}

type subtitleFailure struct {
	at  time.Time
	err error
}

// SubtitleCache extracts each track once. Extraction reads the whole file:
// it is shared between requests, survives the request that started it, and
// its result is kept. While it runs, requests get the cues known so far.
type SubtitleCache struct {
	extractor SubtitleExtractor
	o         SubtitleOptions
	ctx       context.Context
	cancel    context.CancelFunc
	slots     chan struct{}
	wg        sync.WaitGroup

	mu     sync.Mutex
	jobs   map[string]*subtitleJob
	failed map[string]subtitleFailure
}

// NewSubtitleCache prepares the directory and removes unfinished files.
func NewSubtitleCache(extractor SubtitleExtractor, o SubtitleOptions) (*SubtitleCache, error) {
	if o.MaxRuns <= 0 {
		o.MaxRuns = 2
	}
	if o.MaxTotal <= 0 {
		o.MaxTotal = 1 << 30
	}
	if o.Timeout <= 0 {
		o.Timeout = 2 * time.Hour
	}
	if o.Wait <= 0 {
		o.Wait = 3 * time.Second
	}
	if o.RetryAfter <= 0 {
		o.RetryAfter = 10 * time.Minute
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	// Closed again: before jobs had a folder each, the media service's account
	// was given the whole cache (mediaexec.Confine).
	_ = os.Chmod(o.Dir, 0o700)
	entries, err := os.ReadDir(o.Dir)
	if err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	for _, d := range entries {
		if strings.HasSuffix(d.Name(), partSuffix) || strings.HasSuffix(d.Name(), jobSuffix) {
			_ = os.RemoveAll(filepath.Join(o.Dir, d.Name()))
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &SubtitleCache{extractor: extractor, o: o, ctx: ctx, cancel: cancel, slots: make(chan struct{}, o.MaxRuns),
		jobs: map[string]*subtitleJob{}, failed: map[string]subtitleFailure{}}, nil
}

func subtitleKey(s SubtitleSource) string {
	return fmt.Sprintf("%s-%x-%x-%d-%s", s.FileID, s.Size, s.MTime, s.Stream, subtitleVersion)
}

// Read returns a track, starting its extraction if needed.
func (c *SubtitleCache) Read(ctx context.Context, src SubtitleSource) (SubtitleData, error) {
	key := subtitleKey(src)
	final := filepath.Join(c.o.Dir, key+".vtt")
	if d, ok := readFinal(final); ok {
		return d, nil
	}
	c.mu.Lock()
	job := c.jobs[key]
	if job == nil {
		// An extraction renames its file before leaving jobs: under the lock,
		// no file and no job means there is nothing yet.
		if d, ok := readFinal(final); ok {
			c.mu.Unlock()
			return d, nil
		}
		if f, ok := c.failed[key]; ok {
			if time.Since(f.at) < c.o.RetryAfter {
				c.mu.Unlock()
				return SubtitleData{}, f.err
			}
			delete(c.failed, key)
		}
		if c.ctx.Err() != nil {
			c.mu.Unlock()
			return SubtitleData{}, c.ctx.Err()
		}
		job = &subtitleJob{done: make(chan struct{})}
		c.jobs[key] = job
		group := c.groupOf(src, key, job)
		c.wg.Add(1)
		go c.extract(group)
	}
	c.mu.Unlock()

	wait := time.NewTimer(c.o.Wait)
	defer wait.Stop()
	select {
	case <-job.done:
		if job.err != nil {
			return SubtitleData{}, job.err
		}
		if d, ok := readFinal(final); ok {
			return d, nil
		}
		return SubtitleData{}, ErrFailed // evicted at once: the cache is too small
	case <-ctx.Done():
		return SubtitleData{}, ctx.Err()
	case <-wait.C:
	}
	return SubtitleData{Body: wholeCues(job.part)}, nil
}

// groupOf: the asked track first, then the file's other text tracks that are
// neither cached, nor being made, nor failed lately, all in the folder of the
// asked one. Called with c.mu held.
func (c *SubtitleCache) groupOf(src SubtitleSource, key string, job *subtitleJob) []groupMember {
	group := []groupMember{{src, key, job}}
	if _, ok := c.extractor.(SubtitleGroupExtractor); ok {
		for _, o := range src.Others {
			if o == src.Stream || len(group) >= maxGroup || slices.ContainsFunc(group, func(m groupMember) bool { return m.src.Stream == o }) {
				continue
			}
			other := src
			other.Stream, other.Others = o, nil
			k := subtitleKey(other)
			if c.jobs[k] != nil {
				continue
			}
			if f, ok := c.failed[k]; ok && time.Since(f.at) < c.o.RetryAfter {
				continue
			}
			if _, err := os.Stat(filepath.Join(c.o.Dir, k+".vtt")); err == nil {
				continue
			}
			j := &subtitleJob{done: make(chan struct{})}
			c.jobs[k] = j
			group = append(group, groupMember{other, k, j})
		}
	}
	dir := filepath.Join(c.o.Dir, key+jobSuffix)
	for _, m := range group {
		m.job.part = filepath.Join(dir, m.key+partSuffix)
	}
	return group
}

func (c *SubtitleCache) extract(group []groupMember) {
	defer c.wg.Done()
	err := c.run(group)
	others := err
	if err != nil && len(group) > 1 && c.ctx.Err() == nil {
		// One unreadable track must not cost the asked one: alone again. The
		// others are not remembered as failed; they are tried when asked.
		err = c.run(group[:1])
	}
	c.mu.Lock()
	for i, m := range group {
		delete(c.jobs, m.key)
		if i == 0 && err != nil && c.ctx.Err() == nil {
			if len(c.failed) >= maxFailedKept {
				clear(c.failed)
			}
			c.failed[m.key] = subtitleFailure{at: time.Now(), err: err}
		}
	}
	c.mu.Unlock()
	for i, m := range group {
		m.job.err = err
		if i > 0 {
			m.job.err = others
		}
		close(m.job.done)
	}
	if err == nil {
		c.evict()
	}
}

// run makes the tracks of a group in one engine run, in the folder of the
// first, and moves each into the cache once all are whole.
func (c *SubtitleCache) run(group []groupMember) error {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
	ctx, cancel := context.WithTimeout(c.ctx, c.o.Timeout)
	defer cancel()
	job := filepath.Join(c.o.Dir, group[0].key+jobSuffix)
	_ = os.RemoveAll(job)
	if err := os.Mkdir(job, 0o700); err != nil {
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	defer os.RemoveAll(job)
	if len(group) == 1 {
		if err := c.extractor.ExtractSubtitle(ctx, group[0].src, job, group[0].key+partSuffix); err != nil {
			return err
		}
	} else {
		streams, names := make([]int, len(group)), make([]string, len(group))
		for i, m := range group {
			streams[i], names[i] = m.src.Stream, m.key+partSuffix
		}
		if err := c.extractor.(SubtitleGroupExtractor).ExtractSubtitles(ctx, group[0].src, streams, job, names); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	for _, m := range group {
		if err := os.Rename(m.job.part, filepath.Join(c.o.Dir, m.key+".vtt")); err != nil {
			return fmt.Errorf("%w: %v", ErrFailed, err)
		}
	}
	return nil
}

// readFinal reads a finished track and marks its use, for eviction.
func readFinal(path string) (SubtitleData, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return SubtitleData{}, false
	}
	if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) > touchEvery {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
	return SubtitleData{Body: b, Complete: true}, true
}

// wholeCues reads a growing file up to the last finished cue.
func wholeCues(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		return []byte(emptyWebVTT) // still waiting for a free slot
	}
	i := bytes.LastIndex(b, []byte("\n\n"))
	if i < 0 {
		return []byte(emptyWebVTT)
	}
	return b[:i+2]
}

// evict removes the oldest used tracks past the budget.
func (c *SubtitleCache) evict() {
	entries, err := os.ReadDir(c.o.Dir)
	if err != nil {
		return
	}
	type file struct {
		name string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	for _, d := range entries {
		info, err := d.Info()
		if err != nil {
			continue
		}
		switch {
		case strings.HasSuffix(d.Name(), ".vtt"):
			files = append(files, file{d.Name(), info.Size(), info.ModTime()})
			total += info.Size()
		case strings.HasSuffix(d.Name(), styledSuffix) && d.IsDir():
			// A styled track: its script and fonts, as one.
			size := dirSize(filepath.Join(c.o.Dir, d.Name()))
			files = append(files, file{d.Name(), size, info.ModTime()})
			total += size
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, f := range files {
		if total <= c.o.MaxTotal {
			return
		}
		if err := os.RemoveAll(filepath.Join(c.o.Dir, f.name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			c.o.Logger.Warn("transcoding: subtitle not removed", slog.Any("error", err))
			continue
		}
		total -= f.size
	}
}

// Shutdown stops the extractions; unfinished files are removed.
func (c *SubtitleCache) Shutdown() {
	c.cancel()
	c.wg.Wait()
}
