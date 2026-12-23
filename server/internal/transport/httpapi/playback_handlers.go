package httpapi

import (
	"crypto/rand"
	"io"
	"net/http"
	"strconv"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/sharedfile"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

// maxTimelineOffsetMs: 100 hours, far past any file.
const maxTimelineOffsetMs = 100 * 3600 * 1000

type playbackAPI struct {
	*authAPI
	svc *playback.Service
}

func (a *playbackAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/playback/plan-preview", a.lent(nil, a.handlePreview))
	mux.HandleFunc("GET /api/v1/playback/bandwidth-test", a.authed(a.handleBandwidthTest))
	mux.HandleFunc("POST /api/v1/playback/sessions", a.lent(nil, a.handleStart))
	mux.HandleFunc("GET /api/v1/playback/sessions/{sessionId}", a.lent(a.sessionItem, a.handleGet))
	mux.HandleFunc("DELETE /api/v1/playback/sessions/{sessionId}", a.lent(a.sessionItem, a.handleStop))
	mux.HandleFunc("PUT /api/v1/playback/sessions/{sessionId}/progress", a.lent(a.sessionItem, a.handleProgress))
	mux.HandleFunc("GET /api/v1/playback/sessions/{sessionId}/diagnosis", a.lent(a.sessionItem, a.handleDiagnosis))
	// The media URL carries its own token: players cannot always send a
	// header or a cookie (ADR 0009). The access log records the route
	// pattern only, never the token.
	//
	// Readable from any page (CORS): the Cast receiver the phone sends a film to
	// is a web page of Google's, which reads the playlist, its segments and the
	// subtitles with fetch. Nothing more is exposed: the token is the only
	// credential, no cookie is sent nor accepted, and whoever holds the address
	// could read it without a browser anyway.
	mux.HandleFunc("GET /api/v1/media/s/{playbackToken}/file", mediaCORS(a.handleFile))
	mux.HandleFunc("GET /api/v1/media/s/{playbackToken}/hls/{name}", mediaCORS(a.handleHLS))
	mux.HandleFunc("GET /api/v1/media/s/{playbackToken}/subtitles/{name}", mediaCORS(a.handleSubtitle))
	mux.HandleFunc("OPTIONS /api/v1/media/s/{playbackToken}/file", mediaPreflight)
	mux.HandleFunc("OPTIONS /api/v1/media/s/{playbackToken}/hls/{name}", mediaPreflight)
	mux.HandleFunc("OPTIONS /api/v1/media/s/{playbackToken}/subtitles/{name}", mediaPreflight)
	mux.HandleFunc("PATCH /api/v1/playback/sessions/{sessionId}", a.lent(a.sessionItem, a.handleChange))
	mux.HandleFunc("GET /api/v1/admin/sessions", a.authed(a.handleLive))
	mux.HandleFunc("GET /api/v1/admin/sessions/history", a.authed(a.handleSessionHistory))
	mux.HandleFunc("DELETE /api/v1/admin/sessions/history", a.authed(a.handleEmptyHistory))
	mux.HandleFunc("GET /api/v1/admin/sessions/history/settings", a.authed(a.handleHistorySettings))
	mux.HandleFunc("PUT /api/v1/admin/sessions/history/settings", a.authed(a.handleSetHistorySettings))
	mux.HandleFunc("GET /api/v1/admin/transcoding/placement", a.authed(a.handlePlacement))
	mux.HandleFunc("PUT /api/v1/admin/transcoding/placement", a.authed(a.handleSetPlacement))
	mux.HandleFunc("GET /api/v1/admin/server/transcoding", a.authed(a.handleTranscodeSettings))
	mux.HandleFunc("GET /api/v1/admin/transcoding/policy", a.authed(a.handlePolicy))
	mux.HandleFunc("PUT /api/v1/admin/transcoding/policy", a.authed(a.handleSetPolicy))
	mux.HandleFunc("POST /api/v1/admin/transcoding/bench", a.authed(a.handleStartBench))
	mux.HandleFunc("PUT /api/v1/admin/server/transcoding", a.authed(a.handleSetTranscodeSettings))
	mux.HandleFunc("GET /api/v1/admin/sessions/{sessionId}/events", a.authed(a.handleSessionEvents))
	mux.HandleFunc("DELETE /api/v1/admin/sessions/{sessionId}", a.authed(a.handleAdminStop))
	mux.HandleFunc("GET /api/v1/admin/devices/refusals", a.authed(a.handleRefusals))
	mux.HandleFunc("DELETE /api/v1/admin/devices/{deviceId}/refusals", a.authed(a.handleClearRefusals))
}

const (
	defaultBandwidthBytes = 4 << 20
	minBandwidthBytes     = 1 << 10
	maxBandwidthBytes     = 32 << 20
)

// bandwidthBlock is sent over and over: random, so that nothing on the way can
// compress it and flatter the link.
var bandwidthBlock = func() []byte {
	b := make([]byte, 1<<20)
	_, _ = rand.Read(b)
	return b
}()

// handleBandwidthTest sends bytes for a client to time: what it measures becomes
// its max_bitrate_bps.
func (a *playbackAPI) handleBandwidthTest(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	n := defaultBandwidthBytes
	if s := r.URL.Query().Get("bytes"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < minBandwidthBytes || v > maxBandwidthBytes {
			writeProblem(w, r, badRequest("bytes: from 1024 to 33554432"))
			return
		}
		n = v
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(n))
	w.Header().Set("Cache-Control", "no-store")
	for n > 0 {
		chunk := min(n, len(bandwidthBlock))
		if _, err := w.Write(bandwidthBlock[:chunk]); err != nil {
			return
		}
		n -= chunk
	}
}

// sessionItem is what the session of the address plays, for a title lent to a TV.
func (a *playbackAPI) sessionItem(r *http.Request, p identity.Principal) (id.ID, error) {
	sid, err := id.Decode(id.Session, r.PathValue("sessionId"))
	if err != nil {
		return id.ID{}, playback.ErrNotFound
	}
	return a.svc.SessionItem(r.Context(), p, sid)
}

type capsIn struct {
	Profile    string   `json:"profile"`
	Containers []string `json:"containers"`
	Video      []struct {
		Codec     string   `json:"codec"`
		Profiles  []string `json:"profiles"`
		MaxLevel  string   `json:"max_level"`
		MaxWidth  int      `json:"max_width"`
		MaxHeight int      `json:"max_height"`
		MaxFPS    float64  `json:"max_fps"`
		BitDepths []int    `json:"bit_depths"`
		HDR       []string `json:"hdr"`
	} `json:"video"`
	Audio []struct {
		Codec       string `json:"codec"`
		MaxChannels int    `json:"max_channels"`
	} `json:"audio"`
	Subtitles     []string `json:"subtitles"`
	Protocols     []string `json:"protocols"`
	MaxBitrateBps int64    `json:"max_bitrate_bps"`
}

type requestIn struct {
	ItemID          string  `json:"item_id"`
	VersionID       string  `json:"version_id"`
	StartPositionMs int64   `json:"start_position_ms"`
	AudioTrackID    string  `json:"audio_track_id"`
	SubtitleTrackID *string `json:"subtitle_track_id"`
	Quality         string  `json:"quality"`
	Capabilities    capsIn  `json:"capabilities"`
	Follows         string  `json:"follows"`
}

// request validates a PlaybackRequest; client declarations are bounded.
func (a *playbackAPI) request(w http.ResponseWriter, r *http.Request) (playback.Request, bool) {
	var in requestIn
	if !decodeJSON(w, r, &in) {
		return playback.Request{}, false
	}
	itemID, err := id.Decode(id.Item, in.ItemID)
	if err != nil {
		writeProblem(w, r, badRequest("item_id: malformed"))
		return playback.Request{}, false
	}
	if !a.lentItem(w, r, itemID) {
		return playback.Request{}, false
	}
	out := playback.Request{ItemID: itemID, StartPositionMs: max(0, in.StartPositionMs), AudioTrackID: in.AudioTrackID,
		SubtitleTrackID: in.SubtitleTrackID, Quality: in.Quality}
	if in.VersionID != "" {
		v, err := id.Decode(id.Version, in.VersionID)
		if err != nil {
			writeProblem(w, r, badRequest("version_id: malformed"))
			return playback.Request{}, false
		}
		out.VersionID = &v
	}
	if in.Follows != "" {
		f, err := id.Decode(id.Session, in.Follows)
		if err != nil {
			writeProblem(w, r, badRequest("follows: malformed"))
			return playback.Request{}, false
		}
		out.Follows = &f
	}
	switch in.Quality {
	case "", "auto", "original", "2160p", "1080p", "720p", "480p":
	default:
		writeProblem(w, r, badRequest("quality: unknown value"))
		return playback.Request{}, false
	}
	caps, ok := in.Capabilities.client()
	if !ok {
		writeProblem(w, r, badRequest("capabilities: too many entries"))
		return playback.Request{}, false
	}
	out.Client = caps
	return out, true
}

// client bounds and converts a client's declaration (playback, offline copies).
func (c capsIn) client() (playback.ClientCaps, bool) {
	if len(c.Video) > 32 || len(c.Audio) > 32 || len(c.Containers) > 32 || len(c.Subtitles) > 16 || len(c.Profile) > 64 {
		return playback.ClientCaps{}, false
	}
	out := playback.ClientCaps{Profile: c.Profile, Containers: c.Containers, Subtitles: c.Subtitles, MaxBitrate: max(0, c.MaxBitrateBps)}
	for _, v := range c.Video {
		out.Video = append(out.Video, playback.VideoDecl{Codec: v.Codec, MaxWidth: max(0, v.MaxWidth),
			MaxHeight: max(0, v.MaxHeight), BitDepths: v.BitDepths, HDR: v.HDR})
	}
	for _, au := range c.Audio {
		out.Audio = append(out.Audio, playback.AudioDecl{Codec: au.Codec, MaxChannels: max(0, au.MaxChannels)})
	}
	return out, true
}

func (a *playbackAPI) handlePreview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	req, ok := a.request(w, r)
	if !ok {
		return
	}
	plan, err := a.svc.Preview(r.Context(), p, req)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, previewOf(plan, a.svc.CanRun(plan)))
}

