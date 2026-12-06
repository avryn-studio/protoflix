package sharedfile

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A playlist replaced again and again, as FFmpeg and the server write them,
// while players read it: no read and no replace fails, and each read sees a
// whole playlist.
func TestReplacedWhileRead(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "index.m3u8")
	if err := os.WriteFile(p, []byte("#EXTM3U\n#end\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	var wg sync.WaitGroup
	var renames, reads atomic.Int64
	errs := make(chan error, 16)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; !stop.Load(); i++ {
			tmp := p + ".tmp"
			if err := os.WriteFile(tmp, []byte("#EXTM3U\n#"+strings.Repeat("x", i%64)+"\n#end\n"), 0o600); err != nil {
				errs <- err
				return
			}
			if err := Rename(tmp, p); err != nil {
				errs <- err
				return
			}
			renames.Add(1)
		}
	}()
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				if _, err := Stat(p); err != nil {
					errs <- err
					return
				}
				b, err := ReadFile(p)
				if err != nil {
					errs <- err
					return
				}
				if !strings.HasPrefix(string(b), "#EXTM3U\n") || !strings.HasSuffix(string(b), "#end\n") {
					errs <- os.ErrInvalid
					return
				}
				reads.Add(1)
			}
		}()
	}
	time.Sleep(time.Second)
	stop.Store(true)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if renames.Load() == 0 || reads.Load() == 0 {
		t.Fatalf("%d renames, %d reads", renames.Load(), reads.Load())
	}
}

func TestMissingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "absent")
	start := time.Now()
	if _, err := Open(p); !os.IsNotExist(err) {
		t.Fatalf("open: %v", err)
	}
	if _, err := Stat(p); !os.IsNotExist(err) {
		t.Fatalf("stat: %v", err)
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatalf("a missing file took %v: not tried again", d)
	}
}
