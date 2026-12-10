// Package protocol is what an external module and the server say to each other
// (ADR 0024, docs/api/module-protocol.md), on the one socket the module inherits.
//
// A frame is a 4-byte big-endian length, then one JSON message. Either side may
// call the other, and calls overlap: answers carry the id of their call. Any
// language can do this with its standard library, which is the point.
package protocol

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// Version of this protocol. A change a module could notice raises it.
const Version = 1

// Limits. A module is not trusted: what it sends is bounded before it is read.
const (
	MaxFrame        = 16 << 20 // a response of MaxFetchBody, once in base64, fits
	MaxServerFrame  = 2 << 20  // what the server reads: a request of MaxFetchRequest, in base64
	MaxFetchBody    = 8 << 20
	MaxFetchRequest = 1 << 20
	MaxInFlight     = 32 // calls being handled at once, per side
	writeTimeout    = 10 * time.Second
	headerLen       = 4
	MaxMessageText  = 1000 // a text shown to the administrator or logged
)

// Methods.
const (
	// Module to server.
	MethodHello = "module.hello"
	MethodLog   = "log.write"
	MethodFetch = "net.fetch"
	// MethodSeal and MethodOpen seal and open a secret the module keeps: only the
	// server holds the key, bound to the module (Sealed).
	MethodSeal = "secret.seal"
	MethodOpen = "secret.open"
	// Server to module.
	MethodConfigure = "module.configure"
	MethodCheck     = "module.check"
	// The module's places in the clients (ADR 0030).
	MethodSurfaceRender = "surface.render"
	MethodSurfaceAction = "surface.action"
	// MethodSubjectForget: an account is gone; drop what is kept under its pseudonym.
	MethodSubjectForget = "subject.forget"
)

// SubjectForget names a pseudonym to forget.
type SubjectForget struct {
	Subject string `json:"subject"`
}

// SurfaceRequest asks a module for one of its surfaces, for one account. Never
// the account itself: Subject is a pseudonym of this module's own.
type SurfaceRequest struct {
	Surface  string            `json:"surface"`
	Params   map[string]string `json:"params,omitempty"`
	Context  SurfaceContext    `json:"context"`
	Locale   string            `json:"locale"`
	Audience string            `json:"audience"` // admin, member
	Subject  string            `json:"subject"`
}

// SurfaceContext is the placement's: the work on screen, the position played.
type SurfaceContext struct {
	ItemID     string `json:"item_id,omitempty"`
	PositionMS int64  `json:"position_ms,omitempty"`
}

// SurfaceActionRequest runs an action of a surface, with the values of a form.
type SurfaceActionRequest struct {
	SurfaceRequest
	Action string         `json:"action"`
	Values map[string]any `json:"values,omitempty"`
}

// Error codes.
const (
	CodeForbidden    = "forbidden"    // no such capability
	CodeBadRequest   = "bad_request"  // the call makes no sense
	CodeUnknown      = "unknown"      // no such method
	CodeBusy         = "busy"         // too many calls at once
	CodeUnavailable  = "unavailable"  // tried, and could not
	CodeHostRefused  = "host_refused" // not a declared host, or a private address
	CodeTooLarge     = "too_large"    // over a limit
	CodeIncompatible = "incompatible" // protocol version
	CodeNotReady     = "not_ready"    // hello first
)

