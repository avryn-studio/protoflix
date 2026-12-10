package httpapi

import (
	"errors"
	"net/http"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/workerapi"
)

// The remote workers, for an administrator (ADR 0020, V2 step 3a): enroll one
// (its token is shown once), list them, revoke one.
type workersAPI struct {
	*authAPI
	store workerapi.Store
	// pin is the hash of the installation key, carried by each token.
	pin []byte
	// open: the internal API listens (PROTOFLIX_INTERNAL_ADDR); a worker
	// enrolled without it has nowhere to go yet.
	open bool
}

func (a *workersAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/workers", a.authed(a.adminOnly(a.handleList)))
	mux.HandleFunc("POST /api/v1/admin/workers", a.authed(a.adminOnly(a.handleEnroll)))
	mux.HandleFunc("DELETE /api/v1/admin/workers/{id}", a.authed(a.adminOnly(a.handleRevoke)))
}

func (a *workersAPI) adminOnly(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
			return
		}
		h(w, r, p)
	}
}

type workerView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt *time.Time `json:"last_seen_at"`
	Version    string     `json:"version"`
	Types      []string   `json:"types"`
}

func toWorkerView(w workerapi.Worker) workerView {
	t := w.Types
	if t == nil {
		t = []string{}
	}
	return workerView{ID: id.Encode(id.Worker, w.ID), Name: w.Name, CreatedAt: w.CreatedAt, LastSeenAt: w.LastSeenAt, Version: w.Version, Types: t}
}

func (a *workersAPI) handleList(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	list, err := a.store.List(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]workerView, 0, len(list))
	for _, wk := range list {
		out = append(out, toWorkerView(wk))
	}
	writeJSON(w, http.StatusOK, map[string]any{"workers": out, "internal_api": a.open})
}

func (a *workersAPI) handleEnroll(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	wk, token, err := workerapi.Enroll(r.Context(), a.store, in.Name, a.pin, time.Now())
	switch {
	case errors.Is(err, workerapi.ErrBadName):
		writeProblem(w, r, apierror.New(http.StatusUnprocessableEntity, "validation_failed", err.Error()))
		return
	case errors.Is(err, workerapi.ErrNameTaken):
		writeProblem(w, r, apierror.New(http.StatusConflict, "name_taken", err.Error()))
		return
	case err != nil:
		a.writeError(w, r, err)
		return
	}
	_ = a.svc.RecordAdminAction(r.Context(), p, "worker.enrolled", "worker", map[string]any{"worker": id.Encode(id.Worker, wk.ID), "name": wk.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"worker": toWorkerView(wk), "token": token, "internal_api": a.open})
}

func (a *workersAPI) handleRevoke(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	wid, err := id.Decode(id.Worker, r.PathValue("id"))
	if err != nil {
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "no such worker"))
		return
	}
	if err := a.store.Revoke(r.Context(), wid); errors.Is(err, workerapi.ErrNotFound) {
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "no such worker"))
		return
	} else if err != nil {
		a.writeError(w, r, err)
		return
	}
	_ = a.svc.RecordAdminAction(r.Context(), p, "worker.revoked", "worker", map[string]any{"worker": id.Encode(id.Worker, wid)})
	w.WriteHeader(http.StatusNoContent)
}
