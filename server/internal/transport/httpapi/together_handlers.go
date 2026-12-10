package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/together"
)

// togetherAPI serves synced playback (ADR 0064).
type togetherAPI struct {
	*authAPI
	svc *together.Service
}

func (a *togetherAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/together/rooms", a.authed(a.handleCreate))
	mux.HandleFunc("POST /api/v1/together/join", a.authed(a.handleJoin))
	mux.HandleFunc("GET /api/v1/together/rooms/{roomId}", a.authed(a.handleGet))
	mux.HandleFunc("POST /api/v1/together/rooms/{roomId}/actions", a.authed(a.handleAct))
	mux.HandleFunc("POST /api/v1/together/rooms/{roomId}/heartbeat", a.authed(a.handleBeat))
	mux.HandleFunc("DELETE /api/v1/together/rooms/{roomId}/members/me", a.authed(a.handleLeave))
}

func (a *togetherAPI) reply(w http.ResponseWriter, r *http.Request, status int, rep together.Reply, err error) {
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, status, rep)
}

func (a *togetherAPI) handleCreate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in together.Action
	if !decodeJSON(w, r, &in) {
		return
	}
	rep, err := a.svc.Create(r.Context(), p, in)
	a.reply(w, r, http.StatusCreated, rep, err)
}

func (a *togetherAPI) handleJoin(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	rep, err := a.svc.Join(r.Context(), p, in.Code)
	a.reply(w, r, http.StatusOK, rep, err)
}

func (a *togetherAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	rep, err := a.svc.Get(p, r.PathValue("roomId"))
	a.reply(w, r, http.StatusOK, rep, err)
}

func (a *togetherAPI) handleAct(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in together.Action
	if !decodeJSON(w, r, &in) {
		return
	}
	rep, err := a.svc.Act(r.Context(), p, r.PathValue("roomId"), in)
	a.reply(w, r, http.StatusOK, rep, err)
}

func (a *togetherAPI) handleBeat(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in together.Beat
	if !decodeJSON(w, r, &in) {
		return
	}
	rep, err := a.svc.Heartbeat(p, r.PathValue("roomId"), in)
	a.reply(w, r, http.StatusOK, rep, err)
}

func (a *togetherAPI) handleLeave(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.svc.Leave(p, r.PathValue("roomId")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
