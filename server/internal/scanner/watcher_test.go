package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
)

type watchEnv struct {
	t       *testing.T
	changes chan id.ID
	mu      sync.Mutex
	list    []scanner.WatchedSource
}

func (e *watchEnv) set(list ...scanner.WatchedSource) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.list = list
}

// expect waits for a scan request of this source.
func (e *watchEnv) expect(src id.ID, why string) {
	e.t.Helper()
	select {
	case got := <-e.changes:
		if got != src {
			e.t.Fatalf("%s: scan of the wrong source", why)
		}
	case <-time.After(5 * time.Second):
		e.t.Fatalf("%s: no scan asked", why)
	}
}

// calm checks that nothing is asked.
func (e *watchEnv) calm(why string) {
	e.t.Helper()
	select {
	case <-e.changes:
		e.t.Fatalf("%s: a scan was asked", why)
	case <-time.After(300 * time.Millisecond):
	}
}

func startWatcher(t *testing.T, o scanner.WatcherOptions, list ...scanner.WatchedSource) *watchEnv {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("no file watching on this system")
	}
	e := &watchEnv{t: t, changes: make(chan id.ID, 64), list: list}
	o.Quiet, o.Refresh = 50*time.Millisecond, 50*time.Millisecond
	if o.MaxWait == 0 {
		o.MaxWait = time.Minute
	}
	o.Sources = func(context.Context) ([]scanner.WatchedSource, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		return append([]scanner.WatchedSource(nil), e.list...), nil
	}
	o.Changed = func(_ context.Context, src id.ID) { e.changes <- src }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	w := scanner.NewWatcher(o)
	go func() { done <- w.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("run: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("the watcher did not stop")
		}
	})
	return e
}

func put(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWatcherAsksForScans(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "Serie", "Saison 1", "old.mkv"))
	src := id.New()
	e := startWatcher(t, scanner.WatcherOptions{}, scanner.WatchedSource{ID: src, Root: root})
	e.expect(src, "the server starts") // changes made while stopped
	e.calm("nothing changed")

	put(t, filepath.Join(root, "Film (2020).mkv"))
	e.expect(src, "a film added")
	put(t, filepath.Join(root, "Serie", "Saison 1", "S01E02.mkv"))
	e.expect(src, "an episode added deep down")

	// A folder arriving whole, then a file in it: its watch is in place.
	if err := os.MkdirAll(filepath.Join(root, "Neuve", "Saison 1"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.expect(src, "a new folder")
	put(t, filepath.Join(root, "Neuve", "Saison 1", "S01E01.mkv"))
	e.expect(src, "a file in the new folder")

	if err := os.Remove(filepath.Join(root, "Film (2020).mkv")); err != nil {
		t.Fatal(err)
	}
	e.expect(src, "a film removed")
	if err := os.Rename(filepath.Join(root, "Serie"), filepath.Join(root, "Autre")); err != nil {
		t.Fatal(err)
	}
	e.expect(src, "a folder moved")
	put(t, filepath.Join(root, "Autre", "Saison 1", "S01E03.mkv"))
	e.expect(src, "a file in the moved folder")
	if err := os.RemoveAll(filepath.Join(root, "Neuve")); err != nil {
		t.Fatal(err)
	}
	e.expect(src, "a folder removed")

	// A copy under a temporary name, then renamed: one scan, at the end.
	part := filepath.Join(root, "Copie.mkv.part")
	put(t, part)
	e.calm("a temporary file")
	if err := os.Rename(part, filepath.Join(root, "Copie.mkv")); err != nil {
		t.Fatal(err)
	}
	e.expect(src, "the copy done")
}

func TestWatcherIgnoresWhatScansIgnore(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "@eaDir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "Film.mkv"))
	src := id.New()
	e := startWatcher(t, scanner.WatcherOptions{}, scanner.WatchedSource{ID: src, Root: root})
	e.expect(src, "the server starts")

	put(t, filepath.Join(root, "notes.txt"))
	put(t, filepath.Join(root, "@eaDir", "thumb.mkv"))
	put(t, filepath.Join(root, ".cache", "x.mkv"))
	if err := os.Mkdir(filepath.Join(root, ".nouveau"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.calm("files outside the catalogue")
	// A write to a known file is left to the daily scan: a copy sends thousands.
	if err := os.WriteFile(filepath.Join(root, "Film.mkv"), []byte("longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.calm("a write")
}

func TestWatcherQuietAndMaxWait(t *testing.T) {
	root := t.TempDir()
	src := id.New()
	e := startWatcher(t, scanner.WatcherOptions{MaxWait: 400 * time.Millisecond}, scanner.WatchedSource{ID: src, Root: root})
	e.expect(src, "the server starts")
	// A burst gives one scan.
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		put(t, filepath.Join(root, n+".mkv"))
	}
	e.expect(src, "the burst")
	e.calm("after the burst")
	// A series that never calms down is still scanned.
	stop := time.Now().Add(700 * time.Millisecond)
	n := 0
	got := make(chan struct{})
	go func() {
		e.expect(src, "the long series")
		close(got)
	}()
	for time.Now().Before(stop) {
		n++
		if err := os.WriteFile(filepath.Join(root, "s"+string(rune('a'+n%26))+".mkv"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(root, "s"+string(rune('a'+(n+13)%26))+".mkv"))
		time.Sleep(10 * time.Millisecond)
	}
	<-got
	for len(e.changes) > 0 {
		<-e.changes
	}
}

func TestWatcherFollowsSources(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	srcA, srcB := id.New(), id.New()
	A, B := scanner.WatchedSource{ID: srcA, Root: a}, scanner.WatchedSource{ID: srcB, Root: b}
	e := startWatcher(t, scanner.WatcherOptions{}, A)
	e.expect(srcA, "the server starts")
	e.set(A, B)
	e.expect(srcB, "a new source")
	put(t, filepath.Join(b, "b.mkv"))
	e.expect(srcB, "a file in the new source")
	// Gone offline: not watched any more. Back: scanned, it may have changed.
	e.set(B)
	time.Sleep(200 * time.Millisecond)
	put(t, filepath.Join(a, "a.mkv"))
	e.calm("a source no longer listed")
	e.set(A, B)
	e.expect(srcA, "the source is back")
	put(t, filepath.Join(a, "a2.mkv"))
	e.expect(srcA, "watched again")
}

func TestWatcherStaysWithinItsBudget(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux watches folder by folder")
	}
	big, small := t.TempDir(), t.TempDir()
	for _, d := range []string{"a", "b", "c", "d"} {
		if err := os.Mkdir(filepath.Join(big, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	srcBig, srcSmall := id.New(), id.New()
	e := startWatcher(t, scanner.WatcherOptions{MaxDirs: 3},
		scanner.WatchedSource{ID: srcBig, Root: big}, scanner.WatchedSource{ID: srcSmall, Root: small})
	// The big one is given up, whole: its budget goes to the other.
	e.expect(srcSmall, "the small source")
	put(t, filepath.Join(big, "a", "x.mkv"))
	e.calm("a source past the budget")
	put(t, filepath.Join(small, "y.mkv"))
	e.expect(srcSmall, "the small source still works")
}
