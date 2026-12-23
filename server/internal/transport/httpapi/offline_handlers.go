package httpapi

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/offline"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
)

// offlineAPI serves the copies an account keeps on a phone (mobile plan, step 7).
type offlineAPI struct {
	*authAPI
	svc *offline.Service
}

func (a *offlineAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/offline", a.authed(a.handleList))
	mux.HandleFunc("POST /api/v1/me/offline", a.authed(a.handleAsk))
	mux.HandleFunc("GET /api/v1/me/offline/{copyId}", a.authed(a.handleGet))
	mux.HandleFunc("DELETE /api/v1/me/offline/{copyId}", a.authed(a.handleDelete))
	mux.HandleFunc("GET /api/v1/me/offline/{copyId}/file", a.authed(a.handleFile))
	mux.HandleFunc("POST /api/v1/me/offline/{copyId}/ticket", a.authed(a.handleTicket))
	mux.HandleFunc("GET /api/v1/files/offline/{copyId}/{ticket}", a.ticketed(offlineTicketFor, a.handleFile))
	mux.HandleFunc("POST /api/v1/me/offline/progress", a.authed(a.handleProgress))
}

func (a *offlineAPI) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, offline.ErrForbidden):
		writeProblem(w, r, apierror.New(http.StatusForbidden, "offline_forbidden", "This account may not keep titles on a device"))
	case errors.Is(err, offline.ErrNotFound):
		writeProblem(w, r, notFoundProblem())
	case errors.Is(err, offline.ErrTooMany):
		writeProblem(w, r, apierror.New(http.StatusConflict, "offline_too_many", "Too many copies: remove some first"))
	case errors.Is(err, offline.ErrNotReady):
		writeProblem(w, r, apierror.New(http.StatusConflict, "offline_not_ready", "The copy is not ready"))
	case errors.Is(err, offline.ErrBadQuality):
		writeProblem(w, r, badRequest("quality: unknown value"))
	case errors.Is(err, offline.ErrLinkedNoCopy):
		writeProblem(w, r, apierror.New(http.StatusForbidden, "federation_copy_denied", "The server sharing this title does not allow copying it, on a device either"))
	case errors.Is(err, offline.ErrLinkedAsIs):
		writeProblem(w, r, apierror.New(http.StatusConflict, "offline_linked_as_is", "A shared title is kept only as it is, and this device cannot play it so"))
	case errors.Is(err, offline.ErrNoSpace):
		writeProblem(w, r, apierror.New(http.StatusInsufficientStorage, "offline_no_space", "Not enough room on the server's disk for this copy"))
	case errors.Is(err, offline.ErrCannotMake):
		writeProblem(w, r, apierror.New(http.StatusConflict, "offline_cannot_convert", "This server cannot convert: FFmpeg is missing"))
	default:
		a.writeError(w, r, err)
	}
}

type offlineAskIn struct {
	ItemID       string `json:"item_id"`
	VersionID    string `json:"version_id"`
	Quality      string `json:"quality"`
	Capabilities capsIn `json:"capabilities"`
}

func (a *offlineAPI) handleAsk(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in offlineAskIn
	if !decodeJSON(w, r, &in) {
		return
	}
	item, err := id.Decode(id.Item, in.ItemID)
	if err != nil {
		writeProblem(w, r, badRequest("item_id: malformed"))
		return
	}
	req := offline.Request{Item: item, Quality: in.Quality}
	if in.VersionID != "" {
		v, err := id.Decode(id.Version, in.VersionID)
		if err != nil {
			writeProblem(w, r, badRequest("version_id: malformed"))
			return
		}
		req.Version = &v
	}
	caps, ok := in.Capabilities.client()
	if !ok {
		writeProblem(w, r, badRequest("capabilities: too many entries"))
		return
	}
	req.Client = caps
	v, err := a.svc.Ask(r.Context(), p, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *offlineAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.List(r.Context(), p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *offlineAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	cid, ok := pathID(w, r, "copyId", id.OfflineCopy)
	if !ok {
		return
	}
	v, err := a.svc.Get(r.Context(), p, cid)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *offlineAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	cid, ok := pathID(w, r, "copyId", id.OfflineCopy)
	if !ok {
		return
	}
	if err := a.svc.Remove(r.Context(), p, cid); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// offlineTicketLife leaves a copy the time to wait for the Wi-Fi; the phone asks another one after.
const offlineTicketLife = 7 * 24 * time.Hour

func offlineTicketFor(r *http.Request) string { return "offline:" + r.PathValue("copyId") }

// handleTicket gives the phone's download manager an address of this copy's file alone, so that it
// never holds the session's token (audit 2026-12, D5). The rights are checked again when it opens.
func (a *offlineAPI) handleTicket(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	cid, ok := pathID(w, r, "copyId", id.OfflineCopy)
	if !ok {
		return
	}
	if _, err := a.svc.Get(r.Context(), p, cid); err != nil {
		a.fail(w, r, err)
		return
	}
	a.giveTicket(w, r, "/api/v1/files/offline/"+r.PathValue("copyId")+"/", offlineTicketFor(r), offlineTicketLife)
}

// handleFile sends a ready copy; Range lets the phone resume.
func (a *offlineAPI) handleFile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	cid, ok := pathID(w, r, "copyId", id.OfflineCopy)
	if !ok {
		return
	}
	f, err := a.svc.Open(r.Context(), p, cid)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer f.Body.Close()
	h := w.Header()
	h.Set("Content-Type", f.Type)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	h.Set("Cache-Control", "private, no-store")
	// Android's download manager resumes a cut download only with an ETag (tried on a Pixel 9 Pro: without
	// one, the copy started again from zero). A copy's file changes only when it is made again, with a new time.
	h.Set("ETag", fmt.Sprintf(`"%s-%x"`, cid, f.ModTime.UnixNano()))
	http.ServeContent(w, r, f.Name, f.ModTime, f.Body)
}

type offlineProgressIn struct {
	Entries []struct {
		ItemID     string    `json:"item_id"`
		PositionMs int64     `json:"position_ms"`
		DurationMs int64     `json:"duration_ms"`
		Completed  bool      `json:"completed"`
		At         time.Time `json:"at"`
	} `json:"entries"`
}

func (a *offlineAPI) handleProgress(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in offlineProgressIn
	if !decodeJSON(w, r, &in) {
		return
	}
	if len(in.Entries) > 200 {
		writeProblem(w, r, badRequest("entries: 200 at most"))
		return
	}
	entries := make([]offline.ProgressEntry, 0, len(in.Entries))
	for _, e := range in.Entries {
		item, err := id.Decode(id.Item, e.ItemID)
		if err != nil {
			writeProblem(w, r, badRequest("item_id: malformed"))
			return
		}
		if e.At.IsZero() {
			writeProblem(w, r, badRequest("at: required"))
			return
		}
		entries = append(entries, offline.ProgressEntry{Item: item, PositionMs: e.PositionMs, DurationMs: e.DurationMs,
			Completed: e.Completed, At: e.At})
	}
	if err := a.svc.SaveProgress(r.Context(), p, entries); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
