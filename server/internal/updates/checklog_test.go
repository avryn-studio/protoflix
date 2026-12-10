package updates

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// Each search leaves one line, and a server that does not update itself says why, once.
func TestEachSearchSaysWhatItFound(t *testing.T) {
	var buf syncBuf
	log := slog.New(slog.NewTextHandler(&buf, nil))
	ctx := context.Background()

	src := newSource(t, "1.1.0", []byte("paquet"))
	svc := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{src.pub}, Layout: LayoutDeb, AllowLocal: true, Log: log})
	svc.Configure(Settings{Enabled: true, URL: src.srv.URL + "/latest.json", Policy: PolicyNotify})
	svc.tick(ctx)
	svc.tick(ctx) // not due: no second line
	if n := strings.Count(buf.String(), "updates: checked, new version"); n != 1 || !strings.Contains(buf.String(), "found=1.1.0") {
		t.Fatalf("one line with what was found, got %d:\n%s", n, buf.String())
	}
	if strings.Contains(buf.String(), "does not update itself") {
		t.Fatalf("this one updates itself:\n%s", buf.String())
	}

	buf.Reset()
	src.version = "1.0.0"
	if _, err := svc.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "updates: checked, nothing new") {
		t.Fatalf("nothing new not said:\n%s", buf.String())
	}

	buf.Reset()
	managed := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{src.pub}, Log: log})
	managed.Configure(Settings{Enabled: true, URL: src.srv.URL + "/latest.json", Policy: PolicyNotify})
	run, stop := context.WithCancel(ctx)
	go managed.Run(run)
	managed.tick(ctx)
	for i := 0; i < 100 && !strings.Contains(buf.String(), "does not update itself"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	if n := strings.Count(buf.String(), "does not update itself"); n != 1 || !strings.Contains(buf.String(), "managed elsewhere") {
		t.Fatalf("the reason once, got %d:\n%s", n, buf.String())
	}
}

// syncBuf is a log written by Run's goroutine and read by the test.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *syncBuf) Write(p []byte) (int, error) { w.mu.Lock(); defer w.mu.Unlock(); return w.b.Write(p) }
func (w *syncBuf) String() string              { w.mu.Lock(); defer w.mu.Unlock(); return w.b.String() }
func (w *syncBuf) Reset()                      { w.mu.Lock(); defer w.mu.Unlock(); w.b.Reset() }
