package downloads

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// limitedServer serves one file by ranges, over limit requests at once at
// most; it gives each MiB its time, as a source does.
type limitedServer struct {
	body       []byte
	limit      atomic.Int32
	open, most atomic.Int32
	refused    atomic.Int32
	perMiB     time.Duration
}

func newLimited(t *testing.T, blocks, limit int, perMiB time.Duration) *limitedServer {
	l := &limitedServer{body: make([]byte, blocks*parallelBlock+999), perMiB: perMiB}
	if _, err := rand.Read(l.body); err != nil {
		t.Fatal(err)
	}
	copy(l.body, []byte{0x1A, 0x45, 0xDF, 0xA3}) // not a web page
	l.limit.Store(int32(limit))
	return l
}

func (l *limitedServer) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "video/x-matroska")
	if r.Header.Get("Range") == "" {
		http.ServeContent(rw, r, "Film.mkv", time.Time{}, bytes.NewReader(l.body))
		return
	}
	n := l.open.Add(1)
	defer l.open.Add(-1)
	if n > l.limit.Load() {
		l.refused.Add(1)
		rw.Header().Set("Retry-After", "1")
		http.Error(rw, "too many", http.StatusTooManyRequests)
		return
	}
	for m := l.most.Load(); n > m && !l.most.CompareAndSwap(m, n); m = l.most.Load() {
	}
	http.ServeContent(slowWriter{rw, l.perMiB}, r, "Film.mkv", time.Time{}, bytes.NewReader(l.body))
}

type slowWriter struct {
	http.ResponseWriter
	perMiB time.Duration
}

func (w slowWriter) Write(p []byte) (int, error) {
	time.Sleep(time.Duration(float64(w.perMiB) * float64(len(p)) / (1 << 20)))
	return w.ResponseWriter.Write(p)
}

func (e *env) same(d Download, body []byte) {
	e.t.Helper()
	got, err := os.ReadFile(filepath.Join(e.root, filepath.FromSlash(d.ImportedAs)))
	if err != nil || !bytes.Equal(got, body) {
		e.t.Fatalf("the file differs (%d bytes, %v)", len(got), err)
	}
}

// A server that takes three keeps three: it used to be asked by one for the
// rest of the file after a single refusal.
func TestARefusalKeepsTheConnectionsThatPassed(t *testing.T) {
	e := newEnv(t)
	l := newLimited(t, 10, 3, 10*time.Millisecond)
	base := serve(t, l.ServeHTTP)
	d, err := e.fetch(base+"/Film.mkv", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	e.same(d, l.body)
	if l.most.Load() != 3 || l.refused.Load() == 0 || l.refused.Load() > 2 {
		t.Errorf("%d at most at once, %d refused", l.most.Load(), l.refused.Load())
	}
	for _, g := range e.s.gates {
		if g.known() != 3 && g.known() != 2 { // a request's end may be seen late by the server
			t.Errorf("limit kept: %d", g.known())
		}
	}
}

// Once the server takes more again, one more is tried after a calm while.
func TestConnectionsComeBack(t *testing.T) {
	e := newEnv(t)
	e.s.gateFirst = 200 * time.Millisecond
	l := newLimited(t, 12, 1, 12*time.Millisecond)
	go func() {
		for l.refused.Load() < 3 {
			time.Sleep(5 * time.Millisecond)
		}
		l.limit.Store(9)
	}()
	base := serve(t, l.ServeHTTP)
	d, err := e.fetch(base+"/Film.mkv", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	e.same(d, l.body)
	if l.most.Load() != 4 {
		t.Errorf("%d at most at once, want 4 again", l.most.Load())
	}
}

// Two downloads from one server that takes two in all both arrive: the limit
// is shared, and neither makes the other fail.
func TestTwoDownloadsShareAServersLimit(t *testing.T) {
	e := newEnv(t)
	l := newLimited(t, 5, 2, 5*time.Millisecond)
	base := serve(t, l.ServeHTTP)
	var wg sync.WaitGroup
	for _, name := range []string{"/One.mkv", "/Two.mkv"} {
		d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: base + name, Library: e.lib.ID})
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
			if _, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {}); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}()
	}
	wg.Wait()
	for _, d := range e.store.rows {
		if d.State != Completed {
			t.Fatalf("%+v", d)
		}
		e.same(d, l.body)
	}
	if l.most.Load() != 2 {
		t.Errorf("%d at most at once", l.most.Load())
	}
}

// A link that died refuses its only request: the download gives up, it does
// not wait for ever.
func TestAServerThatRefusesEverythingFails(t *testing.T) {
	e := newEnv(t)
	l := newLimited(t, 5, 0, 0)
	base := serve(t, l.ServeHTTP)
	started := time.Now()
	if d, err := e.fetch(base+"/Film.mkv", 1); err == nil || d.State == Completed {
		t.Fatalf("%+v %v", d, err)
	}
	// Four of the only request, plus the few beside it before the limit is known:
	// a loaded machine counted nine.
	if n := l.refused.Load(); n < 4 || n > 16 || time.Since(started) > 30*time.Second {
		t.Errorf("%d refusals in %s", n, time.Since(started))
	}
}

func TestGateLearnsAndForgets(t *testing.T) {
	g := &hostGate{first: time.Hour}
	g.join()
	for i := 0; i < 4; i++ {
		if !g.take(i, 4) {
			t.Fatal(i)
		}
	}
	if g.take(4, 4) {
		t.Fatal("a fifth")
	}
	if others, limit := g.refused(); others != 3 || limit != 3 {
		t.Fatal(others, limit)
	}
	if g.take(3, 4) {
		t.Fatal("asked again at once")
	}
	// After a calm hour, one more; refused again, the wait doubles, capped.
	g.changed = time.Now().Add(-2 * time.Hour)
	g.calm = 10 * time.Minute
	g.join() // two downloads: four is not yet all that is wanted
	if !g.take(1, 4) || g.known() != 4 {
		t.Fatal(g.known())
	}
	if _, limit := g.refused(); limit != 3 || g.calm != gateCalmMax {
		t.Fatal(limit, g.calm)
	}
	if !g.take(0, 4) { // a download's first is never held back
		t.Fatal("a download is stuck")
	}
	for h, want := range map[string]time.Duration{"": 0, "7": 7 * time.Second, "-3": 0, "soon": 0} {
		if got := retryAfter(h); got != want {
			t.Errorf("%q: %s", h, got)
		}
	}
}

// A second download of a server whose connections are all taken waits for one:
// its refusal does not mean that the link is dead.
func TestARefusedFirstRequestWaitsForTheOtherDownload(t *testing.T) {
	e := newEnv(t)
	var asked atomic.Int32
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			http.Error(rw, "too many", http.StatusForbidden)
			return
		}
		rw.Header().Set("Content-Type", "video/x-matroska")
		http.ServeContent(rw, r, "Film.mkv", time.Time{}, bytes.NewReader([]byte{0x1A, 0x45, 0xDF, 0xA3, 1, 2, 3}))
	})
	g := e.s.gateOf(base)
	g.join()
	g.take(0, 4)
	if d, err := e.fetch(base+"/Film.mkv", 1); err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	g.done()
	g.leave()
	if g.active != 1 { // this test's own, from gateOf
		t.Fatalf("%d downloads still counted once theirs is over", g.active-1)
	}
	asked.Store(0)
	if d, _ := e.fetch(base+"/Other.mkv", 1); d.ErrCode != "link_dead" {
		t.Fatalf("alone, a refusal is the link's: %+v", d)
	}
}
