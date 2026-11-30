package httpapi

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/livetv"
	"protoflix/server/internal/platform/apierror"
)

// registerLiveTV adds the live TV routes (ADR 0021). Admin routes check
// rights in the service; every route needs a session.
func (a *authAPI) registerLiveTV(mux *http.ServeMux, svc *livetv.Service) {
	t := &tvAPI{a: a, svc: svc}
	// Administration: the server's Freebox.
	mux.HandleFunc("GET /api/v1/tv/freebox", a.authed(t.status))
	mux.HandleFunc("PATCH /api/v1/tv/freebox", a.authed(t.update))
	mux.HandleFunc("POST /api/v1/tv/freebox/pairing", a.authed(t.startPairing))
	mux.HandleFunc("DELETE /api/v1/tv/freebox/pairing", a.authed(t.cancelPairing))
	mux.HandleFunc("DELETE /api/v1/tv/freebox", a.authed(t.unpair))
	mux.HandleFunc("POST /api/v1/tv/freebox/refresh", a.authed(t.refresh))

	// Administration: IPTV playlists (M3U).
	mux.HandleFunc("GET /api/v1/tv/playlists", a.authed(t.playlists))
	mux.HandleFunc("POST /api/v1/tv/playlists", a.authed(t.addPlaylist))
	mux.HandleFunc("PATCH /api/v1/tv/playlists/{playlistId}", a.authed(t.updatePlaylist))
	mux.HandleFunc("DELETE /api/v1/tv/playlists/{playlistId}", a.authed(t.deletePlaylist))
	mux.HandleFunc("POST /api/v1/tv/playlists/{playlistId}/refresh", a.authed(t.refreshPlaylist))

	// Viewing.
	mux.HandleFunc("GET /api/v1/tv/channels", a.authed(t.channels))
	mux.HandleFunc("GET /api/v1/tv/channels/{channelId}/logo", a.authed(t.logo))
	mux.HandleFunc("GET /api/v1/tv/guide", a.authed(t.guide))
	mux.HandleFunc("GET /api/v1/tv/programmes/{programmeId}/image", a.authed(t.programmeImage))
	mux.HandleFunc("POST /api/v1/tv/channels/{channelId}/watch", a.authed(t.watch))
	mux.HandleFunc("GET /api/v1/tv/streams/{key}/{file}", a.authed(t.streamFile))
	mux.HandleFunc("GET /api/v1/tv/recordings", a.authed(t.recordings))
	mux.HandleFunc("GET /api/v1/tv/recordings/{recordingId}/file", a.authed(t.recordingFile))
}

type tvAPI struct {
	a   *authAPI
	svc *livetv.Service
}

// fail writes a live TV error, with Retry-After and field errors when the
// domain error carries them, else falls back to the shared mapping.
func (t *tvAPI) fail(w http.ResponseWriter, r *http.Request, err error) {
	var le *livetv.Error
	if errors.As(err, &le) {
		p := apierror.New(le.Status, apierror.Code(le.Code), le.Message)
		p.Errors = le.Fields
		if le.Retry > 0 {
			w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(le.Retry.Seconds()))))
		}
		writeProblem(w, r, p)
		return
	}
	t.a.writeError(w, r, err)
}

func (t *tvAPI) reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		t.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (t *tvAPI) status(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	st, err := t.svc.FreeboxStatus(r.Context(), p)
	t.reply(w, r, st, err)
}

func (t *tvAPI) update(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in livetv.FreeboxUpdate
	if !decodeJSON(w, r, &in) {
		return
	}
	st, err := t.svc.UpdateFreebox(r.Context(), p, in)
	t.reply(w, r, st, err)
}

func (t *tvAPI) startPairing(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	st, err := t.svc.StartPairing(r.Context(), p)
	if err != nil {
		t.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, st)
}

func (t *tvAPI) cancelPairing(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	st, err := t.svc.CancelPairing(r.Context(), p)
	t.reply(w, r, st, err)
}

