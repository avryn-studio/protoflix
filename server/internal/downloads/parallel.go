package downloads

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
)

// One connection to a debrid's server tops out near 50-60 Mo/s (measured on
// the Pixel, 2026-11-11): a file is fetched over several, block by block, by
// ranges. The blocks are handed on in order, so the file still grows from its
// start, as the early extraction of an archive and a film watched while it
// arrives (ADR 0048) both need. A server that will not give ranges keeps the
// one connection; one that refuses more (403, 429, 503) is asked by as many as
// it took, and by one more from time to time (hostgate.go). Each worker has its
// own client, so its own TCP connection: over HTTP/2 a shared one carried every
// request, of every file from that server, and bounded them together
// (measured on the Pixel, 2026-12-13).

const (
	// parallelBlock: what one request asks for.
	parallelBlock = 16 << 20
	// parallelAhead: blocks fetched ahead of the one being written, at most
	// (memory: this many blocks).
	parallelAhead = 8
	// parallelTries: attempts at one block before the download fails (and is
	// retried by its job, from what was written).
	parallelTries = 4
	// parallelRead: read at a time from one connection.
	parallelRead = 64 << 10
	// sharedTries: refusals in a row of a download's only request while others
	// are served by the same server, before it fails: some three minutes.
	sharedTries = 11
	// retryAfterMax: a server that asks for longer is asked sooner.
	retryAfterMax = time.Minute
)

// rangedBody reads [from, total) of url over several connections, in order.
type rangedBody struct {
	s      *Service
	id     id.ID // of the download
	url    string
	from   int64
	total  int64
	blocks int
	ctx    context.Context
	cancel context.CancelFunc
	// received on every connection, blocks still under way included.
	received atomic.Int64

	mu      sync.Mutex
	cond    *sync.Cond
	claimed int   // next block to fetch
	back    []int // claimed, then handed back by a worker that left
	next    int   // next block to hand on
	got     map[int][]byte
	failed  map[int]error
	conns   int // wanted at once
	open    int // blocks being fetched
	alive   int // workers not gone
	cur     []byte
	gate    *hostGate
	// turned: refusals in a row of the only request; none before notBefore.
	turned    int
	notBefore time.Time
}

// rangedOrNot says whether the answer to a first request allows ranges, and
// what is left to fetch is worth more connections.
func rangedOrNot(resp *http.Response, have, total int64, conns int) bool {
	if conns < 2 || total-have < 4*parallelBlock {
		return false
	}
	if resp.StatusCode == http.StatusPartialContent {
		return true
	}
	return resp.StatusCode == http.StatusOK && strings.EqualFold(strings.TrimSpace(resp.Header.Get("Accept-Ranges")), "bytes")
}

func (s *Service) newRangedBody(ctx context.Context, download id.ID, url string, from, total int64, conns int) *rangedBody {
	ctx, cancel := context.WithCancel(ctx)
	b := &rangedBody{s: s, id: download, url: url, from: from, total: total, ctx: ctx, cancel: cancel,
		blocks: int((total - from + parallelBlock - 1) / parallelBlock), got: map[int][]byte{}, failed: map[int]error{}, conns: conns, alive: conns, gate: s.gateOf(url)}
	b.cond = sync.NewCond(&b.mu)
	s.bodies.Store(download, b)
	for i := 0; i < conns; i++ {
		go b.work(s.http.Apart())
	}
	go func() { // a stop wakes whoever waits, and each second Read
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-tick.C:
			}
			b.mu.Lock()
			b.cond.Broadcast()
			b.mu.Unlock()
		}
	}()
	return b
}

// work claims blocks and fetches them, while there are some within reach.
func (b *rangedBody) work(lane *outbound.Client) {
	defer lane.CloseIdle()
	for {
		i, ok := b.claim()
		if !ok {
			return
		}
		b.fetchBlock(lane, i)
	}
}

// claim gives the next block to fetch, those handed back first, once the
// server's gate lets one more request through. False: the worker has left,
// there is nothing more for it.
func (b *rangedBody) claim() (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for {
		if b.ctx.Err() != nil || (b.claimed >= b.blocks && len(b.back) == 0) {
			b.alive--
			b.cond.Broadcast()
			return 0, false
		}
		if (len(b.back) > 0 || b.claimed < min(b.next+parallelAhead, b.blocks)) &&
			!time.Now().Before(b.notBefore) && b.gate.take(b.open, b.conns) {
			b.open++
			if len(b.back) > 0 {
				i := slices.Min(b.back)
				b.back = slices.DeleteFunc(b.back, func(j int) bool { return j == i })
				return i, true
			}
			b.claimed++
			return b.claimed - 1, true
		}
		b.cond.Wait() // a block handed on or back, a request over, or the next second
	}
}

// fetchBlock asks for block i, a few times. One the server refuses as one
// request too many is handed back: asked again at once beside the others, it
// would get them refused in turn until the download failed (2026-12-12).
func (b *rangedBody) fetchBlock(lane *outbound.Client, i int) {
	start := b.from + int64(i)*parallelBlock
	end := min(start+parallelBlock, b.total) - 1
	var last error
	for try := 0; try < parallelTries; try++ {
		if try > 0 {
			select {
			case <-b.ctx.Done():
				last = b.ctx.Err()
			case <-time.After(time.Duration(try) * time.Second):
			}
			if b.ctx.Err() != nil {
				break
			}
		}
		data, err := b.get(lane, start, end)
		if err == nil {
			b.gate.done()
			b.mu.Lock()
			b.open--
			b.turned, b.got[i] = 0, data
			b.cond.Broadcast()
			b.mu.Unlock()
			return
		}
		var no *refusedError
		if errors.As(err, &no) {
			b.wasRefused(i, no)
			return
		}
		last = err
	}
	b.gate.done()
	b.mu.Lock()
	b.open--
	b.failed[i] = last
	b.cond.Broadcast()
	b.mu.Unlock()
}

