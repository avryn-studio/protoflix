package federation

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

// RootPrefix starts the root of a source received on a link:
// federation:<link hex>:<library over there, hex>.
const RootPrefix = "federation:"

// SourceRoot is the root of a received library's source.
func SourceRoot(linkID, remoteLib id.ID) string {
	return RootPrefix + hex.EncodeToString(linkID.Bytes()) + ":" + hex.EncodeToString(remoteLib.Bytes())
}

func linkOfRoot(root string) (id.ID, bool) {
	rest, ok := strings.CutPrefix(root, RootPrefix)
	if !ok {
		return id.ID{}, false
	}
	h, _, _ := strings.Cut(rest, ":")
	b, err := hex.DecodeString(h)
	if err != nil {
		return id.ID{}, false
	}
	l, err := id.FromBytes(b)
	return l, err == nil
}

// remotePlayer is the receiving side of playback: sessions of this server on
// titles another one holds (playback.Remote).
type remotePlayer struct {
	s *Service

	mu        sync.Mutex
	sessions  map[id.ID]*remoteSession
	preferred map[id.ID]string // the address of a link that answered last
}

type remoteSession struct {
	link     Link
	remote   string // the session's id over there
	info     transcoding.Info
	known    bool
	lastBeat time.Time
	state    string
}

func newRemotePlayer(s *Service) *remotePlayer {
	return &remotePlayer{s: s, sessions: map[id.ID]*remoteSession{}, preferred: map[id.ID]string{}}
}

// Remote is what playback needs to play the titles of linked servers.
func (s *Service) Remote() playback.Remote { return s.remote }

func (rp *remotePlayer) order(l Link) []string {
	rp.mu.Lock()
	pref := rp.preferred[l.ID]
	rp.mu.Unlock()
	out := make([]string, 0, len(l.Addresses))
	if pref != "" && slices.Contains(l.Addresses, pref) {
		out = append(out, pref)
	}
	for _, a := range l.Addresses {
		if a != pref {
			out = append(out, a)
		}
	}
	return out
}

func (rp *remotePlayer) worked(linkID id.ID, addr string) {
	rp.mu.Lock()
	rp.preferred[linkID] = addr
	rp.mu.Unlock()
}

func (rp *remotePlayer) Owns(root string) bool { return strings.HasPrefix(root, RootPrefix) }

func (rp *remotePlayer) get(sid id.ID) (*remoteSession, bool) {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	rs, ok := rp.sessions[sid]
	return rs, ok
}

func (rp *remotePlayer) Begin(ctx context.Context, p identity.Principal, sid id.ID, m catalog.Playable, r playback.Request) (playback.Plan, error) {
	s := rp.s
	linkID, ok := linkOfRoot(m.SourceRoot)
	if !ok {
		return playback.Plan{}, ErrNotFound
	}
	l, err := s.store.Link(ctx, linkID)
	if err != nil {
		return playback.Plan{}, err
	}
	if l.State != StateActive {
		return playback.Plan{}, ErrSuspended
	}
	item, err := s.store.RemoteOf(ctx, "item", m.ItemID)
	if err != nil {
		return playback.Plan{}, err
	}
	if !item.Level.AtLeast(LevelPlay) {
		return playback.Plan{}, ErrPlayDenied
	}
	caps, _ := json.Marshal(r.Client)
	body, _ := json.Marshal(PlayRequest{Item: id.Encode(id.Item, item.RemoteID), StartPositionMs: r.StartPositionMs, AudioTrackID: r.AudioTrackID,
		SubtitleTrackID: r.SubtitleTrackID, Quality: r.Quality, Client: caps})
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var ans PlayAnswer
	if _, err := s.call(cctx, l, http.MethodPost, "/api/v1/federation/peer/playback/sessions", body, &ans); err != nil {
		return playback.Plan{}, err
	}
	var plan playback.Plan
	if err := json.Unmarshal(ans.Plan, &plan); err != nil {
		return playback.Plan{}, ErrPeerRefused
	}
	if _, err := id.Decode(id.Session, ans.Session); err != nil {
		return playback.Plan{}, ErrPeerRefused
	}
	rs := &remoteSession{link: l, remote: ans.Session, lastBeat: s.o.Now(), state: "ready"}
	rs.apply(ans.Conversion)
	rp.mu.Lock()
	rp.sessions[sid] = rs
	rp.mu.Unlock()
	return plan, nil
}

func (rs *remoteSession) apply(c Conversion) {
	rs.known = c.Known
	rs.info = transcoding.Info{Offset: time.Duration(c.OffsetMs) * time.Millisecond, Ended: c.Ended, Failed: c.Failed, Capped: c.Capped,
		Speed: c.Speed, SoftwareFallback: c.SoftwareFallback,
		// What is made over there is not known here: never "behind".
		Produced: time.Duration(math.MaxInt64 / 2)}
}