func (t *tvAPI) unpair(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := t.svc.Unpair(r.Context(), p); err != nil {
		t.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (t *tvAPI) refresh(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Channels bool `json:"channels"`
		Guide    bool `json:"guide"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	var (
		st  livetv.FreeboxStatus
		err error
	)
	if in.Channels || !in.Guide {
		st, err = t.svc.RefreshChannels(r.Context(), p)
	}
	if err == nil && in.Guide {
		st, err = t.svc.RefreshGuide(r.Context(), p)
	}
	t.reply(w, r, st, err)
}

func (t *tvAPI) playlists(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := t.svc.Playlists(r.Context(), p)
	t.reply(w, r, list, err)
}

func (t *tvAPI) addPlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in livetv.PlaylistInput
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := t.svc.AddPlaylist(r.Context(), p, in)
	if err != nil {
		t.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (t *tvAPI) updatePlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in livetv.PlaylistInput
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := t.svc.UpdatePlaylist(r.Context(), p, r.PathValue("playlistId"), in)
	t.reply(w, r, v, err)
}

func (t *tvAPI) deletePlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := t.svc.DeletePlaylist(r.Context(), p, r.PathValue("playlistId")); err != nil {
		t.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (t *tvAPI) refreshPlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v, err := t.svc.RefreshPlaylist(r.Context(), p, r.PathValue("playlistId"))
	t.reply(w, r, v, err)
}

func (t *tvAPI) channels(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := t.svc.Channels(r.Context(), p)
	t.reply(w, r, list, err)
}

// guide takes ?from=&to= (RFC 3339); default: now to now + 6 h.
func (t *tvAPI) guide(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	from, to := time.Now().UTC(), time.Time{}
	if v := r.URL.Query().Get("from"); v != "" {
		f, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeProblem(w, r, badRequest("from: RFC 3339 date expected"))
			return
		}
		from = f
	}
	to = from.Add(6 * time.Hour)
	if v := r.URL.Query().Get("to"); v != "" {
		tt, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeProblem(w, r, badRequest("to: RFC 3339 date expected"))
			return
		}
		to = tt
	}
	list, err := t.svc.Guide(r.Context(), p, from, to)
	t.reply(w, r, list, err)
}

func (t *tvAPI) watch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	info, err := t.svc.Watch(r.Context(), p, r.PathValue("channelId"))
	t.reply(w, r, info, err)
}

func (t *tvAPI) streamFile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	name := r.PathValue("file")
	f, err := t.svc.StreamFile(r.Context(), p, r.PathValue("key"), name)
	if err != nil {
		t.fail(w, r, err)
		return
	}
	defer f.Close()
	if name == livetv.PlaylistName {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Content-Type", "video/mp2t")
		w.Header().Set("Cache-Control", "private, max-age=60")
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}

// imageCSP: an image opened on its own runs nothing, whatever it holds.
const imageCSP = "default-src 'none'; sandbox"

func (t *tvAPI) logo(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	b, ctype, err := t.svc.ChannelLogo(r.Context(), p, r.PathValue("channelId"))
	if err != nil {
		t.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", imageCSP)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(b)
}

func (t *tvAPI) programmeImage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	b, ctype, err := t.svc.ProgrammeImage(r.Context(), p, r.PathValue("programmeId"))
	if err != nil {
		t.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", imageCSP)
	w.Header().Set("Cache-Control", "private, max-age=43200")
	_, _ = w.Write(b)
}

func (t *tvAPI) recordings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := t.svc.Recordings(r.Context(), p)
	t.reply(w, r, list, err)
}

func (t *tvAPI) recordingFile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	rf, err := t.svc.OpenRecording(r.Context(), p, r.PathValue("recordingId"), r.Header.Get("Range"))
	if err != nil {
		t.fail(w, r, err)
		return
	}
	defer rf.Body.Close()
	for k, v := range rf.Header {
		w.Header()[k] = v
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "video/") {
		w.Header().Set("Content-Type", "video/mp2t") // whatever the box announces
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(rf.Status)
	_, _ = io.Copy(w, rf.Body)
}