// wasRefused hands block i back. While this download has others under way,
// they go on and nothing is lost. When it was its only one, it waits: a few
// times when nothing else comes from that server (the refusal is then about
// the link), longer while another download holds what the server gives.
func (b *rangedBody) wasRefused(i int, no *refusedError) {
	others, limit := b.gate.refused()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open--
	if b.open == 0 {
		b.turned++
		tries, wait := parallelTries, time.Duration(b.turned)*time.Second
		if others > 0 {
			tries, wait = sharedTries, 3*wait
		}
		if b.turned >= tries {
			b.failed[i] = no
			b.cond.Broadcast()
			return
		}
		b.notBefore = time.Now().Add(max(wait, min(no.after, retryAfterMax)))
	}
	b.back = append(b.back, i)
	b.cond.Broadcast()
	if b.ctx.Err() == nil {
		b.s.log.Info("download: the server refused one more connection", slog.Int("status", no.status), slog.String("proto", no.proto),
			slog.Int("retry_after_s", int(no.after.Seconds())), slog.Int("open", others+1), slog.Int("kept", limit))
	}
}

// refusedError is an answer that says: too many at once.
type refusedError struct {
	status int
	proto  string
	after  time.Duration // its Retry-After, 0 without one
}

func (e *refusedError) Error() string { return fmt.Sprintf("HTTP %d", e.status) }

// retryAfter reads the header, in seconds or as a date.
func retryAfter(h string) time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(h)); err == nil {
		return time.Duration(min(max(n, 0), 86400)) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

// get fetches start..end inclusive. A refusedError: the server said too many.
func (b *rangedBody) get(lane *outbound.Client, start, end int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, b.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Range", "bytes="+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10))
	resp, err := lane.Do(b.ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return nil, &refusedError{resp.StatusCode, resp.Proto, retryAfter(resp.Header.Get("Retry-After"))}
	default:
		return nil, fmt.Errorf("HTTP %d for a range", resp.StatusCode)
	}
	if cr := resp.Header.Get("Content-Range"); !strings.HasPrefix(cr, "bytes "+strconv.FormatInt(start, 10)+"-") {
		return nil, fmt.Errorf("range %q for %d", cr, start)
	}
	data := make([]byte, end-start+1)
	// Held back while it is read, not once the block is here: what waits in
	// memory has already taken the line.
	for at := 0; at < len(data); {
		n, err := resp.Body.Read(data[at:min(at+parallelRead, len(data))])
		at += n
		if n > 0 {
			b.received.Add(int64(n))
			b.s.holdBack(b.ctx, b.id, n)
		}
		if err != nil && at < len(data) {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	if err := b.ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

// Read hands the blocks on in order. It returns nothing after a second without
// a whole one, so that a slow download still says how it does.
func (b *rangedBody) Read(p []byte) (int, error) {
	if len(b.cur) == 0 {
		asked := time.Now()
		b.mu.Lock()
		for {
			if b.next >= b.blocks {
				b.mu.Unlock()
				return 0, io.EOF
			}
			if data, ok := b.got[b.next]; ok {
				delete(b.got, b.next)
				b.cur = data
				b.next++
				b.cond.Broadcast() // room for one more ahead
				break
			}
			if err, ok := b.failed[b.next]; ok {
				b.mu.Unlock()
				return 0, err
			}
			if err := b.ctx.Err(); err != nil {
				b.mu.Unlock()
				return 0, err
			}
			if b.alive == 0 {
				b.mu.Unlock()
				return 0, errors.New("download: no connection left")
			}
			if time.Since(asked) >= time.Second {
				b.mu.Unlock()
				return 0, nil
			}
			b.cond.Wait()
		}
		b.mu.Unlock()
	}
	n := copy(p, b.cur)
	b.cur = b.cur[n:]
	return n, nil
}

// Close stops the connections.
func (b *rangedBody) Close() error {
	b.cancel()
	b.s.bodies.CompareAndDelete(b.id, b)
	b.gate.leave()
	return nil
}

// connections a download may open.
func (s *Service) connections() int {
	if s.o.Connections <= 0 {
		return 4
	}
	return s.o.Connections
}

// receivedOf is what a running download holds, blocks under way included: the
// file only grows by whole blocks, and a slow one would stay at 0 for minutes.
func (s *Service) receivedOf(d Download) int64 {
	if b, ok := s.bodies.Load(d.ID); ok {
		b := b.(*rangedBody)
		return max(d.BytesDone, min(b.from+b.received.Load(), b.total))
	}
	return d.BytesDone
}

// sourceLimit is how many connections the server of a running download takes
// at once, when it refused more; 0 otherwise.
func (s *Service) sourceLimit(download id.ID) int {
	if b, ok := s.bodies.Load(download); ok {
		return b.(*rangedBody).gate.known()
	}
	return 0
}