// previewTrack is a track's decision as any account may read it, the fields of
// api/openapi.yaml: what comes in and goes out, never how the machine does it
// (encoder, hardware decoding, tone filters).
type previewTrack struct {
	Kind         string  `json:"kind"`
	Stream       int     `json:"stream"`
	Action       string  `json:"action"`
	Codec        string  `json:"codec"`
	OutCodec     string  `json:"out_codec,omitempty"`
	OutWidth     int     `json:"out_width,omitempty"`
	OutHeight    int     `json:"out_height,omitempty"`
	InWidth      int     `json:"in_width,omitempty"`
	InHeight     int     `json:"in_height,omitempty"`
	InFrameRate  float64 `json:"in_frame_rate,omitempty"`
	InBitDepth   int     `json:"in_bit_depth,omitempty"`
	OutBitrate   int64   `json:"out_bitrate,omitempty"`
	OutChannels  int     `json:"out_channels,omitempty"`
	InSampleRate int     `json:"in_sample_rate,omitempty"`
	Deinterlace  bool    `json:"deinterlace,omitempty"`
}

// previewOf is the public view of the plan: no job, encoder or path
// (docs/media/playback-decision.md §9).
func previewOf(plan playback.Plan, playable bool) map[string]any {
	tracks := make([]previewTrack, 0, len(plan.Tracks))
	for _, t := range plan.Tracks {
		tracks = append(tracks, previewTrack{Kind: t.Kind, Stream: t.Stream, Action: t.Action, Codec: t.Codec,
			OutCodec: t.OutCodec, OutWidth: t.OutWidth, OutHeight: t.OutHeight, InWidth: t.InWidth, InHeight: t.InHeight,
			InFrameRate: t.InFrameRate, InBitDepth: t.InBitDepth, OutBitrate: t.OutBitrate, OutChannels: t.OutChannels,
			InSampleRate: t.InSampleRate, Deinterlace: t.Deinterlace})
	}
	out := map[string]any{"mode": plan.Mode, "partial": plan.Partial, "reasons": plan.Reasons,
		"support": plan.Support, "client_profile": plan.ClientProfile, "tracks": tracks, "output": plan.Output,
		"playable_now": playable}
	if enc := plan.VideoEncoder(); enc != "" {
		out["video_encoder"] = enc
	}
	return out
}

