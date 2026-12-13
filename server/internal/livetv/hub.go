package livetv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Runner starts the process that turns a source stream into HLS files in a
// directory. The FFmpeg runner is the real one; tests use a fake.
type Runner interface {
	Start(ctx context.Context, spec StreamSpec) (Process, error)
}

// StreamSpec is a typed plan: no free-form arguments reach the command line.
type StreamSpec struct {
	InputURL string // rtsp://… on the box, validated at import; or an IPTV http(s) stream
	Dir      string // working directory; outputs index.m3u8 and segN.ts
	Encoder  string // H.264 encoder for sources that need re-encoding
	// AllowLocal lets the server's fetch of an http(s) stream reach the local
	// network (a playlist the admin allowed, a module's tuner): every request,
	// variants, segments and keys included. Otherwise public addresses only.
	AllowLocal bool
}

// Process is a running repackager.
type Process interface {
	// Done is closed when the process has exited.
	Done() <-chan struct{}
	// Err returns why it exited (after Done), with a short diagnostic.
	Err() error
	// Stop asks it to end and waits for it.
	Stop()
}

// zapGrace: how long a stream may go unfetched before a new channel of the
// same source may take its place.
const zapGrace = 5 * time.Second

// PlaylistName is the HLS playlist file; segments match segmentPattern.
const PlaylistName = "index.m3u8"

var streamFile = regexp.MustCompile(`^(index\.m3u8|seg\d{1,6}\.ts)$`)

// ValidStreamFile reports whether name may be served from a stream dir.
func ValidStreamFile(name string) bool { return streamFile.MatchString(name) }

// Hub runs live streams: at most Max at once (the box's multiposte limit),
// shared by every viewer of the same channel and quality, stopped when no
// one has fetched from them for Idle.
type Hub struct {
	root   string
	runner Runner
	log    *slog.Logger
	now    func() time.Time

	// Idle is how long a stream lives without requests. Default 45 s.
	Idle time.Duration
	// StartTimeout bounds the wait for the first playlist. Default 20 s.
	StartTimeout time.Duration
	// Silent is how long a started stream of the box may write nothing.
	// Default 30 s: fifteen of its 2 s segments. FFmpeg reads the box's RTP
	// itself and waits for good when it stops coming; every viewer then found
	// the same dead stream, held by their own requests. Not for an IPTV
	// channel: its feed has its own limits (feedLimits), up to minutes for a
	// playlist of long segments, and ends the stream itself.
	Silent time.Duration

	mu      sync.Mutex
	max     int
	streams map[string]*stream
	opened  int // streams started so far: each has a folder of its own
	closed  bool
	stopBg  context.CancelFunc
	bgDone  chan struct{}
}

type stream struct {
	key      string
	group    string // the source whose simultaneous streams are limited
	dir      string
	proc     Process
	ready    chan struct{} // closed once the playlist exists or start failed
	err      error         // start failure, set before ready closes
	lastUsed time.Time
	// fromBox: FFmpeg reads it from the box (Hub.Silent); written, its
	// playlist's last date, and wrote, when that was seen to change.
	fromBox        bool
	written, wrote time.Time
}

// NewHub prepares root (removing streams left by a previous run: their
// processes died with it) and starts the idle reaper.
func NewHub(root string, runner Runner, max int, log *slog.Logger) (*Hub, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if err := os.RemoveAll(root); err != nil {
		return nil, fmt.Errorf("livetv: clean stream dir: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("livetv: stream dir: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &Hub{
		root: root, runner: runner, log: log, now: time.Now,
		Idle: 45 * time.Second, StartTimeout: 20 * time.Second, Silent: 30 * time.Second,
		max: max, streams: map[string]*stream{}, stopBg: cancel, bgDone: make(chan struct{}),
	}
	go h.reap(ctx)
	return h, nil
}

// SetMax changes the simultaneous stream limit (running streams continue).
func (h *Hub) SetMax(n int) {
	h.mu.Lock()
	h.max = n
	h.mu.Unlock()
}

// Active returns the number of running streams.
func (h *Hub) Active() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.streams)
}

// maxLiveStreams bounds the processes of all sources together: a playlist may
// set no limit of its own, and may list thousands of channels.
const maxLiveStreams = 8

