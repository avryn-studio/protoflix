package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/musicplayer"
	"protoflix/server/internal/platform/id"
)

// musicPlayerAPI is the music player (ADR 0057): a queue per device held by
// the server, the account's settings, the radio and the feedback.
type musicPlayerAPI struct {
	*authAPI
	svc *musicplayer.Service
}

func (a *musicPlayerAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/music/queue", a.authed(a.handleGet))
	mux.HandleFunc("POST /api/v1/music/queue", a.authed(a.handleStart))
	mux.HandleFunc("PATCH /api/v1/music/queue", a.authed(a.handleChange))
	mux.HandleFunc("POST /api/v1/music/queue/advance", a.authed(a.handleAdvance))
	mux.HandleFunc("PUT /api/v1/music/queue/position", a.authed(a.handlePosition))
	mux.HandleFunc("POST /api/v1/music/queue/items", a.authed(a.handleAdd))
	mux.HandleFunc("DELETE /api/v1/music/queue/items/{itemId}", a.authed(a.handleRemove))
	mux.HandleFunc("PUT /api/v1/music/queue/order", a.authed(a.handleOrder))
	mux.HandleFunc("DELETE /api/v1/music/queue/upcoming", a.authed(a.handleClear))
	mux.HandleFunc("POST /api/v1/music/queue/transfer", a.authed(a.handleTransfer))
	mux.HandleFunc("GET /api/v1/music/queues", a.authed(a.handleQueues))
	mux.HandleFunc("GET /api/v1/me/music-settings", a.authed(a.handleSettings))
	mux.HandleFunc("PUT /api/v1/me/music-settings", a.authed(a.handleSetSettings))
	mux.HandleFunc("GET /api/v1/music/radio", a.authed(a.handleRadio))
	mux.HandleFunc("POST /api/v1/music/feedback", a.authed(a.handleFeedback))
	mux.HandleFunc("GET /api/v1/music/liked", a.authed(a.handleLiked))
	mux.HandleFunc("GET /api/v1/music/youtube/radio", a.authed(a.handleYouTubeRadio))
}

func etagOf(v int64) string { return `"q` + strconv.FormatInt(v, 10) + `"` }

// ifMatch reads If-Match: 0 without one. A malformed one never matches.
func ifMatch(r *http.Request) int64 {
	h := strings.TrimSpace(r.Header.Get("If-Match"))
	if h == "" || h == "*" {
		return 0
	}
	h = strings.TrimPrefix(h, "W/")
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.Trim(h, `"`), "q"), 10, 64)
	if err != nil || n <= 0 {
		return -1
	}
	return n
}

// writeQueue answers a queue, or the conflict with the queue as it is.
func (a *musicPlayerAPI) writeQueue(w http.ResponseWriter, r *http.Request, v musicplayer.View, err error) {
	if errors.Is(err, musicplayer.ErrConflict) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("ETag", etagOf(v.Version))
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "https://protoflix.invalid/problems/queue_conflict", "title": "The queue changed meanwhile",
			"status": http.StatusConflict, "code": "queue_conflict", "correlation_id": CorrelationID(r.Context()), "queue": v})
		return
	}
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", etagOf(v.Version))
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, v)
}

func (a *musicPlayerAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit := 0
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 500 {
			writeProblem(w, r, badRequest("limit: 1 to 500"))
			return
		}
		limit = n
	}
	v, err := a.svc.Get(r.Context(), p, limit)
	if errors.Is(err, musicplayer.ErrNoQueue) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	a.writeQueue(w, r, v, err)
}

type startJSON struct {
	Context musicplayer.ContextRef `json:"context"`
	Start   string                 `json:"start"`
	Shuffle *bool                  `json:"shuffle"`
}

func (a *musicPlayerAPI) handleStart(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in startJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Start(r.Context(), p, musicplayer.StartRequest{Context: in.Context, Start: in.Start, Shuffle: in.Shuffle})
	a.writeQueue(w, r, v, err)
}

type changeJSON struct {
	Autoplay *bool   `json:"autoplay"`
	Shuffle  *bool   `json:"shuffle"`
	Repeat   *string `json:"repeat"`
}

func (a *musicPlayerAPI) handleChange(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in changeJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Change(r.Context(), p, ifMatch(r), musicplayer.Change{Autoplay: in.Autoplay, Shuffle: in.Shuffle, Repeat: in.Repeat})
	a.writeQueue(w, r, v, err)
}

