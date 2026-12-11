package workerapi

// Conversions during playback on a remote worker (ADR 0020, step 3d).
//
// A worker with FFmpeg offers its first conversion chain to the coordinator.
// The coordinator shows it to playback as one chain more, planned for that
// worker's card: a playback goes there when it gives a better picture than
// this server's chains, or when they are full. The worker never takes
// connections: it keeps asking the coordinator what to do (poll, held until
// there is something or 2 s), runs the conversion with its own
// transcoding.Manager, and sends each segment as it is made. The coordinator
// keeps them in a folder of its own and serves them to the player itself,
// with the playback token it checks: the player talks to the coordinator
// alone.
//
// A worker that stops asking for 8 s is gone. Its conversions go on from the
// last segment the coordinator holds, on another chain (this server's, or
// another worker's), in the same playlist: the player sees a discontinuity,
// as when "never pause" lowers the picture's size, and goes on playing.

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/sharedfile"
	"protoflix/server/internal/transcoding"
)

const (
	// PlayChainPrefix starts the name of a worker's chain: worker:<id>.
	PlayChainPrefix = "worker:"
	// playPollWait: a poll waits this long at most for something to do.
	playPollWait = 2 * time.Second
	// playLost: a worker that has not asked for this long is gone.
	playLost = 8 * time.Second
	// playFileMax bounds one file a worker sends (a segment of 6 s of 4K at
	// 120 Mb/s is 90 MB); playSessionMax, all the files of one session, as
	// the Manager's own budget (Options.MaxRunBytes).
	playFileMax    = 256 << 20
	playSessionMax = 40 << 30
	// playFirstOutput: how long a start waits for its first segment here,
	// encoding included (the Manager waits 3 × 30 s on the worker).
	playFirstOutput = 100 * time.Second
)

// PlayChain is the chain a worker offers, as it stands.
type PlayChain struct {
	Hardware   transcoding.Hardware `json:"hardware"`
	Kind       string               `json:"kind"`
	Label      string               `json:"label"`
	Integrated bool                 `json:"integrated,omitempty"`
	Room       float64              `json:"room"`
	MaxRuns    int                  `json:"max_runs"`
	Load       float64              `json:"load"`
	Runs       int                  `json:"runs"`
}

// PlayPoll is what a worker says each time it asks what to do.
type PlayPoll struct {
	Version string `json:"version"`
	// Roots: the coordinator's source folders this worker sees.
	Roots []string `json:"roots"`
	// Chain: nil while its FFmpeg is not ready, or without one.
	Chain   *PlayChain   `json:"chain,omitempty"`
	Legs    []PlayLeg    `json:"legs,omitempty"`
	Decodes []PlayDecode `json:"decodes,omitempty"`
	// Wait: hold the answer until there is something to do (2 s at most).
	Wait bool `json:"wait"`
}

// PlayLeg is how one of its conversions stands.
type PlayLeg struct {
	Session string           `json:"session"`
	Leg     int64            `json:"leg"`
	Info    transcoding.Info `json:"info"`
}

// PlayDecode answers whether the worker's card decodes a source.
type PlayDecode struct {
	Source transcoding.Source `json:"source"`
	Yes    bool               `json:"yes"`
}

// PlayCommand is something the coordinator asks of a worker.
type PlayCommand struct {
	// Op: start (a conversion, or a seek in it), stop, report (where the
	// player is), decodes (does the card decode this source).
	Op         string              `json:"op"`
	Session    string              `json:"session,omitempty"`
	Leg        int64               `json:"leg,omitempty"`
	Spec       *transcoding.Spec   `json:"spec,omitempty"`
	PositionMs int64               `json:"position_ms,omitempty"`
	Moving     bool                `json:"moving,omitempty"`
	Source     *transcoding.Source `json:"source,omitempty"`
}

// PlayStarted is how a start went on the worker.
type PlayStarted struct {
	// Code: "" when it started; resources_exhausted when it had no room.
	Code    string           `json:"code,omitempty"`
	Message string           `json:"message,omitempty"`
	Info    transcoding.Info `json:"info"`
}

// PlayOptions wire a PlayHub.
type PlayOptions struct {
	// Dir holds what workers send, a folder per session; emptied at start.
	Dir string
	// Version of this server: a worker of another one is offered nothing.
	Version string
	Logger  *slog.Logger
	Now     func() time.Time
}

// PlayHub is the coordinator's side: the workers that offer a chain, and the
// sessions they convert.
type PlayHub struct {
	o PlayOptions

	mu       sync.Mutex
	workers  map[string]*playWorker // by chain name
	sessions map[id.ID]*playSession
	nextLeg  int64
	local    LocalRunner // set by Runner
}

type playWorker struct {
	chain    string // worker:<id>
	name     string
	instance string
	seen     time.Time
	offer    *PlayChain
	roots    []string
	version  string
	cmds     []PlayCommand
	wake     chan struct{}
	decodes  map[transcoding.Source]bool
	asked    map[transcoding.Source]bool
	starting int // starts sent, not yet counted in its Runs
}

