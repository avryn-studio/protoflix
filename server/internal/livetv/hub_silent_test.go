package livetv

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// dirRunner is fakeRunner noting each stream's folder; its processes take
// slow to end.
type dirRunner struct {
	fakeRunner
	slow time.Duration
	dmu  sync.Mutex
	dirs []string
}

type slowProc struct {
	*fakeProc
	slow time.Duration
}

func (p slowProc) Stop() { time.Sleep(p.slow); p.fakeProc.Stop() }

func (r *dirRunner) Start(ctx context.Context, spec StreamSpec) (Process, error) {
	p, err := r.fakeRunner.Start(ctx, spec)
	if err != nil {
		return nil, err
	}
	r.dmu.Lock()
	r.dirs = append(r.dirs, spec.Dir)
	r.dmu.Unlock()
	return slowProc{p.(*fakeProc), r.slow}, nil
}

// segment writes the stream's playlist again, as FFmpeg does with each segment.
func (r *dirRunner) segment(t *testing.T, i int, at time.Time) {
	t.Helper()
	r.dmu.Lock()
	defer r.dmu.Unlock()
	if err := os.Chtimes(filepath.Join(r.dirs[i], PlaylistName), at, at); err != nil {
		t.Fatal(err)
	}
}

// A channel opened again while its previous stream is still ending keeps its
// own files.
func TestHubReopenedWhileEnding(t *testing.T) {
	r := &dirRunner{slow: 300 * time.Millisecond}
	h := newHub(t, r, 2)
	ctx := context.Background()
	if err := h.Open(ctx, "a-hd", "rtsp://mafreebox.freebox.fr/x"); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { h.StopKey("a-hd"); close(ended) }()
	for h.Active() != 0 {
		time.Sleep(time.Millisecond)
	}
	if err := h.Open(ctx, "a-hd", "rtsp://mafreebox.freebox.fr/x"); err != nil {
		t.Fatal(err)
	}
	<-ended
	time.Sleep(50 * time.Millisecond) // watch removes the folder too
	f, err := h.File("a-hd", PlaylistName)
	if err != nil {
		t.Fatalf("the new stream's playlist: %v", err)
	}
	f.Close()
}

// A stream of the box that writes nothing more is stopped though it is still
// watched, so that the next request starts another; one that writes goes on,
// and an IPTV channel is left to its feed.
func TestHubStopsASilentStream(t *testing.T) {
	r := &dirRunner{}
	h := newHub(t, r, 4)
	now := time.Now()
	var mu sync.Mutex
	h.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	ctx := context.Background()
	for _, s := range []struct{ key, url string }{{"silent", "rtsp://mafreebox.freebox.fr/x"}, {"alive", "rtsp://mafreebox.freebox.fr/y"},
		{"iptv", "http://tv.example/z"}} {
		if err := h.Open(ctx, s.key, s.url); err != nil {
			t.Fatal(err)
		}
	}
	watched := func(key string) bool {
		f, err := h.File(key, PlaylistName)
		if err != nil {
			return false
		}
		f.Close()
		return true
	}
	for i := range 5 { // 25 s: a hiccup is nothing
		h.reapOnce()
		mu.Lock()
		now = now.Add(5 * time.Second)
		mu.Unlock()
		r.segment(t, 1, time.Unix(int64(i), 0)) // whatever its date: it changes
		if !watched("silent") || !watched("alive") || !watched("iptv") {
			t.Fatalf("stopped within %d s", 5*(i+1))
		}
	}
	for i := range 4 {
		h.reapOnce()
		mu.Lock()
		now = now.Add(5 * time.Second)
		mu.Unlock()
		r.segment(t, 1, time.Unix(int64(100+i), 0))
		watched("silent")
		if !watched("alive") || !watched("iptv") {
			t.Fatal("a live stream was stopped")
		}
	}
	if watched("silent") {
		t.Fatal("a silent stream is still served")
	}
	if err := h.Open(ctx, "silent", "rtsp://mafreebox.freebox.fr/x"); err != nil || !watched("silent") {
		t.Fatalf("not started again: %v", err)
	}
}