func (rp *remotePlayer) path(rs *remoteSession, tail string) string {
	return "/api/v1/federation/peer/playback/sessions/" + rs.remote + tail
}

// remoteFile reads a file over there by ranges, as the player (or a phone
// keeping it) asks.
type remoteFile struct {
	ctx     context.Context
	s       *Service
	link    Link
	path    string
	size    int64
	off     int64
	body    io.ReadCloser
	bodyOff int64
}

func (f *remoteFile) Read(p []byte) (int, error) {
	if f.off >= f.size {
		return 0, io.EOF
	}
	if f.body == nil || f.bodyOff != f.off {
		if f.body != nil {
			f.body.Close()
			f.body = nil
		}
		h := http.Header{}
		h.Set("Range", "bytes="+strconv.FormatInt(f.off, 10)+"-")
		resp, err := f.s.stream(f.ctx, f.link, http.MethodGet, f.path, h)
		if err != nil {
			return 0, err
		}
		if resp.StatusCode != http.StatusPartialContent && !(resp.StatusCode == http.StatusOK && f.off == 0) {
			resp.Body.Close()
			return 0, ErrPeerRefused
		}
		f.body, f.bodyOff = resp.Body, f.off
	}
	n, err := f.body.Read(p)
	f.off += int64(n)
	f.bodyOff += int64(n)
	if err == io.EOF && f.off < f.size {
		f.body.Close()
		f.body, err = nil, nil
		if n == 0 {
			return 0, io.ErrUnexpectedEOF
		}
	}
	return n, err
}

func (f *remoteFile) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += f.off
	case io.SeekEnd:
		offset += f.size
	}
	if offset < 0 {
		return 0, errors.New("federation: negative position")
	}
	f.off = offset
	return offset, nil
}

func (f *remoteFile) Close() error {
	if f.body != nil {
		return f.body.Close()
	}
	return nil
}

var hlsName = regexp.MustCompile(`^[a-z0-9_-]{1,40}\.(m3u8|m4s|mp4|ts)$`)