// Error is an answer that is not a result.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Reason tells a refusal apart for the server, which words it in the
	// administrator's language; Message stays for a server that does not know it.
	Reason string `json:"reason,omitempty"`
	// RetryAfter is when trying again makes sense, in seconds.
	RetryAfter int `json:"retry_after,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Errorf builds an Error.
func Errorf(code, format string, a ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// IsCode reports whether err is an Error with this code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// message is one frame. A call has Method; its answer has the same ID, and
// Result or Error. ID 0 is a notification, which gets no answer.
type message struct {
	ID     uint64          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
	// Bin: the next frame holds this many raw bytes of the answer (Attached).
	Bin  uint32 `json:"bin,omitempty"`
	data []byte
}

// Attached is an answer that may carry bytes beside its JSON: in a raw frame
// right after it, when the other side said it reads them (Hello.Binary,
// Welcome.Binary), as base64 in the JSON otherwise. Bulk bytes in JSON cost
// most of the time: base64 both ways, and a scan of the whole string.
type Attached interface {
	// Detach returns the answer without its bytes, and the bytes.
	Detach() (rest any, data []byte)
}

// Attaching receives the bytes of an Attached answer.
type Attaching interface {
	Attach(data []byte)
}

// Hello opens the conversation: nothing else is answered before it. An engine
// (ADR 0038) names itself in Engine and leaves Module empty: it learns which
// module it runs from the welcome.
type Hello struct {
	Protocol int    `json:"protocol"`
	Module   string `json:"module"`
	Engine   string `json:"engine,omitempty"`
	Version  string `json:"version,omitempty"`
	// Binary: this side reads raw frames after an answer (Attached).
	Binary bool `json:"binary,omitempty"`
}

// Welcome answers Hello with what was granted.
type Welcome struct {
	Protocol     int      `json:"protocol"`
	Capabilities []string `json:"capabilities"`
	// Binary: the server reads raw frames after an answer (Attached).
	Binary bool `json:"binary,omitempty"`
	// Described is given to an engine: the module it runs.
	Described *Described `json:"described,omitempty"`
}

// Described is a described module (ADR 0038), as the server checked it: its graph,
// and what of its manifest the graph is checked against.
type Described struct {
	Module   string            `json:"module"`
	Version  string            `json:"version"`
	Graph    json.RawMessage   `json:"graph"`
	Settings map[string]string `json:"settings"` // key → type
	Surfaces map[string]string `json:"surfaces"` // name → placement
	Assets   []string          `json:"assets,omitempty"`
}

// Configure gives the module its settings, secrets in clear, after each start
// and each change.
type Configure struct {
	Settings map[string]any `json:"settings"`
}

// Check states of a module.
const (
	CheckOK    = "ok"
	CheckSetup = "setup_needed"
	CheckError = "error"
)

// CheckResult answers MethodCheck.
type CheckResult struct {
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

// LogEntry is a line for the server's log.
type LogEntry struct {
	Level   string `json:"level"` // debug, info, warn, error
	Message string `json:"message"`
}

// Sealed is a secret to seal, or one sealed, for MethodSeal and MethodOpen.
type Sealed struct {
	Data []byte `json:"data"`
}

// MaxSealed bounds a secret a module keeps.
const MaxSealed = 4 << 10

// FetchRequest asks the server to call a declared host.
type FetchRequest struct {
	Method  string              `json:"method"`
	URL     string              `json:"url"`
	Headers map[string][]string `json:"headers,omitempty"`
	Body    []byte              `json:"body,omitempty"`
}

// FetchResponse is the whole answer. Its body goes as raw bytes to a module
// that reads them (Hello.Binary): a track's sound, 4 MiB at a time, in base64
// cost a scan and a third more.
type FetchResponse struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers,omitempty"`
	Body    []byte              `json:"body,omitempty"`
}

// Detach sends the body beside the JSON.
func (r FetchResponse) Detach() (any, []byte) {
	rest := r
	rest.Body = nil
	return rest, r.Body
}

// Attach receives it.
func (r *FetchResponse) Attach(data []byte) { r.Body = data }

// Handler answers the other side's calls. Its error goes back as is if it is an
// *Error; anything else becomes an opaque "unavailable".
type Handler func(ctx context.Context, method string, params json.RawMessage) (any, error)

// Peer is one side of a conversation. Run reads until the connection ends.
type Peer struct {
	conn    net.Conn
	handler Handler

	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  uint64
	pending map[uint64]chan message
	closed  chan struct{}
	err     error

	slots     chan struct{}
	readLimit uint32
	binary    atomic.Bool // the other side reads raw frames
}

// AllowBinary says the other side reads raw frames after an answer.
func (p *Peer) AllowBinary() { p.binary.Store(true) }

// NewPeer returns a peer on conn. It reads frames of up to MaxFrame: the module's
// side, which receives whole responses.
func NewPeer(conn net.Conn, handler Handler) *Peer {
	return newPeer(conn, handler, MaxFrame)
}

// NewServerPeer returns the server's side, which reads little: with MaxInFlight
// calls held at once, a large limit would let one module use up its memory.
func NewServerPeer(conn net.Conn, handler Handler) *Peer {
	return newPeer(conn, handler, MaxServerFrame)
}

func newPeer(conn net.Conn, handler Handler, limit uint32) *Peer {
	return &Peer{conn: conn, handler: handler, pending: map[uint64]chan message{}, closed: make(chan struct{}),
		slots: make(chan struct{}, MaxInFlight), readLimit: limit}
}

// Done is closed when the conversation has ended.
func (p *Peer) Done() <-chan struct{} { return p.closed }

// Close ends the conversation.
func (p *Peer) Close() error { return p.conn.Close() }

// Run reads frames until the connection ends or the other side breaks the
// protocol, which ends the conversation: a peer that sends nonsense once is not
// believed afterwards. The context bounds the calls being handled.
func (p *Peer) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := p.read(ctx)
	p.conn.Close()
	p.mu.Lock()
	p.err = err
	for id, ch := range p.pending {
		close(ch)
		delete(p.pending, id)
	}
	close(p.closed) // under the lock: Call never adds to a map nobody will empty
	p.mu.Unlock()
	return err
}

