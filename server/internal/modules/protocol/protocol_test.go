package protocol

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func pair(t *testing.T, h Handler) (*Peer, net.Conn, chan error) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	p := NewServerPeer(a, h)
	done := make(chan error, 1)
	go func() { done <- p.Run(context.Background()) }()
	return p, b, done
}

func echo(_ context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "fail":
		return nil, Errorf(CodeForbidden, "no")
	case "secret":
		return nil, errors.New("/srv/secret/path")
	}
	return params, nil
}

func TestCallsOverlapBothWays(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	left, right := NewPeer(a, echo), NewPeer(b, echo)
	go left.Run(context.Background())
	go right.Run(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		for _, p := range []*Peer{left, right} {
			go func() {
				defer wg.Done()
				var got int
				if err := p.Call(ctx, "echo", i, &got); err != nil || got != i {
					t.Errorf("call %d: %d %v", i, got, err)
				}
			}()
		}
	}
	wg.Wait()
}

func TestErrorsCrossAsCodesAndNeverAsInternals(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	server, module := NewPeer(a, echo), NewPeer(b, echo)
	go server.Run(context.Background())
	go module.Run(context.Background())
	ctx := context.Background()
	if err := module.Call(ctx, "fail", nil, nil); !IsCode(err, CodeForbidden) {
		t.Errorf("coded error: %v", err)
	}
	err := module.Call(ctx, "secret", nil, nil)
	if !IsCode(err, CodeUnavailable) {
		t.Errorf("internal error: %v", err)
	}
	var pe *Error
	if errors.As(err, &pe) && pe.Message != "the call failed" {
		t.Errorf("internal text crossed: %q", pe.Message)
	}
}

func frame(t *testing.T, c net.Conn, n uint32, body []byte) {
	t.Helper()
	head := make([]byte, 4)
	binary.BigEndian.PutUint32(head, n)
	_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Write(append(head, body...)); err != nil {
		t.Logf("write ended: %v", err)
	}
}

