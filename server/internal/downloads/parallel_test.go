package downloads

import (
	"bytes"
	"crypto/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// A large file served by ranges comes over several connections, and is the
// same to the byte; a server without ranges, or one that refuses more
// connections, still gives the whole file.
func TestAFileComesOverSeveralConnections(t *testing.T) {
	body := make([]byte, 5*parallelBlock+12345)
	if _, err := rand.Read(body); err != nil {
		t.Fatal(err)
	}
	copy(body, []byte{0x1A, 0x45, 0xDF, 0xA3}) // not a web page
	for name, c := range map[string]struct {
		ranges  bool
		refuse  bool
		wantMax int32 // most connections at once, at least
		oneOnly bool
	}{
		"ranges":    {ranges: true, wantMax: 2},
		"no ranges": {ranges: false, oneOnly: true},
		"refused":   {ranges: true, refuse: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			var inFlight, most, ranged atomic.Int32
			base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
				n := inFlight.Add(1)
				defer inFlight.Add(-1)
				for {
					m := most.Load()
					if n <= m || most.CompareAndSwap(m, n) {
						break
					}
				}
				if r.Header.Get("Range") != "" {
					ranged.Add(1)
				}
				rw.Header().Set("Content-Type", "video/x-matroska")
				if !c.ranges {
					rw.Header().Set("Content-Length", strconv.Itoa(len(body)))
					rw.Write(body)
					return
				}
				if c.refuse && n > 1 {
					http.Error(rw, "too many", http.StatusTooManyRequests)
					return
				}
				time.Sleep(20 * time.Millisecond) // so that requests overlap
				http.ServeContent(rw, r, "Film.mkv", time.Time{}, bytes.NewReader(body))
			})
			d, err := e.fetch(base+"/Film.mkv", 1)
			if err != nil || d.State != Completed {
				t.Fatalf("%+v %v", d, err)
			}
			got, err := os.ReadFile(filepath.Join(e.root, filepath.FromSlash(d.ImportedAs)))
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("the file differs (%d bytes, %v)", len(got), err)
			}
			if c.wantMax > 0 && most.Load() < c.wantMax {
				t.Errorf("at most %d connection(s) at once", most.Load())
			}
			if c.oneOnly && ranged.Load() != 0 {
				t.Errorf("ranges asked of a server without them: %d", ranged.Load())
			}
		})
	}
}

// A server that takes one connection at a time is left alone by the others
// once it has refused them: they do not come back while it serves the one it
// took. They used to, all together, so that a block could be refused four
// times and the download fail (public CI, 2026-12-12).
func TestRefusedConnectionsDoNotComeBack(t *testing.T) {
	body := make([]byte, 5*parallelBlock+12345)
	if _, err := rand.Read(body); err != nil {
		t.Fatal(err)
	}
	copy(body, []byte{0x1A, 0x45, 0xDF, 0xA3}) // not a web page
	e := newEnv(t)
	others := int32(e.s.connections() - 1)
	var taken, refused, during atomic.Int32
	var one sync.Mutex
	allRefused := make(chan struct{})
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		if r.Header.Get("Range") != "" {
			if !one.TryLock() {
				if refused.Add(1) == others {
					close(allRefused)
				}
				http.Error(rw, "too many", http.StatusTooManyRequests)
				return
			}
			defer one.Unlock()
			if taken.Add(1) == 1 {
				select {
				case <-allRefused:
				case <-time.After(20 * time.Second):
				}
				time.Sleep(1300 * time.Millisecond) // past the first wait before another try
				during.Store(refused.Load())
			}
		}
		http.ServeContent(rw, r, "Film.mkv", time.Time{}, bytes.NewReader(body))
	})
	d, err := e.fetch(base+"/Film.mkv", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	got, err := os.ReadFile(filepath.Join(e.root, filepath.FromSlash(d.ImportedAs)))
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("the file differs (%d bytes, %v)", len(got), err)
	}
	if n := during.Load(); n != others {
		t.Errorf("%d refusals while the one connection was served, want %d", n, others)
	}
}

// What is shown moves while the first blocks arrive, not once they are whole.
func TestASlowDownloadShowsWhatItReceived(t *testing.T) {
	e := newEnv(t)
	total := int64(100)
	d := Download{ID: id.New(), State: Downloading, BytesTotal: &total, BytesDone: 10, RateBps: 7, UpdatedAt: time.Now()}
	b := &rangedBody{from: 10, total: total, gate: &hostGate{}}
	b.received.Store(30)
	e.s.bodies.Store(d.ID, b)
	if v := e.s.View(d); v.BytesDone != 40 || v.Progress != 0.4 {
		t.Errorf("%d, %v", v.BytesDone, v.Progress)
	}
	if v := e.s.View(d); v.RateBps != 7 {
		t.Errorf("rate %d", v.RateBps)
	}
	old := d
	old.UpdatedAt = e.s.started.Add(-time.Minute) // the server was cut, the row is from before
	if v := e.s.View(old); v.RateBps != 0 || v.EtaMs != nil {
		t.Errorf("the last run's rate: %d, %v", v.RateBps, v.EtaMs)
	}
	b.received.Store(500) // a block asked twice
	if v := e.s.View(d); v.BytesDone != 100 {
		t.Errorf("%d", v.BytesDone)
	}
}
