package livetv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

/*
 * A channel from the Internet (IPTV) is fetched by the server, not by FFmpeg
 * (audit V1, zone 12.4). FFmpeg used to open the http(s) address itself, so it
 * ran with the network: on a machine without Landlock (the Pixel 6), a crafted
 * stream exploiting a decoder could have read the database and sent it away.
 * Now the server reads the stream, a progressive one (MPEG-TS over HTTP) as it
 * comes, an HLS one segment after segment (hls.go), and copies the bytes into
 * FFmpeg's standard input. FFmpeg then needs no network: it is confined like
 * the engines that read files (the media service, or Landlock without --net).
 *
 * Every request goes through the playlist's address policy (PublicHTTPClient),
 * the variant, segment and key addresses included: before, only the channel's
 * own address was checked, and FFmpeg followed whatever it named.
 */

// feedUserAgent is what FFmpeg sent (libavformat's name): IPTV servers that
// filter players by it keep answering.
const feedUserAgent = "Lavf/61.7.100"

// Bounds of what a source may send.
const (
	maxHLSBytes     = 2 << 20  // an HLS playlist
	maxSegmentBytes = 64 << 20 // one HLS segment: 10 s of 4K at 50 Mbit/s
	maxInitBytes    = 4 << 20  // an fMP4 init segment (EXT-X-MAP)
	maxSegmentFails = 10       // HLS segments lost in a row before giving up
)

// feedLimits are the delays of a fetch (shorter in tests).
type feedLimits struct {
	// Stall: no byte for this long drops the connection.
	Stall time.Duration
	// Segment bounds the download of one HLS segment.
	Segment time.Duration
	// NoProgress: an HLS stream without a new segment for this long (or for
	// four target durations, whichever is longer) has ended.
	NoProgress time.Duration
	// Retry are the waits before reconnecting a progressive stream, as
	// FFmpeg's -reconnect did (it waited up to 5 s).
	Retry []time.Duration
}

var defaultFeedLimits = feedLimits{
	Stall:      20 * time.Second,
	Segment:    2 * time.Minute,
	NoProgress: 30 * time.Second,
	Retry:      []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second},
}

// Errors of a fetch. Their messages hold no address (it may hold an account).
var (
	errSourceStalled = errors.New("livetv: the source sends nothing")
	errSourceTooBig  = errors.New("livetv: the source sent more than allowed")
)

// statusError is an HTTP answer other than success.
type statusError struct{ code int }

func (e statusError) Error() string {
	return fmt.Sprintf("livetv: the source answered HTTP %d", e.code)
}

// permanent: asking again changes nothing (a 4xx other than 408 and 429).
func (e statusError) permanent() bool {
	return e.code >= 400 && e.code < 500 && e.code != http.StatusRequestTimeout && e.code != http.StatusTooManyRequests
}

// pipeError: FFmpeg stopped reading. The fetch ends there.
type pipeError struct{ err error }

func (e pipeError) Error() string { return "livetv: ffmpeg's input closed: " + e.err.Error() }
func (e pipeError) Unwrap() error { return e.err }

// feeder fetches one source for one FFmpeg.
type feeder struct {
	client *http.Client
	limits feedLimits
}

func newFeeder(allowLocal bool) *feeder {
	return &feeder{client: PublicHTTPClient(0, allowLocal), limits: defaultFeedLimits}
}

// run copies the source at src into w until the source ends, fails, or ctx
// is done.
func (f *feeder) run(ctx context.Context, src string, w io.Writer) error {
	resp, err := f.get(ctx, src, nil, f.limits.Stall)
	if err != nil {
		return err
	}
	br := bufio.NewReaderSize(resp.Body, 64<<10)
	head, _ := br.Peek(16)
	if isHLS(resp.Header.Get("Content-Type"), head) {
		body, err := readBounded(br, maxHLSBytes)
		final := resp.Request.URL
		resp.Body.Close()
		if err != nil {
			return err
		}
		return f.hls(ctx, src, final, body, w)
	}
	return f.progressive(ctx, src, resp, br, w)
}

// isHLS tells an HLS playlist from a stream: by its type, or by its first
// line when the server gives none that is useful.
func isHLS(contentType string, head []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "mpegurl") {
		return true
	}
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	return bytes.HasPrefix(bytes.TrimLeft(head, " \t\r\n"), []byte("#EXTM3U"))
}