func TestNonsenseEndsTheConversation(t *testing.T) {
	for name, send := range map[string]func(t *testing.T, c net.Conn){
		"frame too large": func(t *testing.T, c net.Conn) { frame(t, c, MaxServerFrame+1, nil) },
		"empty frame":     func(t *testing.T, c net.Conn) { frame(t, c, 0, nil) },
		"not JSON":        func(t *testing.T, c net.Conn) { frame(t, c, 3, []byte("abc")) },
		"neither":         func(t *testing.T, c net.Conn) { frame(t, c, 2, []byte("{}")) },
	} {
		t.Run(name, func(t *testing.T) {
			p, c, done := pair(t, echo)
			send(t, c)
			select {
			case err := <-done:
				if err == nil {
					t.Error("no error")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("still reading")
			}
			if err := p.Call(context.Background(), "x", nil, nil); !errors.Is(err, net.ErrClosed) {
				t.Errorf("call after the end: %v", err)
			}
		})
	}
}

// One side holding calls open gets "busy", and the other keeps answering.
func TestTooManyCallsAreRefusedNotQueued(t *testing.T) {
	release := make(chan struct{})
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	var holding atomic.Int32
	server := NewServerPeer(a, func(_ context.Context, method string, _ json.RawMessage) (any, error) {
		if method == "hold" {
			holding.Add(1)
			<-release
		}
		return 1, nil
	})
	module := NewPeer(b, echo)
	go server.Run(context.Background())
	go module.Run(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for range MaxInFlight {
		wg.Add(1)
		go func() { defer wg.Done(); _ = module.Call(ctx, "hold", nil, nil) }()
	}
	// All in place first: a call made sooner could take a slot from one of them.
	for int(holding.Load()) < MaxInFlight {
		if ctx.Err() != nil {
			t.Fatalf("%d calls held", holding.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if err := module.Call(ctx, "other", nil, nil); !IsCode(err, CodeBusy) {
		t.Errorf("over the limit: %v", err)
	}
	close(release)
	wg.Wait()
	if err := module.Call(ctx, "other", nil, nil); err != nil {
		t.Errorf("after the calls ended: %v", err)
	}
}

func TestCallEndsWithItsContext(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	server := NewServerPeer(a, echo)
	go server.Run(context.Background())
	go func() { // reads and never answers
		buf := make([]byte, 1024)
		for {
			if _, err := b.Read(buf); err != nil {
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := server.Call(ctx, "x", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

// A side that stops reading cannot hold the other up forever.
func TestStuckReaderEndsTheConversation(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the write timeout")
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	p := NewServerPeer(a, echo)
	done := make(chan error, 1)
	go func() { done <- p.Run(context.Background()) }()
	begun := time.Now()
	if err := p.Notify("x", nil); err == nil {
		t.Fatal("write to a side that does not read succeeded")
	}
	if d := time.Since(begun); d > writeTimeout+2*time.Second {
		t.Errorf("waited %v", d)
	}
	<-done
}

func TestText(t *testing.T) {
	long := make([]byte, MaxMessageText*2)
	if got := Text(string(long)); len(got) > MaxMessageText+4 {
		t.Errorf("%d bytes", len(got))
	}
	// Cut inside a character, with controls and a direction override.
	cut := strings.Repeat("a", MaxMessageText-1) + "é"
	if got := Text(cut); !utf8.ValidString(got) {
		t.Errorf("invalid UTF-8: %q", got[len(got)-8:])
	}
	if got := Text("a\x1b[31mb\nc\u202ed"); got != "a [31mb c d" {
		t.Errorf("got %q", got)
	}
}

// blob is an answer with bytes that may travel raw.
type blob struct {
	Data []byte `json:"data,omitempty"`
	N    int    `json:"n"`
}

func (b blob) Detach() (any, []byte) { return blob{N: b.N}, b.Data }
func (b *blob) Attach(d []byte)      { b.Data = d }

// spy records the size of each frame that goes through.
type spy struct {
	net.Conn
	mu     sync.Mutex
	writes []int
}

func (s *spy) Write(b []byte) (int, error) {
	s.mu.Lock()
	s.writes = append(s.writes, len(b))
	s.mu.Unlock()
	return s.Conn.Write(b)
}

// Bytes go raw when the other side said it reads them, in base64 otherwise, and
// arrive the same either way.
func TestAttachedBytesTravelRawOnlyWhenAllowed(t *testing.T) {
	data := make([]byte, 300_000)
	for i := range data {
		data[i] = byte(i)
	}
	for _, allow := range []bool{false, true} {
		a, b := net.Pipe()
		s := &spy{Conn: b}
		server := NewServerPeer(a, nil)
		module := NewPeer(s, func(context.Context, string, json.RawMessage) (any, error) { return blob{Data: data, N: 7}, nil })
		if allow {
			module.AllowBinary()
		}
		go server.Run(context.Background())
		go module.Run(context.Background())
		var got blob
		if err := server.Call(context.Background(), "read", nil, &got); err != nil {
			t.Fatal(err)
		}
		if got.N != 7 || string(got.Data) != string(data) {
			t.Fatalf("allow=%v: %d bytes, n=%d", allow, len(got.Data), got.N)
		}
		s.mu.Lock()
		last := s.writes[len(s.writes)-1]
		s.mu.Unlock()
		if raw := last < len(data)+200; raw != allow {
			t.Errorf("allow=%v: frame of %d bytes for %d", allow, last, len(data))
		}
		a.Close()
		b.Close()
	}
}

// Attached bytes are bounded like a frame, and only an answer has some.
func TestAttachedBytesAreChecked(t *testing.T) {
	for name, msg := range map[string]string{
		"too large": `{"id":1,"result":{},"bin":` + "2097153" + `}`,
		"on a call": `{"id":1,"method":"x","bin":3}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, c, done := pair(t, echo)
			go frame(t, c, uint32(len(msg)), []byte(msg))
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "attached") {
					t.Errorf("%v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("still reading")
			}
		})
	}
}
