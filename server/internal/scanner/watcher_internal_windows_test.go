package scanner

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// A buffer that overflowed asks for a scan, and the watch goes on. The reader
// is kept from emptying it by a receiver that does not listen.
func TestReaderOverflowKeepsWatching(t *testing.T) {
	root := t.TempDir()
	events := make(chan treeEvent)
	tr, err := openTree(id.New(), root, events)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.close()
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := func(why string) {
		t.Helper()
		select {
		case ev := <-events:
			if ev.err != nil {
				t.Fatalf("%s: %v", why, ev.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: nothing", why)
		}
	}
	write("first.mkv")
	time.Sleep(100 * time.Millisecond) // the reader now waits to be heard
	for i := range 2500 {              // 2500 names of 40 characters: over 64 KiB, none of them a film
		write("un nom assez long pour remplir le tampon" + string(rune('a'+i%26)) + time.Duration(i).String() + ".txt")
	}
	got("the first film")
	got("the overflow")
	select {
	case <-events:
		t.Fatal("text files asked for a scan")
	case <-time.After(300 * time.Millisecond):
	}
	write("last.mkv")
	got("a film after the overflow")
}