// progressive copies a stream as it comes. A connection lost on the way is
// opened again, a few times in a row at most, where it stopped when the
// server allows (a file of known size), else from where the server is (a live
// stream); the end of the stream ends the copy (FFmpeg then finishes its output).
func (f *feeder) progressive(ctx context.Context, src string, resp *http.Response, r io.Reader, w io.Writer) error {
	buf := make([]byte, 64<<10)
	fails := 0
	var last error
	var done int64 // bytes written
	size := int64(-1)
	if resp.Header.Get("Accept-Ranges") == "bytes" && resp.ContentLength > 0 {
		size = resp.ContentLength
	}
	for {
		if resp != nil {
			opened := time.Now()
			got, err := copyStream(w, r, buf)
			done += got
			resp.Body.Close()
			resp = nil
			var pe pipeError
			switch {
			case errors.As(err, &pe):
				return err
			case err == nil:
				return nil // the source ended its stream
			case ctx.Err() != nil:
				return ctx.Err()
			}
			// A connection that carried the stream a while counts as a success:
			// one that gives a few bytes and stalls each time does not.
			if got >= 1<<20 || time.Since(opened) >= time.Minute {
				fails = 0
			}
			last = err
		}
		if fails >= len(f.limits.Retry) {
			return fmt.Errorf("livetv: source lost: %w", last)
		}
		if err := sleep(ctx, f.limits.Retry[fails]); err != nil {
			return err
		}
		fails++
		var rng *byteRange
		if size > done {
			rng = &byteRange{offset: done, length: size - done}
		}
		var err error
		resp, err = f.get(ctx, src, rng, f.limits.Stall)
		var se statusError
		if errors.As(err, &se) && se.permanent() {
			return err
		}
		if err == nil && rng != nil && resp.StatusCode == http.StatusOK {
			// The range was not honoured this time: skip what FFmpeg has had.
			_, err = io.CopyN(io.Discard, resp.Body, done)
			if err != nil {
				resp.Body.Close()
				resp = nil
			}
		}
		if err != nil {
			last = err
			continue
		}
		r = resp.Body
	}
}

// copyStream copies r into w until r ends (nil) or fails. A failure to write
// is a pipeError.
func copyStream(w io.Writer, r io.Reader, buf []byte) (int64, error) {
	var total int64
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return total, pipeError{err}
			}
			total += int64(n)
		}
		if rerr == io.EOF {
			return total, nil
		}
		if rerr != nil {
			return total, rerr
		}
	}
}

// byteRange is a part of a resource (HLS EXT-X-BYTERANGE).
type byteRange struct{ offset, length int64 }

// get asks for u (or a part of it). The body is dropped when nothing comes
// for stall; the caller closes it.
func (f *feeder) get(ctx context.Context, u string, rng *byteRange, stall time.Duration) (*http.Response, error) {
	rctx, cancel := context.WithCancel(ctx)
	stalled := time.AfterFunc(stall, cancel)
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, u, nil)
	if err != nil {
		stalled.Stop()
		cancel()
		return nil, errors.New("livetv: invalid source address")
	}
	req.Header.Set("User-Agent", feedUserAgent)
	req.Header.Set("Accept", "*/*")
	if rng != nil {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", rng.offset, rng.offset+rng.length-1))
	}
	resp, err := f.client.Do(req)
	if err != nil {
		stopped := !stalled.Stop()
		cancel()
		if stopped && ctx.Err() == nil {
			return nil, errSourceStalled
		}
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		resp.Body.Close()
		stalled.Stop()
		cancel()
		return nil, statusError{resp.StatusCode}
	}
	if !stalled.Stop() && ctx.Err() == nil {
		resp.Body.Close() // fired just as the answer came
		cancel()
		return nil, errSourceStalled
	}
	resp.Body = &stallBody{ReadCloser: resp.Body, timer: stalled, stall: stall, cancel: cancel, parent: ctx}
	return resp, nil
}

// stallBody drops a body that sends nothing for a while.
type stallBody struct {
	io.ReadCloser
	timer  *time.Timer
	stall  time.Duration
	cancel context.CancelFunc
	parent context.Context
}

// Read: the delay runs only while waiting for the source, not while the
// caller writes what came into FFmpeg's pipe (a slow FFmpeg is no stall).
func (b *stallBody) Read(p []byte) (int, error) {
	b.timer.Reset(b.stall)
	n, err := b.ReadCloser.Read(p)
	b.timer.Stop()
	if err != nil && err != io.EOF && b.parent.Err() == nil && errors.Is(err, context.Canceled) {
		return n, errSourceStalled
	}
	return n, err
}

func (b *stallBody) Close() error {
	b.timer.Stop()
	b.cancel()
	return b.ReadCloser.Close()
}

// fetch reads a whole resource of at most max bytes, within limit.
func (f *feeder) fetch(ctx context.Context, u string, rng *byteRange, max int64, limit time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	resp, err := f.get(ctx, u, rng, f.limits.Stall)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := readBounded(resp.Body, max)
	if err != nil {
		return nil, err
	}
	// A server that ignores Range sends the whole resource.
	if rng != nil && resp.StatusCode == http.StatusOK {
		if rng.offset+rng.length > int64(len(data)) {
			return nil, errors.New("livetv: byte range beyond the resource")
		}
		data = data[rng.offset : rng.offset+rng.length]
	}
	return data, nil
}

// readBounded reads r to its end, refusing more than max bytes.
func readBounded(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errSourceTooBig
	}
	return data, nil
}

// sleep waits d, or less if ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// resolve gives ref relative to base, http(s) only.
func resolve(base *url.URL, ref string) (string, error) {
	r, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return "", errors.New("livetv: invalid address in the playlist")
	}
	u := base.ResolveReference(r)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("livetv: the playlist names an address that is not http(s)")
	}
	return u.String(), nil
}