// roomForOneMore applies maxLiveStreams, releasing a stream left by a zap if
// needed. It runs with h.mu held.
func (h *Hub) roomForOneMore() bool {
	if len(h.streams) < maxLiveStreams {
		return true
	}
	var stale *stream
	for _, o := range h.streams {
		select {
		case <-o.ready:
			if h.now().Sub(o.lastUsed) > zapGrace && (stale == nil || o.lastUsed.Before(stale.lastUsed)) {
				stale = o
			}
		default:
		}
	}
	if stale == nil {
		return false
	}
	delete(h.streams, stale.key)
	h.log.Info("live stream released for a new channel", slog.String("stream", stale.key))
	go h.stop(stale)
	return true
}

// streamURLs matches addresses in ffmpeg's messages: those of a playlist often
// hold an account and its password.
var streamURLs = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://\S+`)

func safeError(err error) string {
	if err == nil {
		return ""
	}
	return streamURLs.ReplaceAllString(err.Error(), "<url>")
}

// Open makes sure the stream key is running from inputURL and waits until
// its playlist exists. key must be a safe file name (an encoded
// channel ID plus quality).
func (h *Hub) Open(ctx context.Context, key, inputURL string) error {
	return h.OpenIn(ctx, key, inputURL, hubGroupFreebox, -1)
}

// OpenIn is Open for a stream of a given source: max limits the streams of
// that source running at once (-1: the hub's own limit, 0: none).
func (h *Hub) OpenIn(ctx context.Context, key, inputURL, group string, max int) error {
	return h.OpenSpec(ctx, key, StreamSpec{InputURL: inputURL}, group, max)
}

// OpenSpec is OpenIn with the whole plan of the stream (its Dir is the hub's).
func (h *Hub) OpenSpec(ctx context.Context, key string, spec StreamSpec, group string, max int) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return ErrTVUnavailable
	}
	s, ok := h.streams[key]
	if !ok {
		if max < 0 {
			max = h.max
		}
		running := 0
		var stale *stream
		for _, o := range h.streams {
			if o.group != group {
				continue
			}
			running++
			// A stream nobody fetched for a few seconds was left by a zap:
			// players poll every few seconds while they watch.
			select {
			case <-o.ready:
				if h.now().Sub(o.lastUsed) > zapGrace && (stale == nil || o.lastUsed.Before(stale.lastUsed)) {
					stale = o
				}
			default:
			}
		}
		if max > 0 && running >= max && stale != nil {
			delete(h.streams, stale.key)
			h.log.InfoContext(ctx, "live stream released for a new channel", slog.String("stream", stale.key))
			go h.stop(stale)
			running--
		}
		if max > 0 && running >= max {
			h.mu.Unlock()
			return ErrTunerBusy
		}
		if !h.roomForOneMore() {
			h.mu.Unlock()
			return ErrTunerBusy
		}
		// A folder of its own: the same channel's stream before this one may
		// still be ending, and removes its folder once it has.
		h.opened++
		s = &stream{key: key, group: group, dir: filepath.Join(h.root, key+"."+strconv.Itoa(h.opened)), fromBox: strings.HasPrefix(spec.InputURL, "rtsp:"), ready: make(chan struct{}), lastUsed: h.now()}
		h.streams[key] = s
		go h.start(s, spec)
	}
	s.lastUsed = h.now()
	h.mu.Unlock()

	select {
	case <-s.ready:
		return s.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hub) start(s *stream, spec StreamSpec) {
	fail := func(err error) {
		h.mu.Lock()
		if h.streams[s.key] == s {
			delete(h.streams, s.key)
		}
		h.mu.Unlock()
		s.err = err
		close(s.ready)
		_ = os.RemoveAll(s.dir)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		fail(err)
		return
	}
	spec.Dir = s.dir
	proc, err := h.runner.Start(context.Background(), spec)
	if err != nil {
		h.log.Warn("live stream did not start", slog.String("stream", s.key), slog.Any("error", err))
		fail(ErrStreamFailed)
		return
	}
	h.mu.Lock()
	s.proc = proc
	h.mu.Unlock()

	deadline := time.NewTimer(h.StartTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(filepath.Join(s.dir, PlaylistName)); err == nil {
			close(s.ready)
			go h.watch(s)
			return
		}
		select {
		case <-proc.Done():
			h.log.Warn("live stream ended before its first segment", slog.String("stream", s.key), slog.String("error", safeError(proc.Err())))
			fail(ErrStreamFailed)
			return
		case <-deadline.C:
			proc.Stop()
			h.log.Warn("live stream start timed out: no data from the source (firewall?)", slog.String("stream", s.key))
			fail(ErrStreamNoData)
			return
		case <-tick.C:
		}
	}
}