// NewPlayHub empties its folder and returns the hub.
func NewPlayHub(o PlayOptions) (*PlayHub, error) {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if err := os.RemoveAll(o.Dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	return &PlayHub{o: o, workers: map[string]*playWorker{}, sessions: map[id.ID]*playSession{}}, nil
}

// online: offering a chain, of this version, heard of lately. Under mu.
func (h *PlayHub) online(w *playWorker) bool {
	return w != nil && w.offer != nil && w.version == h.o.Version && h.o.Now().Sub(w.seen) < playLost
}

func (h *PlayHub) anyOnline() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, w := range h.workers {
		if h.online(w) {
			return true
		}
	}
	return false
}

// send queues a command for a worker and wakes its poll. Under mu. A report
// replaces the one waiting for the same session.
func (w *playWorker) send(c PlayCommand) {
	if c.Op == "report" {
		for i := range w.cmds {
			if w.cmds[i].Op == "report" && w.cmds[i].Session == c.Session {
				w.cmds[i] = c
				return
			}
		}
	}
	w.cmds = append(w.cmds, c)
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// bucket: a source's size rounded up to a common one, so that one answer
// covers many files: a card's limits are maxima, the answer stays true.
func bucket(s transcoding.Source) transcoding.Source {
	for _, b := range [][2]int{{1280, 720}, {1920, 1080}, {2560, 1440}, {3840, 2160}, {4096, 2304}, {7680, 4320}} {
		if s.Width <= b[0] && s.Height <= b[1] {
			s.Width, s.Height = b[0], b[1]
			return s
		}
	}
	return s
}

// decodes: whether a worker's card decodes a source, from its answers. Not
// known yet: no, and it is asked; a title's page plans before its Play
// button (Preview), the answer is there by then.
func (h *PlayHub) decodes(chain string, s transcoding.Source) bool {
	s = bucket(s)
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.workers[chain]
	if w == nil {
		return false
	}
	if yes, ok := w.decodes[s]; ok {
		return yes
	}
	if !w.asked[s] && len(w.asked) < 256 {
		w.asked[s] = true
		w.send(PlayCommand{Op: "decodes", Source: &s})
	}
	return false
}

// Routes adds the playback endpoints to the internal API.
func (h *PlayHub) routes(mux *http.ServeMux, authed func(func(http.ResponseWriter, *http.Request, caller)) http.HandlerFunc) {
	mux.HandleFunc("POST /internal/v1/play/poll", authed(h.poll))
	mux.HandleFunc("POST /internal/v1/play/{session}/{leg}/started", authed(h.started))
	mux.HandleFunc("PUT /internal/v1/play/{session}/{leg}/files/{name}", authed(h.file))
}

func (h *PlayHub) poll(w http.ResponseWriter, r *http.Request, c caller) {
	var p PlayPoll
	if !readJSON(w, r, &p) {
		return
	}
	if len(p.Roots) > 256 || len(p.Legs) > 64 || len(p.Decodes) > 256 || len(p.Version) > 64 {
		writeErr(w, http.StatusBadRequest, "too_long")
		return
	}
	chain := PlayChainPrefix + c.worker.ID.String()
	now := h.o.Now()
	h.mu.Lock()
	wk := h.workers[chain]
	if wk == nil {
		wk = &playWorker{chain: chain, wake: make(chan struct{}, 1), decodes: map[transcoding.Source]bool{}, asked: map[transcoding.Source]bool{}}
		h.workers[chain] = wk
	}
	if wk.instance != c.info.ID {
		if wk.instance != "" {
			// Another process of this worker: what the last one ran is gone.
			h.o.Logger.InfoContext(r.Context(), "playback worker restarted", slog.String("worker", c.worker.Name))
		}
		wk.instance, wk.cmds, wk.decodes, wk.asked = c.info.ID, nil, map[transcoding.Source]bool{}, map[transcoding.Source]bool{}
	}
	if p.Version != h.o.Version && wk.version != p.Version {
		h.o.Logger.WarnContext(r.Context(), "playback worker of another version: offered nothing until it updates", slog.String("worker", c.worker.Name),
			slog.String("version", p.Version), slog.String("coordinator", h.o.Version))
	}
	wasOnline := h.online(wk)
	wk.name, wk.seen, wk.offer, wk.roots, wk.version = c.worker.Name, now, p.Chain, p.Roots, p.Version
	if !wasOnline && h.online(wk) {
		h.o.Logger.Info("playback worker ready", slog.String("worker", wk.name), slog.String("encoder", p.Chain.Hardware.Encoder),
			slog.String("label", p.Chain.Label))
	}
	wk.starting = 0
	for _, d := range p.Decodes {
		wk.decodes[bucket(d.Source)] = d.Yes
	}
	for _, l := range p.Legs {
		if s, lg := h.legOf(l.Session, l.Leg); lg != nil && lg.worker == chain {
			lg.info, lg.known = l.Info, true
			_ = s
		}
	}
	cmds := wk.cmds
	wk.cmds = nil
	h.mu.Unlock()
	if len(cmds) == 0 && p.Wait {
		t := time.NewTimer(playPollWait)
		select {
		case <-wk.wake:
		case <-t.C:
		case <-r.Context().Done():
		}
		t.Stop()
		h.mu.Lock()
		if wk.instance == c.info.ID {
			cmds, wk.cmds = wk.cmds, nil
		}
		h.mu.Unlock()
	}
	if cmds == nil {
		cmds = []PlayCommand{}
	}
	writeJSON(w, http.StatusOK, cmds)
}

// legOf finds a leg by its session and number. Under mu.
func (h *PlayHub) legOf(session string, leg int64) (*playSession, *playLeg) {
	sid, err := id.Decode(id.Session, session)
	if err != nil {
		return nil, nil
	}
	s := h.sessions[sid]
	if s == nil {
		return nil, nil
	}
	for _, l := range s.legs {
		if l.id == leg {
			return s, l
		}
	}
	return s, nil
}

func (h *PlayHub) started(w http.ResponseWriter, r *http.Request, c caller) {
	var st PlayStarted
	if !readJSON(w, r, &st) {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("leg"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_leg")
		return
	}
	h.mu.Lock()
	_, lg := h.legOf(r.PathValue("session"), n)
	if lg == nil || lg.worker != PlayChainPrefix+c.worker.ID.String() {
		h.mu.Unlock()
		writeErr(w, http.StatusGone, "gone")
		return
	}
	if st.Code == "" {
		lg.info, lg.known = st.Info, true
	}
	h.mu.Unlock()
	lg.result(st)
	w.WriteHeader(http.StatusNoContent)
}

// served: the names a session's folder holds, as the Manager's (File).
var served = regexp.MustCompile(`^(index\.m3u8|init[0-9]{0,3}\.mp4|seg[0-9]{1,6}\.m4s)$`)

func (h *PlayHub) file(w http.ResponseWriter, r *http.Request, c caller) {
	name := r.PathValue("name")
	n, err := strconv.ParseInt(r.PathValue("leg"), 10, 64)
	if err != nil || !served.MatchString(name) {
		writeErr(w, http.StatusBadRequest, "bad_name")
		return
	}
	if r.ContentLength < 0 || r.ContentLength > playFileMax {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	}
	h.mu.Lock()
	s, lg := h.legOf(r.PathValue("session"), n)
	if lg == nil || lg.worker != PlayChainPrefix+c.worker.ID.String() || s.current() != lg || lg.dead {
		h.mu.Unlock()
		writeErr(w, http.StatusGone, "gone") // stopped, sought elsewhere, or given to another chain
		return
	}
	if s.bytes+r.ContentLength > playSessionMax {
		h.mu.Unlock()
		writeErr(w, http.StatusInsufficientStorage, "session_full")
		return
	}
	s.bytes += r.ContentLength
	dir := s.dir
	h.mu.Unlock()
	if name == transcoding.PlaylistName {
		if r.ContentLength > 4<<20 {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large")
			return
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, r.ContentLength))
		if err != nil || int64(len(b)) != r.ContentLength {
			writeErr(w, http.StatusBadRequest, "short_body")
			return
		}
		h.mu.Lock()
		if s.current() == lg && !lg.dead {
			lg.playlist = b
			h.rebuild(s)
		}
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	target := name
	if segNumber(name) < 0 {
		// Init segments are named by the coordinator: each leg numbers its own.
		h.mu.Lock()
		target = s.initName(lg, name)
		h.mu.Unlock()
		if target == "" {
			writeErr(w, http.StatusBadRequest, "too_many_inits")
			return
		}
	} else if segNumber(name) < lg.first {
		writeErr(w, http.StatusBadRequest, "bad_name")
		return
	}
	if err := writeFrom(filepath.Join(dir, target), r.Body, r.ContentLength); err != nil {
		h.o.Logger.WarnContext(r.Context(), "playback worker file not kept", slog.String("name", name), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	h.mu.Lock()
	if s.dir == dir {
		s.files[target] = true
	}
	h.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// writeFrom writes a file whole or not at all: a player may ask for it any time.
func writeFrom(path string, r io.Reader, n int64) error {
	tmp := path + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	got, err := io.Copy(f, io.LimitReader(r, n))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && got != n {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return sharedfile.Rename(tmp, path)
}

// copyFile puts a local run's file in the session's folder, linked when the
// two folders share a disk.
func copyFile(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	f, err := sharedfile.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return writeFrom(dst, f, st.Size())
}

var errNoWorker = errors.New("workerapi: the worker is gone")
