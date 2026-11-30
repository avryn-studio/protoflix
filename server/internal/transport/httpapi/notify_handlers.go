package httpapi

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/apierror"
)

// notifyAPI serves what an account hears of without looking (ADR 0034).
type notifyAPI struct {
	*authAPI
	svc *notify.Service
}

func (a *notifyAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/notifications", a.authed(a.handleList))
	mux.HandleFunc("PUT /api/v1/me/devices/current/push", a.authed(a.handlePutPush))
	mux.HandleFunc("DELETE /api/v1/me/devices/current/push", a.authed(a.handleDeletePush))
}

func (a *notifyAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			writeProblem(w, r, badRequest("limit: 1 to 100"))
			return
		}
		limit = n
	}
	list, err := a.svc.List(r.Context(), p, r.URL.Query().Get("after"), limit)
	if errors.Is(err, notify.ErrBadCursor) {
		writeProblem(w, r, badRequest("after: not a notification id"))
		return
	}
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

type pushRegistration struct {
	Handle string `json:"handle"`
	Key    string `json:"key"` // base64, 32 bytes
}

func (a *notifyAPI) handlePutPush(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in pushRegistration
	if !decodeJSON(w, r, &in) {
		return
	}
	key, err := base64.StdEncoding.DecodeString(in.Key)
	if err != nil {
		writeProblem(w, r, badRequest("key: base64 expected"))
		return
	}
	switch err := a.svc.Register(r.Context(), p, in.Handle, key); {
	case errors.Is(err, notify.ErrNoPush):
		writeProblem(w, r, apierror.New(http.StatusConflict, "push_disabled", "This server sends no push: the app checks it now and then"))
	case errors.Is(err, notify.ErrNoDevice):
		writeProblem(w, r, apierror.New(http.StatusConflict, "no_device", "This session is tied to no device"))
	case errors.Is(err, notify.ErrBadPush):
		writeProblem(w, r, badRequest("a handle and a 32-byte key are expected"))
	case err != nil:
		a.writeError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *notifyAPI) handleDeletePush(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.svc.Unregister(r.Context(), p); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
