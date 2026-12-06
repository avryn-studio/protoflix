package transcoding_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

const twoCues = "WEBVTT\n\n00:01.000 --> 00:02.000\nun\n\n00:03.000 --> 00:04.000\ndeux\n\n"

// extractor writes body, then waits for release if there is one.
type extractor struct {
	body    string
	err     error
	release chan struct{}
	runs    atomic.Int32
}

func (e *extractor) ExtractSubtitle(ctx context.Context, _ transcoding.SubtitleSource, dir, name string) error {
	e.runs.Add(1)
	if e.err != nil {
		return e.err
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(e.body), 0o600); err != nil {
		return err
	}
	if e.release != nil {
		select {
		case <-e.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func cache(t *testing.T, ex transcoding.SubtitleExtractor, o transcoding.SubtitleOptions) *transcoding.SubtitleCache {
	t.Helper()
	if o.Dir == "" {
		o.Dir = t.TempDir()
	}
	c, err := transcoding.NewSubtitleCache(ex, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	return c
}

func TestSubtitleExtractedOnceThenCachedAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ex := &extractor{body: twoCues}
	src := transcoding.SubtitleSource{FileID: id.New(), Size: 10, MTime: 20, Stream: 2}
	c := cache(t, ex, transcoding.SubtitleOptions{Dir: dir})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			d, err := c.Read(ctx, src)
			if err != nil || !d.Complete || string(d.Body) != twoCues {
				t.Errorf("read: %q %v %v", d.Body, d.Complete, err)
			}
		})
	}
	wg.Wait()
	if n := ex.runs.Load(); n != 1 {
		t.Fatalf("%d extractions", n)
	}
	// A new process finds it; another stream or a replaced file does not.
	c2 := cache(t, ex, transcoding.SubtitleOptions{Dir: dir})
	if d, err := c2.Read(ctx, src); err != nil || !d.Complete {
		t.Fatalf("after restart: %v %v", d, err)
	}
	if ex.runs.Load() != 1 {
		t.Fatal("extracted again after a restart")
	}
	other := src
	other.MTime = 21
	if _, err := c2.Read(ctx, other); err != nil || ex.runs.Load() != 2 {
		t.Fatalf("replaced file: %v, %d runs", err, ex.runs.Load())
	}
}

func TestSubtitlePartialServesWholeCuesOnly(t *testing.T) {
	ctx := context.Background()
	ex := &extractor{body: twoCues + "00:05.000 --> 00:0", release: make(chan struct{})}
	c := cache(t, ex, transcoding.SubtitleOptions{Wait: 20 * time.Millisecond})
	src := transcoding.SubtitleSource{FileID: id.New(), Stream: 3}
	var d transcoding.SubtitleData
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var err error
		if d, err = c.Read(ctx, src); err != nil {
			t.Fatal(err)
		}
		if len(d.Body) > len("WEBVTT\n\n") {
			break
		}
	}
	if d.Complete || string(d.Body) != twoCues {
		t.Fatalf("partial: complete=%v %q", d.Complete, d.Body)
	}
	close(ex.release)
	for time.Now().Before(deadline) {
		if d, _ = c.Read(ctx, src); d.Complete {
			break
		}
	}
	if !d.Complete || !strings.HasSuffix(string(d.Body), "00:05.000 --> 00:0") {
		t.Fatalf("final: complete=%v %q", d.Complete, d.Body)
	}
}

func TestSubtitleWaitingForASlotIsAnEmptyFile(t *testing.T) {
	ctx := context.Background()
	ex := &extractor{body: twoCues, release: make(chan struct{})}
	defer close(ex.release)
	c := cache(t, ex, transcoding.SubtitleOptions{Wait: 10 * time.Millisecond, MaxRuns: 1})
	if _, err := c.Read(ctx, transcoding.SubtitleSource{FileID: id.New(), Stream: 1}); err != nil {
		t.Fatal(err)
	}
	d, err := c.Read(ctx, transcoding.SubtitleSource{FileID: id.New(), Stream: 2})
	if err != nil || d.Complete || string(d.Body) != "WEBVTT\n\n" {
		t.Fatalf("queued: %q %v %v", d.Body, d.Complete, err)
	}
}

func TestSubtitleFailureIsRememberedThenRetried(t *testing.T) {
	ctx := context.Background()
	ex := &extractor{err: transcoding.ErrUnreadable}
	c := cache(t, ex, transcoding.SubtitleOptions{RetryAfter: 80 * time.Millisecond})
	src := transcoding.SubtitleSource{FileID: id.New(), Stream: 1}
	for range 3 {
		if _, err := c.Read(ctx, src); !errors.Is(err, transcoding.ErrUnreadable) {
			t.Fatalf("read: %v", err)
		}
	}
	if n := ex.runs.Load(); n != 1 {
		t.Fatalf("a whole file read %d times for a failed track", n)
	}
	time.Sleep(100 * time.Millisecond)
	ex.err = nil
	ex.body = twoCues
	if d, err := c.Read(ctx, src); err != nil || !d.Complete {
		t.Fatalf("retry: %v %v", d, err)
	}
}

