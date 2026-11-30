package downloads

import (
	"bytes"
	"crypto/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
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