// watch removes a stream whose process exits on its own.
func (h *Hub) watch(s *stream) {
	<-s.proc.Done()
	h.mu.Lock()
	if h.streams[s.key] == s {
		delete(h.streams, s.key)
		h.log.Info("live stream ended", slog.String("stream", s.key), slog.String("error", safeError(s.proc.Err())))
	}
	h.mu.Unlock()
	_ = os.RemoveAll(s.dir)
}

// File opens a file of a running stream and counts as activity.
func (h *Hub) File(key, name string) (*os.File, error) {
	if !ValidStreamFile(name) {
		return nil, ErrNotFound
	}
	h.mu.Lock()
	s, ok := h.streams[key]
	if ok {
		s.lastUsed = h.now()
	}
	h.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	select {
	case <-s.ready:
		if s.err != nil {
			return nil, s.err
		}
	default:
		return nil, ErrNotFound
	}
	f, err := os.Open(filepath.Join(s.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// StopWhere ends the streams of the matching groups (a source switched off).
func (h *Hub) StopWhere(match func(group string) bool) {
	h.mu.Lock()
	var gone []*stream
	for k, s := range h.streams {
		if match(s.group) {
			gone = append(gone, s)
			delete(h.streams, k)
		}
	}
	h.mu.Unlock()
	for _, s := range gone {
		h.stop(s)
	}
}

// StopKey ends one stream, when it runs.
func (h *Hub) StopKey(key string) {
	h.mu.Lock()
	s, ok := h.streams[key]
	delete(h.streams, key)
	h.mu.Unlock()
	if ok {
		h.stop(s)
	}
}

// StopAll ends every stream (unpairing, shutdown).
func (h *Hub) StopAll() {
	h.mu.Lock()
	all := make([]*stream, 0, len(h.streams))
	for _, s := range h.streams {
		all = append(all, s)
	}
	h.streams = map[string]*stream{}
	h.mu.Unlock()
	for _, s := range all {
		h.stop(s)
	}
}

func (h *Hub) stop(s *stream) {
	<-s.ready
	if s.proc != nil {
		s.proc.Stop()
	}
	_ = os.RemoveAll(s.dir)
}

// Close stops every stream and the reaper.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.stopBg()
	<-h.bgDone
	h.StopAll()
}

func (h *Hub) reap(ctx context.Context) {
	defer close(h.bgDone)
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.reapOnce()
		}
	}
}

func (h *Hub) reapOnce() {
	now := h.now()
	var idle, silent []*stream
	h.mu.Lock()
	for k, s := range h.streams {
		select {
		case <-s.ready:
		default:
			continue // still starting
		}
		if now.Sub(s.lastUsed) > h.Idle {
			idle = append(idle, s)
			delete(h.streams, k)
		} else if s.silentFor(now) > h.Silent {
			silent = append(silent, s)
			delete(h.streams, k)
		}
	}
	h.mu.Unlock()
	for _, s := range idle {
		h.log.Info("live stream idle, stopping", slog.String("stream", s.key))
		h.stop(s)
	}
	for _, s := range silent {
		h.log.Warn("live stream silent, stopping: nothing comes from the box any more", slog.String("stream", s.key))
		h.stop(s)
	}
}

// silentFor is how long a started stream of the box has written nothing, 0
// for another. Its playlist is written again with each segment; its date is
// only compared with the one before, never with the clock. Called under mu.
func (s *stream) silentFor(now time.Time) time.Duration {
	if !s.fromBox {
		return 0
	}
	var at time.Time
	if st, err := os.Stat(filepath.Join(s.dir, PlaylistName)); err == nil {
		at = st.ModTime()
	}
	if s.wrote.IsZero() || !at.Equal(s.written) {
		s.written, s.wrote = at, now
	}
	return now.Sub(s.wrote)
}