func TestSubtitleCacheEvictsOldestAndCleansUp(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "left.part"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ex := &extractor{body: twoCues}
	c := cache(t, ex, transcoding.SubtitleOptions{Dir: dir, MaxTotal: int64(len(twoCues)) * 2})
	if _, err := os.Stat(filepath.Join(dir, "left.part")); err == nil {
		t.Fatal("unfinished file kept")
	}
	first := transcoding.SubtitleSource{FileID: id.New(), Stream: 1}
	if _, err := c.Read(ctx, first); err != nil {
		t.Fatal(err)
	}
	vtts, _ := filepath.Glob(filepath.Join(dir, "*.vtt"))
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(vtts[0], old, old); err != nil {
		t.Fatal(err)
	}
	for s := 2; s <= 3; s++ {
		if _, err := c.Read(ctx, transcoding.SubtitleSource{FileID: id.New(), Stream: s}); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(vtts[0]); errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the oldest track was kept past the budget")
}

func TestSubtitleShutdownRemovesUnfinished(t *testing.T) {
	dir := t.TempDir()
	ex := &extractor{body: twoCues, release: make(chan struct{})}
	c, err := transcoding.NewSubtitleCache(ex, transcoding.SubtitleOptions{Dir: dir, Wait: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(context.Background(), transcoding.SubtitleSource{FileID: id.New(), Stream: 1}); err != nil {
		t.Fatal(err)
	}
	c.Shutdown()
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
}

// dirExtractor notes the folder it was given.
type dirExtractor struct{ dir string }

func (e *dirExtractor) ExtractSubtitle(_ context.Context, _ transcoding.SubtitleSource, dir, name string) error {
	e.dir = dir
	return os.WriteFile(filepath.Join(dir, name), []byte(twoCues), 0o600)
}

// The engine writes in a folder of its own extraction, never in the cache's
// folder, where every other track is (audit V1, zone 12.1); the folder goes
// once the track is in place.
func TestSubtitleEngineWritesInItsJobFolderOnly(t *testing.T) {
	dir := t.TempDir()
	ex := &dirExtractor{}
	c := cache(t, ex, transcoding.SubtitleOptions{Dir: dir})
	if d, err := c.Read(context.Background(), transcoding.SubtitleSource{FileID: id.New(), Stream: 1}); err != nil || !d.Complete {
		t.Fatalf("read: %v %v", d, err)
	}
	if filepath.Dir(ex.dir) != dir || !strings.HasSuffix(ex.dir, ".job") {
		t.Fatalf("engine's folder %s, in %s", ex.dir, dir)
	}
	if _, err := os.Stat(ex.dir); !os.IsNotExist(err) {
		t.Errorf("job folder left: %v", err)
	}
	if vtts, _ := filepath.Glob(filepath.Join(dir, "*.vtt")); len(vtts) != 1 {
		t.Errorf("tracks: %v", vtts)
	}
}

// groupExtractor writes every track it is given, and counts its runs.
type groupExtractor struct {
	extractor
	groups  atomic.Int32
	fail    int // a stream whose presence fails the group run
	streams [][]int
	mu      sync.Mutex
}

func (e *groupExtractor) ExtractSubtitles(_ context.Context, _ transcoding.SubtitleSource, streams []int, dir string, names []string) error {
	e.groups.Add(1)
	e.mu.Lock()
	e.streams = append(e.streams, streams)
	e.mu.Unlock()
	for i, s := range streams {
		if s == e.fail {
			return errors.New("unreadable track")
		}
		if err := os.WriteFile(filepath.Join(dir, names[i]), []byte(twoCues), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// Asking one track makes the file's other text tracks in the same run; they
// are then read from the cache, with no run of their own (PLAN-V2.md, A-2).
func TestSubtitleOtherTracksComeWithTheFirst(t *testing.T) {
	ex := &groupExtractor{extractor: extractor{body: twoCues}}
	c := cache(t, ex, transcoding.SubtitleOptions{})
	f := id.New()
	src := transcoding.SubtitleSource{FileID: f, Stream: 2, Others: []int{3, 4, 2}}
	if d, err := c.Read(context.Background(), src); err != nil || !d.Complete {
		t.Fatalf("read: %v %v", d, err)
	}
	if ex.groups.Load() != 1 || len(ex.streams[0]) != 3 || ex.streams[0][0] != 2 {
		t.Fatalf("runs: %d groups %v", ex.groups.Load(), ex.streams)
	}
	for _, s := range []int{3, 4} {
		if d, err := c.Read(context.Background(), transcoding.SubtitleSource{FileID: f, Stream: s, Others: []int{2, 3, 4}}); err != nil || !d.Complete || string(d.Body) != twoCues {
			t.Fatalf("track %d: %v %v", s, d, err)
		}
	}
	if ex.groups.Load() != 1 || ex.runs.Load() != 0 {
		t.Fatalf("more runs: %d groups, %d single", ex.groups.Load(), ex.runs.Load())
	}
}

// A track that cannot be made does not cost the asked one: it is made alone,
// and the bad one is not remembered as failed, only tried when asked.
func TestSubtitleBadOtherTrackFallsBackToTheAskedOne(t *testing.T) {
	ex := &groupExtractor{extractor: extractor{body: twoCues}, fail: 5}
	c := cache(t, ex, transcoding.SubtitleOptions{})
	f := id.New()
	if d, err := c.Read(context.Background(), transcoding.SubtitleSource{FileID: f, Stream: 2, Others: []int{5}}); err != nil || !d.Complete {
		t.Fatalf("read: %v %v", d, err)
	}
	if ex.groups.Load() != 1 || ex.runs.Load() != 1 {
		t.Fatalf("runs: %d groups, %d single", ex.groups.Load(), ex.runs.Load())
	}
	// Asked itself, it is tried at once, alone.
	_, _ = c.Read(context.Background(), transcoding.SubtitleSource{FileID: f, Stream: 5})
	if ex.runs.Load() != 2 {
		t.Fatalf("bad track not tried when asked: %d single runs", ex.runs.Load())
	}
}
