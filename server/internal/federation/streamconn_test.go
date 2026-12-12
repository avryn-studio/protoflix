package federation

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/quic"
)

// quicPair opens a QUIC connection between two endpoints of this machine, with
// a small write buffer, and returns both its ends.
func quicPair(t *testing.T) (here, there *quic.Conn) {
	t.Helper()
	ends := make([]*quic.Endpoint, 2)
	cfgs := make([]*quic.Config, 2)
	for i := range ends {
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		tc, err := punchTLS(key)
		if err != nil {
			t.Fatal(err)
		}
		cfgs[i] = (&puncher{}).quicConfig(tc)
		cfgs[i].MaxStreamWriteBufferSize, cfgs[i].MaxStreamReadBufferSize = 64<<10, 64<<10
		if ends[i], err = quic.Listen("udp4", "127.0.0.1:0", cfgs[i]); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_ = ends[i].Close(ctx)
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	here, err := ends[0].Dial(ctx, "udp4", ends[1].LocalAddr().String(), cfgs[0])
	if err != nil {
		t.Fatal(err)
	}
	if there, err = ends[1].Accept(ctx); err != nil {
		t.Fatal(err)
	}
	return here, there
}

func openStream(t *testing.T, qc *quic.Conn) *streamConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := qc.NewStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return newStreamConn(st, qc)
}

// within fails the test when f has not returned in time.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: still waiting after 10 s", what)
	}
}

// http.Server.Close closes a connection while its goroutine sets deadlines,
// reads or writes: any of them at once, as net.Conn promises (public CI,
// 2026-12-12). Fails under -race when the stream's contexts are not guarded.
func TestStreamConnTakesCallsAtOnce(t *testing.T) {
	here, _ := quicPair(t)
	for range 30 {
		c := openStream(t, here)
		within(t, "calls at once", func() {
			var wg sync.WaitGroup
			start := make(chan struct{})
			for _, f := range []func(){
				func() { _, _ = c.Write(make([]byte, 256<<10)) }, // more than the other end takes
				func() { _, _ = c.Read(make([]byte, 16)) },
				func() { _ = c.SetWriteDeadline(time.Now().Add(time.Minute)) },
				func() { _ = c.SetDeadline(time.Time{}) },
				func() { _ = c.SetReadDeadline(time.Now().Add(time.Minute)) },
				func() { _ = c.Close() },
			} {
				wg.Go(func() { <-start; f() })
			}
			close(start)
			wg.Wait()
		})
	}
}

// Close does not wait for the other end, deadline or not: http.Server.Close
// closes its connections one after the other, under its lock.
func TestStreamConnClosesWithoutTheOtherEnd(t *testing.T) {
	here, _ := quicPair(t)
	c := openStream(t, here)
	wrote := make(chan error, 1)
	go func() { _, err := c.Write(make([]byte, 256<<10)); wrote <- err }()
	time.Sleep(50 * time.Millisecond) // the write fills the buffer and waits
	began := time.Now()
	within(t, "close", func() { _ = c.Close() })
	if d := time.Since(began); d > 2*time.Second {
		t.Errorf("closed after %s", d)
	}
	within(t, "the write of a closed connection", func() {
		if err := <-wrote; err == nil {
			t.Error("a write that could not end gave no error")
		}
	})
}

// What was written before Close still arrives whole.
func TestStreamConnCloseKeepsWhatWasWritten(t *testing.T) {
	here, there := quicPair(t)
	c := openStream(t, here)
	body := bytes.Repeat([]byte("protoflix"), 5000)
	_ = c.SetWriteDeadline(time.Now().Add(time.Minute))
	if _, err := c.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := there.AcceptStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.SetReadContext(ctx)
	got, err := io.ReadAll(st)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("%d bytes of %d, %v", len(got), len(body), err)
	}
}

// A deadline moved during a write that waits: later, the write goes on and
// loses nothing; past, it ends as a timeout.
func TestStreamConnWriteDeadlineMoves(t *testing.T) {
	here, there := quicPair(t)
	c := openStream(t, here)
	body := make([]byte, 512<<10)
	_, _ = rand.Read(body)
	type result struct {
		n   int
		err error
	}
	wrote := make(chan result, 1)
	write := func(b []byte) { n, err := c.Write(b); wrote <- result{n, err} }

	_ = c.SetWriteDeadline(time.Now().Add(time.Minute))
	go write(body)
	time.Sleep(50 * time.Millisecond)
	_ = c.SetWriteDeadline(time.Now().Add(2 * time.Minute))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := there.AcceptStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.SetReadContext(ctx)
	got := make([]byte, len(body))
	if _, err := io.ReadFull(st, got); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("the write did not go on: %v", err)
	}
	if r := <-wrote; r.n != len(body) || r.err != nil {
		t.Fatalf("%d bytes written of %d, %v", r.n, len(body), r.err)
	}

	go write(body) // nobody reads any more
	time.Sleep(50 * time.Millisecond)
	_ = c.SetWriteDeadline(time.Now().Add(-time.Second))
	within(t, "a write past its deadline", func() {
		if r := <-wrote; !errors.Is(r.err, os.ErrDeadlineExceeded) {
			t.Errorf("past its deadline: %v", r.err)
		}
	})
	_ = c.Close()
}