func (a *playbackAPI) handleStart(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	req, ok := a.request(w, r)
	if !ok {
		return
	}
	v, err := a.svc.Start(r.Context(), p, req)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (a *playbackAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid, ok := pathID(w, r, "sessionId", id.Session)
	if !ok {
		return
	}
	v, err := a.svc.Get(r.Context(), p, sid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *playbackAPI) handleStop(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid, ok := pathID(w, r, "sessionId", id.Session)
	if !ok {
		return
	}
	if err := a.svc.Stop(r.Context(), p, sid); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *playbackAPI) handleAdminStop(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid, ok := pathID(w, r, "sessionId", id.Session)
	if !ok {
		return
	}
	if err := a.svc.StopByAdmin(r.Context(), p, sid); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRefusals lists what each device took and never showed (ADR 0065).
func (a *playbackAPI) handleRefusals(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	all, err := a.svc.AllRefusals(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	type deviceOut struct {
		DeviceID string `json:"device_id"`
		playback.DeviceRefusals
	}
	out := make([]deviceOut, len(all))
	for i, d := range all {
		out[i] = deviceOut{DeviceID: id.Encode(id.Device, d.DeviceID), DeviceRefusals: d}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// handleClearRefusals forgets them for a device: it is sent everything again.
func (a *playbackAPI) handleClearRefusals(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	deviceID, ok := pathID(w, r, "deviceId", id.Device)
	if !ok {
		return
	}
	if err := a.svc.ClearRefusals(r.Context(), p, deviceID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *playbackAPI) handleProgress(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid, ok := pathID(w, r, "sessionId", id.Session)
	if !ok {
		return
	}
	var in struct {
		PositionMs    int64     `json:"position_ms"`
		State         string    `json:"state"`
		Seq           int64     `json:"seq"`
		ClientEventAt time.Time `json:"client_event_at"`
		ThroughputBps int64     `json:"throughput_bps"`
		BufferMs      *int64    `json:"buffer_ms"`
		Error         *struct {
			Code    string `json:"code"`
			Detail  string `json:"detail"`
			Decoder string `json:"decoder"`
		} `json:"error"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	ev := playback.ProgressEvent{PositionMs: in.PositionMs, State: in.State, Seq: in.Seq,
		ClientEventAt: in.ClientEventAt, ThroughputBps: in.ThroughputBps, BufferMs: in.BufferMs}
	if in.Error != nil {
		ev.Error = &playback.ClientError{Code: in.Error.Code, Detail: in.Error.Detail, Decoder: in.Error.Decoder}
	}
	reply, err := a.svc.ProgressAdvice(r.Context(), p, sid, ev)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if reply.Adapt != nil || reply.ServerBehind || reply.Lowered != nil {
		out := map[string]any{}
		if reply.Adapt != nil {
			out["adapt"] = reply.Adapt
		}
		if reply.ServerBehind {
			out["server_behind"] = true
		}
		if reply.Lowered != nil {
			out["lowered"] = reply.Lowered
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleChange seeks a conversion. Changing the audio track or the
// quality takes a new session: the decision is made again.
func (a *playbackAPI) handleChange(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid, ok := pathID(w, r, "sessionId", id.Session)
	if !ok {
		return
	}
	var in struct {
		PositionMs *int64 `json:"position_ms"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.PositionMs == nil {
		writeProblem(w, r, badRequest("position_ms is required"))
		return
	}
	v, err := a.svc.Seek(r.Context(), p, sid, *in.PositionMs)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *playbackAPI) handleHLS(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.OpenHLS(r.Context(), r.PathValue("playbackToken"), r.PathValue("name"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if out.Stream != nil { // from a linked server, as it comes (ADR 0050)
		defer out.Stream.Close()
		h := w.Header()
		h.Set("Content-Type", out.ContentType)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		_, _ = io.Copy(w, out.Stream)
		return
	}
	f, err := sharedfile.Open(out.Path)
	if err != nil {
		writeProblem(w, r, notFoundProblem()) // removed by a seek meanwhile
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeProblem(w, r, notFoundProblem())
		return
	}
	h := w.Header()
	h.Set("Content-Type", out.ContentType)
	h.Set("Cache-Control", "no-store") // the playlist grows; a seek replaces every segment
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (a *playbackAPI) handleSessionHistory(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit := 0
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 200 {
			writeProblem(w, r, badRequest("limit must be between 1 and 200"))
			return
		}
		limit = n
	}
	page, err := a.svc.SessionHistory(r.Context(), p, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *playbackAPI) handleEmptyHistory(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	n, err := a.svc.EmptyHistory(r.Context(), p, r.Header.Get(headerConfirmDelete))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

func (a *playbackAPI) handleHistorySettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	set, err := a.svc.HistorySettings(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (a *playbackAPI) handleSetHistorySettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var body playback.HistorySettings
	if !decodeJSON(w, r, &body) {
		return
	}
	set, err := a.svc.SetHistorySettings(r.Context(), p, body)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (a *playbackAPI) handleTranscodeSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	set, err := a.svc.TranscodeSettings(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (a *playbackAPI) handleSetTranscodeSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var body struct {
		HybridDecode        *bool   `json:"hybrid_decode"`
		WhenTooSlow         *string `json:"when_too_slow"`
		ReleaseAheadMinutes *int    `json:"release_ahead_minutes"`
		PlaybackFirst       *bool   `json:"playback_first"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.HybridDecode == nil && body.WhenTooSlow == nil && body.ReleaseAheadMinutes == nil && body.PlaybackFirst == nil {
		writeProblem(w, r, apierror.New(http.StatusBadRequest, "bad_request", "hybrid_decode, when_too_slow, release_ahead_minutes or playback_first is required"))
		return
	}
	set, err := a.svc.SetTranscodeSettings(r.Context(), p, playback.TranscodeChange{HybridDecode: body.HybridDecode, WhenTooSlow: body.WhenTooSlow,
		ReleaseAheadMinutes: body.ReleaseAheadMinutes, PlaybackFirst: body.PlaybackFirst})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

// handlePolicy: the power mode, what each mode gives here, the chains (ADR 0062).
func (a *playbackAPI) handlePolicy(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v, err := a.svc.PolicySettings(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *playbackAPI) handleSetPolicy(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var body playback.PolicySettings
	if !decodeJSON(w, r, &body) {
		return
	}
	v, err := a.svc.SetPolicySettings(r.Context(), p, body)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleStartBench queues the quick bench again ("Remesurer", ADR 0062 § 5)
// and returns its job.
func (a *playbackAPI) handleStartBench(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	job, err := a.svc.StartBench(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job})
}

// handlePlacement: the choices for several chains, and the chains (ADR 0061).
func (a *playbackAPI) handlePlacement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v, err := a.svc.PlacementSettings(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *playbackAPI) handleSetPlacement(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var body transcoding.Placement
	if !decodeJSON(w, r, &body) {
		return
	}
	v, err := a.svc.SetPlacementSettings(r.Context(), p, body)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *playbackAPI) handleSessionEvents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sessionID, ok := pathID(w, r, "sessionId", id.Session)
	if !ok {
		return
	}
	events, err := a.svc.SessionEvents(r.Context(), p, sessionID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": events})
}

// handleDiagnosis answers "why does it stutter?" (ADR 0040).
func (a *playbackAPI) handleDiagnosis(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sessionID, ok := pathID(w, r, "sessionId", id.Session)
	if !ok {
		return
	}
	d, err := a.svc.Diagnose(r.Context(), p, sessionID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *playbackAPI) handleLive(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.LiveSessions(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *playbackAPI) handleSubtitle(w http.ResponseWriter, r *http.Request) {
	var offset int64
	if v := r.URL.Query().Get("offset_ms"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || n > maxTimelineOffsetMs {
			writeProblem(w, r, badRequest("offset_ms: out of range"))
			return
		}
		offset = n
	}
	out, err := a.svc.OpenSubtitle(r.Context(), r.PathValue("playbackToken"), r.PathValue("name"), offset)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/vtt; charset=utf-8")
	h.Set("Cache-Control", "no-store") // the token is in the URL, and the file may still grow
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	if out.Complete {
		h.Set("X-Subtitles-Complete", "true")
	} else {
		h.Set("X-Subtitles-Complete", "false")
		h.Set("Retry-After", "5")
	}
	_, _ = w.Write(out.Body)
}

func (a *playbackAPI) handleFile(w http.ResponseWriter, r *http.Request) {
	m, err := a.svc.OpenFile(r.Context(), r.PathValue("playbackToken"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	defer m.File.Close()
	h := w.Header()
	h.Set("Content-Type", m.ContentType)
	h.Set("ETag", m.ETag)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", m.ModTime, m.Body) // Range, If-Range, 206/416
}

// mediaCORS lets another origin read a tokened media address (the Cast receiver).
func mediaCORS(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
		h(w, r)
	}
}

// mediaPreflight answers a browser that asks before reading a media address with a Range.
func mediaPreflight(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD")
	w.Header().Set("Access-Control-Allow-Headers", "Range")
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
}
