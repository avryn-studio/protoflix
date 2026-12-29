//go:build linux

package readahead

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const mib = 1 << 20

func file(t *testing.T, size int) (root, rel string) {
	t.Helper()
	root = t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "film.mkv"), make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, "film.mkv"
}

func open(t *testing.T, root, rel string) *os.File {
	t.Helper()
	f, err := os.Open(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("waited in vain: %s", what)
}

func manager(slow bool) *Manager {
	return New(Options{Chunk: mib, Budget: 4 * mib, Idle: 2 * time.Second, Slow: func(string) bool { return slow }})
}

func TestTrackReadsAheadOfThePlayer(t *testing.T) {
	m := manager(true)
	root, rel := file(t, 32*mib)
	r := m.Track("session", root, open(t, root, rel))
	if _, ok := r.(*os.File); ok {
		t.Fatal("not tracked on a slow disk")
	}
	buf := make([]byte, 1000)
	if _, err := r.Read(buf); err != nil {
		t.Fatal(err)
	}
	// One window ahead, and no more.
	waitFor(t, "a window read ahead", func() bool { return m.ReadAhead() >= 4*mib })
	time.Sleep(3 * tick)
	if got := m.ReadAhead(); got > 5*mib {
		t.Fatalf("read %d MiB ahead, window 4", got/mib)
	}
	// A jump: it starts again from there, to the end of the file.
	if _, err := r.Seek(30*mib, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(buf); err != nil {
		t.Fatal(err)
	}
	before := m.ReadAhead()
	waitFor(t, "the end read after the jump", func() bool { return m.ReadAhead() >= before+2*mib-64<<10 })

	// The next request of the same session reports to the same follower.
	r2 := m.Track("session", root, open(t, root, rel))
	if r2.(*tracked).fl != r.(*tracked).fl {
		t.Fatal("a second follower for the same session")
	}
	// Without reads, it ends, and its disk's worker with it.
	waitFor(t, "the follower dropped", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.tracked) == 0 && len(m.disks) == 0 && m.active == 0
	})
}

func TestFollowSharesThePosition(t *testing.T) {
	m := manager(true)
	root, rel := file(t, 32*mib)
	f := open(t, root, rel)
	if _, err := f.Seek(20*mib, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	stop := m.Follow(root, f)
	waitFor(t, "a window ahead of the shared position", func() bool { return m.ReadAhead() >= 4*mib })
	// The duplicate moves with the original: reading at the end leaves at
	// most what remains.
	if _, err := f.Seek(31*mib, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	before := m.ReadAhead()
	waitFor(t, "the last MiB", func() bool { return m.ReadAhead() >= before+mib })
	time.Sleep(3 * tick)
	if got := m.ReadAhead() - before; got > mib {
		t.Fatalf("read %d bytes past the end", got-mib)
	}
	stop()
	waitFor(t, "the worker ended", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.disks) == 0
	})
	// The caller's file is still its own.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("the caller's file was closed: %v", err)
	}
}

func TestBudgetIsShared(t *testing.T) {
	m := manager(true)
	root, rel := file(t, 32*mib)
	var stops []func()
	for range 4 {
		stops = append(stops, m.Follow(root, open(t, root, rel)))
	}
	if w := m.window(); w != 2*mib {
		t.Fatalf("window %d MiB for four, budget 4: never under two blocks", w/mib)
	}
	waitFor(t, "two blocks each", func() bool { return m.ReadAhead() >= 8*mib })
	time.Sleep(3 * tick)
	// The first may have had the whole budget to itself before the others came: 4, then 2 each.
	if got := m.ReadAhead(); got > 10*mib {
		t.Fatalf("read %d MiB", got/mib)
	}
	for _, s := range stops {
		s()
	}
}

func TestFastDiskIsLeftAlone(t *testing.T) {
	m := manager(false)
	root, rel := file(t, mib)
	f := open(t, root, rel)
	if r := m.Track("s", root, f); r != io.ReadSeeker(f) {
		t.Fatal("tracked on a fast disk")
	}
	m.Follow(root, f)()
	m.Wake(root, rel)
	var none *Manager
	if r := none.Track("s", root, f); r != io.ReadSeeker(f) {
		t.Fatal("a nil manager tracked")
	}
	none.Wake(root, rel)
	none.Follow(root, f)()
}

func TestWakeOncePerRoot(t *testing.T) {
	m := manager(true)
	root, rel := file(t, 4*mib)
	m.Wake(root, rel)
	first := m.woken[root]
	m.Wake(root, rel)
	if m.woken[root] != first || first.IsZero() {
		t.Fatal("woken twice in a row")
	}
	for _, bad := range []string{"../x", "/etc/passwd", "."} {
		m.Wake(t.TempDir(), bad) // refused before anything
	}
}