func (p *Peer) read(ctx context.Context) error {
	var head [headerLen]byte
	for {
		if _, err := io.ReadFull(p.conn, head[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		n := binary.BigEndian.Uint32(head[:])
		if n == 0 || n > p.readLimit {
			return fmt.Errorf("protocol: frame of %d bytes refused", n)
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(p.conn, buf); err != nil {
			return err
		}
		var m message
		if err := json.Unmarshal(buf, &m); err != nil {
			return errors.New("protocol: frame is not a JSON message")
		}
		if m.Bin > 0 {
			if m.Method != "" || m.Bin > p.readLimit {
				return fmt.Errorf("protocol: attached bytes of %d refused", m.Bin)
			}
			if _, err := io.ReadFull(p.conn, head[:]); err != nil {
				return err
			}
			if binary.BigEndian.Uint32(head[:]) != m.Bin {
				return errors.New("protocol: attached frame of the wrong size")
			}
			m.data = make([]byte, m.Bin)
			if _, err := io.ReadFull(p.conn, m.data); err != nil {
				return err
			}
		}
		switch {
		case m.Method != "":
			p.dispatch(ctx, m)
		case m.ID != 0:
			p.answered(m)
		default:
			return errors.New("protocol: message is neither a call nor an answer")
		}
	}
}

func (p *Peer) answered(m message) {
	p.mu.Lock()
	ch, ok := p.pending[m.ID]
	delete(p.pending, m.ID)
	p.mu.Unlock()
	if ok {
		ch <- m // buffered: never blocks the reader
	}
}

// call runs the handler; a panic in it ends this call, never the whole server (audit V1, 5.1): what a
// module sends may lead a handler where nobody looked.
func (p *Peer) call(ctx context.Context, m message) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			result, err = nil, Errorf(CodeUnavailable, "the call failed")
		}
	}()
	return p.handler(ctx, m.Method, m.Params)
}

func (p *Peer) dispatch(ctx context.Context, m message) {
	select {
	case p.slots <- struct{}{}:
	default:
		if m.ID != 0 {
			_ = p.reply(message{ID: m.ID, Error: Errorf(CodeBusy, "too many calls at once")})
		}
		return
	}
	go func() {
		defer func() { <-p.slots }()
		result, err := p.call(ctx, m)
		if m.ID == 0 {
			return
		}
		out := message{ID: m.ID}
		if a, ok := result.(Attached); ok && err == nil && p.binary.Load() {
			result, out.data = a.Detach()
			out.Bin = uint32(len(out.data))
		}
		if err != nil {
			var pe *Error
			if !errors.As(err, &pe) {
				pe = Errorf(CodeUnavailable, "the call failed")
			}
			out.Error = pe
		} else if out.Result, err = json.Marshal(result); err != nil {
			out.Error = Errorf(CodeUnavailable, "the call failed")
			out.Result = nil
		}
		if len(out.Result) > MaxFrame-64 || len(out.data) > MaxFrame {
			out.Result, out.Error, out.data, out.Bin = nil, Errorf(CodeTooLarge, "the answer is too large"), nil, 0
		}
		if out.Error != nil {
			out.data, out.Bin = nil, 0
		}
		_ = p.reply(out)
	}()
}

func (p *Peer) reply(m message) error { return p.write(m) }

func (p *Peer) write(m message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > MaxFrame {
		return Errorf(CodeTooLarge, "the message is too large")
	}
	frame := make([]byte, headerLen+len(b), headerLen+len(b)+headerLen+len(m.data))
	binary.BigEndian.PutUint32(frame, uint32(len(b)))
	copy(frame[headerLen:], b)
	if len(m.data) > 0 { // in the same write: nothing may come between the two
		frame = binary.BigEndian.AppendUint32(frame, uint32(len(m.data)))
		frame = append(frame, m.data...)
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	// A side that stops reading must not hold this one up.
	_ = p.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := p.conn.Write(frame); err != nil {
		p.conn.Close()
		return err
	}
	return nil
}

// Call asks the other side and waits for its answer.
func (p *Peer) Call(ctx context.Context, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ch := make(chan message, 1)
	p.mu.Lock()
	select {
	case <-p.closed:
		p.mu.Unlock()
		return net.ErrClosed
	default:
	}
	p.nextID++
	id := p.nextID
	p.pending[id] = ch
	p.mu.Unlock()
	forget := func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}
	if err := p.write(message{ID: id, Method: method, Params: raw}); err != nil {
		forget()
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return net.ErrClosed
		}
		if m.Error != nil {
			return m.Error
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(m.Result, result); err != nil {
			return errors.New("protocol: the answer has the wrong shape")
		}
		if a, ok := result.(Attaching); ok && m.data != nil {
			a.Attach(m.data)
		}
		return nil
	case <-ctx.Done():
		forget()
		return ctx.Err()
	}
}

// Notify sends a call that gets no answer.
func (p *Peer) Notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return p.write(message{Method: method, Params: raw})
}

// Text makes a text received from the other side fit to show: valid UTF-8,
// bounded, without control or direction-changing characters.
func Text(s string) string {
	cut := len(s) > MaxMessageText
	if cut {
		s = s[:MaxMessageText]
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if cut {
		s += "…"
	}
	return s
}