// HLS reads an output of the conversion over there, as it comes.
func (rp *remotePlayer) HLS(ctx context.Context, sid id.ID, name string) (io.ReadCloser, error) {
	rs, ok := rp.get(sid)
	if !ok || !hlsName.MatchString(name) {
		return nil, playback.ErrFileGone
	}
	resp, err := rp.s.stream(ctx, rs.link, http.MethodGet, rp.path(rs, "/hls/"+name), nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (rp *remotePlayer) OpenFile(ctx context.Context, sid id.ID, size int64) (io.ReadSeekCloser, error) {
	rs, ok := rp.get(sid)
	if !ok {
		return nil, playback.ErrFileGone
	}
	return &remoteFile{ctx: ctx, s: rp.s, link: rs.link, path: rp.path(rs, "/file"), size: size}, nil
}

var subtitleFile = regexp.MustCompile(`^s[0-9]{1,6}\.vtt$`)

func (rp *remotePlayer) Subtitle(ctx context.Context, sid id.ID, name string, offsetMs int64) (playback.SubtitleOutput, error) {
	rs, ok := rp.get(sid)
	if !ok || !subtitleFile.MatchString(name) {
		return playback.SubtitleOutput{}, playback.ErrUnknownSubtitle
	}
	resp, err := rp.s.stream(ctx, rs.link, http.MethodGet, rp.path(rs, "/subtitles/"+name+"?offset_ms="+strconv.FormatInt(offsetMs, 10)), nil)
	if err != nil {
		return playback.SubtitleOutput{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return playback.SubtitleOutput{}, ErrUnreachable
	}
	return playback.SubtitleOutput{Body: b, Complete: resp.Header.Get("X-Subtitles-Complete") != "false"}, nil
}

// Heartbeat: at most every 10 seconds, or when the state changes.
func (rp *remotePlayer) Heartbeat(sid id.ID, positionMs int64, state string, seq int64) {
	rs, ok := rp.get(sid)
	if !ok {
		return
	}
	now := rp.s.o.Now()
	rp.mu.Lock()
	due := now.Sub(rs.lastBeat) >= 10*time.Second || state != rs.state
	if due {
		rs.lastBeat, rs.state = now, state
	}
	rp.mu.Unlock()
	if !due {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		body, _ := json.Marshal(Heartbeat{PositionMs: positionMs, State: state, Seq: seq})
		var ans PlayAnswer
		if _, err := rp.s.call(ctx, rs.link, http.MethodPut, rp.path(rs, "/heartbeat"), body, &ans); err != nil {
			rp.s.log.Info("federation: heartbeat not passed on", slog.Any("error", err))
			return
		}
		rp.mu.Lock()
		rs.apply(ans.Conversion)
		rp.mu.Unlock()
	}()
}

func (rp *remotePlayer) Ended(sid id.ID) {
	rp.mu.Lock()
	rs, ok := rp.sessions[sid]
	delete(rp.sessions, sid)
	rp.mu.Unlock()
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, _ = rp.s.call(ctx, rs.link, http.MethodDelete, rp.path(rs, ""), nil, nil)
	}()
}

// Runner joins the conversions of this server and those of linked servers,
// for playback: Seek restarts the one over there, File brings its outputs.
type Runner struct {
	Local playback.Runner
	rp    *remotePlayer
}

// Runner wraps this server's runner (nil without ffmpeg).
func (s *Service) Runner(local playback.Runner) *Runner { return &Runner{Local: local, rp: s.remote} }

var errNoEngine = errors.New("federation: no media engine on this server")

func (r *Runner) Start(ctx context.Context, sid id.ID, spec transcoding.Spec) error {
	rs, ok := r.rp.get(sid)
	if !ok {
		if r.Local == nil {
			return errNoEngine
		}
		return r.Local.Start(ctx, sid, spec)
	}
	body, _ := json.Marshal(SeekRequest{PositionMs: spec.Seek.Milliseconds()})
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var ans PlayAnswer
	if _, err := r.rp.s.call(cctx, rs.link, http.MethodPost, r.rp.path(rs, "/seek"), body, &ans); err != nil {
		return err
	}
	r.rp.mu.Lock()
	rs.apply(ans.Conversion)
	r.rp.mu.Unlock()
	return nil
}

func (r *Runner) Stop(sid id.ID) {
	if _, ok := r.rp.get(sid); ok {
		r.rp.Ended(sid)
		return
	}
	if r.Local != nil {
		r.Local.Stop(sid)
	}
}

func (r *Runner) Info(sid id.ID) (transcoding.Info, bool) {
	if rs, ok := r.rp.get(sid); ok {
		r.rp.mu.Lock()
		defer r.rp.mu.Unlock()
		return rs.info, rs.known
	}
	if r.Local == nil {
		return transcoding.Info{}, false
	}
	return r.Local.Info(sid)
}

// File serves this server's conversions; those of linked servers come
// through playback.Remote.HLS, as they are made.
func (r *Runner) File(sid id.ID, name string) (string, bool) {
	if _, ok := r.rp.get(sid); ok || r.Local == nil {
		return "", false
	}
	return r.Local.File(sid, name)
}

func (r *Runner) Active() []id.ID {
	var out []id.ID
	if r.Local != nil {
		out = r.Local.Active()
	}
	r.rp.mu.Lock()
	for sid := range r.rp.sessions {
		out = append(out, sid)
	}
	r.rp.mu.Unlock()
	return out
}

func (r *Runner) CanEncodeVideo() bool { return r.Local != nil && r.Local.CanEncodeVideo() }

func (r *Runner) Hardware() transcoding.Hardware {
	if r.Local == nil {
		return transcoding.Hardware{}
	}
	return r.Local.Hardware()
}

// Report passes the player's position to this server's conversions; those
// over there hear of it by the heartbeat.
func (r *Runner) Report(sid id.ID, position time.Duration, moving bool) {
	if _, ok := r.rp.get(sid); ok {
		return
	}
	if rep, ok := r.Local.(playback.PositionReporter); ok {
		rep.Report(sid, position, moving)
	}
}

// Wake wakes this server's hardware.
func (r *Runner) Wake() {
	if w, ok := r.Local.(interface{ Wake() }); ok {
		w.Wake()
	}
}

// HasLocal: this server converts too (playback asks before planning one).
func (r *Runner) HasLocal() bool { return r.Local != nil }

// Placement, Chains, StartFirst and WakeChain pass this server's several
// chains through (ADR 0061): what another server converts is placed there.
func (r *Runner) Placement() transcoding.Placement {
	if p, ok := r.Local.(playback.Placer); ok {
		return p.Placement()
	}
	return transcoding.Placement{}
}

func (r *Runner) Chains() []transcoding.ChainState {
	if p, ok := r.Local.(playback.Placer); ok {
		return p.Chains()
	}
	return nil
}

func (r *Runner) StartFirst(ctx context.Context, sid id.ID, specs []transcoding.Spec) (int, error) {
	if p, ok := r.Local.(playback.Placer); ok {
		return p.StartFirst(ctx, sid, specs)
	}
	return -1, transcoding.ErrBusy
}

func (r *Runner) WakeChain(name string) {
	if p, ok := r.Local.(playback.Placer); ok {
		p.WakeChain(name)
	}
}

// SetPlacement gives this server's conversions the administrator's choices.
func (r *Runner) SetPlacement(p transcoding.Placement) {
	if ps, ok := r.Local.(interface{ SetPlacement(transcoding.Placement) }); ok {
		ps.SetPlacement(p)
	}
}