type advanceJSON struct {
	Reports []musicplayer.Report `json:"reports"`
}

func (a *musicPlayerAPI) handleAdvance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in advanceJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Advance(r.Context(), p, in.Reports)
	a.writeQueue(w, r, v, err)
}

type positionJSON struct {
	ItemID     string `json:"item_id"`
	PositionMs int64  `json:"position_ms"`
}

func (a *musicPlayerAPI) handlePosition(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in positionJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.Position(r.Context(), p, in.ItemID, in.PositionMs); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type addJSON struct {
	Mode   string                 `json:"mode"`
	Tracks []musicplayer.SongMeta `json:"tracks"`
}

func (a *musicPlayerAPI) handleAdd(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in addJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Add(r.Context(), p, ifMatch(r), in.Mode, in.Tracks)
	a.writeQueue(w, r, v, err)
}

func (a *musicPlayerAPI) handleRemove(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v, err := a.svc.Remove(r.Context(), p, ifMatch(r), r.PathValue("itemId"))
	a.writeQueue(w, r, v, err)
}

type orderJSON struct {
	ItemIDs []string `json:"item_ids"`
}

func (a *musicPlayerAPI) handleOrder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in orderJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Order(r.Context(), p, ifMatch(r), in.ItemIDs)
	a.writeQueue(w, r, v, err)
}

func (a *musicPlayerAPI) handleClear(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v, err := a.svc.Clear(r.Context(), p, ifMatch(r), r.URL.Query().Get("part"))
	a.writeQueue(w, r, v, err)
}

type transferJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (a *musicPlayerAPI) handleTransfer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in transferJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	var from, to id.ID
	var err error
	if in.From != "" {
		if from, err = id.Decode(id.Device, in.From); err != nil {
			writeProblem(w, r, badRequest("from: malformed device identifier"))
			return
		}
	}
	if in.To != "" {
		if to, err = id.Decode(id.Device, in.To); err != nil {
			writeProblem(w, r, badRequest("to: malformed device identifier"))
			return
		}
	}
	v, err := a.svc.Transfer(r.Context(), p, from, to)
	a.writeQueue(w, r, v, err)
}

func (a *musicPlayerAPI) handleQueues(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.Queues(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *musicPlayerAPI) handleSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	set, err := a.svc.Settings(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (a *musicPlayerAPI) handleSetSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	in := musicplayer.DefaultSettings()
	if !decodeJSON(w, r, &in) {
		return
	}
	set, err := a.svc.SetSettings(r.Context(), p, in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

// handleRadio: ?seed= a track, an album or an artist of the library, or a
// video with &title= and &artist=.
func (a *musicPlayerAPI) handleRadio(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q := r.URL.Query()
	limit := 0
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 100 {
			writeProblem(w, r, badRequest("limit: 1 to 100"))
			return
		}
		limit = n
	}
	seed := musicplayer.ContextRef{ID: q.Get("seed")}
	if seed.ID == "" {
		writeProblem(w, r, badRequest("seed expected"))
		return
	}
	if q.Get("title") != "" {
		ms, _ := strconv.ParseInt(q.Get("duration_ms"), 10, 64)
		seed.Song = &musicplayer.SongMeta{Title: q.Get("title"), Artist: q.Get("artist"), Album: q.Get("album"), DurationMs: ms, Image: q.Get("image")}
	}
	out, err := a.svc.Radio(r.Context(), p, seed, limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type feedbackJSON struct {
	Action  string                `json:"action"`
	TrackID string                `json:"track_id"`
	VideoID string                `json:"video_id"`
	ItemID  string                `json:"item_id"`
	Song    *musicplayer.SongMeta `json:"song"`
}

func (a *musicPlayerAPI) handleFeedback(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in feedbackJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	err := a.svc.SendFeedback(r.Context(), p, musicplayer.FeedbackRequest{Action: in.Action, TrackID: in.TrackID, VideoID: in.VideoID, ItemID: in.ItemID, Song: in.Song})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *musicPlayerAPI) handleLiked(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	list, err := a.svc.Liked(r.Context(), p, limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *musicPlayerAPI) handleYouTubeRadio(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q := r.URL.Query()
	ms, _ := strconv.ParseInt(q.Get("duration_ms"), 10, 64)
	out, err := a.svc.YouTubeRadio(r.Context(), p, q.Get("video"), q.Get("artist"), q.Get("title"), ms)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(int((5*time.Minute).Seconds())))
	writeJSON(w, http.StatusOK, out)
}
