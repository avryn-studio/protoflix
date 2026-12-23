package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/remote"
)

// remoteAPI relays a phone's commands to a TV (ADR 0044).
type remoteAPI struct {
	*authAPI
	svc *remote.Service
}

func (a *remoteAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/remote/devices", a.authed(a.handleTargets))
	mux.HandleFunc("PUT /api/v1/remote/devices/current", a.authed(a.handleAnnounce))
	mux.HandleFunc("DELETE /api/v1/remote/devices/current", a.authed(a.handleLeave))
	mux.HandleFunc("DELETE /api/v1/remote/devices/current/refusals", a.authed(a.handleWelcome))
	mux.HandleFunc("GET /api/v1/remote/devices/current/grants", a.authed(a.handleGrants))
	mux.HandleFunc("DELETE /api/v1/remote/devices/current/grants/{accountId}", a.authed(a.handleRevoke))
	mux.HandleFunc("POST /api/v1/remote/devices/{deviceId}/commands", a.authed(a.handleCommand))
	mux.HandleFunc("POST /api/v1/remote/devices/{deviceId}/system", a.authed(a.handlePair))
	mux.HandleFunc("PUT /api/v1/remote/devices/{deviceId}/system", a.authed(a.handlePairCode))
	mux.HandleFunc("DELETE /api/v1/remote/devices/{deviceId}/system", a.authed(a.handleUnpair))
	mux.HandleFunc("POST /api/v1/remote/requests/{requestId}", a.authed(a.handleAnswer))
}

func (a *remoteAPI) handleTargets(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.Query().Get("known") != "true" {
		writeJSON(w, http.StatusOK, a.svc.Targets(p))
		return
	}
	ts, err := a.svc.Known(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (a *remoteAPI) handleWelcome(w http.ResponseWriter, _ *http.Request, p identity.Principal) {
	a.svc.Welcome(p)
	w.WriteHeader(http.StatusNoContent)
}

type announceJSON struct {
	CanLaunch bool            `json:"can_launch"`
	State     json.RawMessage `json:"state"`
}

func (a *remoteAPI) handleAnnounce(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in announceJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.Announce(r.Context(), p, remote.Announce{CanLaunch: in.CanLaunch, State: in.State}); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *remoteAPI) handleLeave(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.svc.Leave(p)
	w.WriteHeader(http.StatusNoContent)
}

type grantJSON struct {
	AccountID   string    `json:"account_id"`
	AccountName string    `json:"account_name"`
	CreatedAt   time.Time `json:"created_at"`
}

func (a *remoteAPI) handleGrants(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	gs, err := a.svc.Grants(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]grantJSON, len(gs))
	for i, g := range gs {
		out[i] = grantJSON{AccountID: id.Encode(id.Account, g.Account), AccountName: g.AccountName, CreatedAt: g.CreatedAt}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *remoteAPI) handleRevoke(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	acc, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	if err := a.svc.Revoke(r.Context(), p, acc); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *remoteAPI) handleCommand(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	dev, ok := pathID(w, r, "deviceId", id.Device)
	if !ok {
		return
	}
	var cmd remote.Command
	if !decodeJSON(w, r, &cmd) {
		return
	}
	res, err := a.svc.Send(r.Context(), p, dev, cmd)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, res)
}

// handlePair makes the TV show a code, to drive all its apps and not only ProtoFlix.
func (a *remoteAPI) handlePair(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.onSystem(w, r, func(dev id.ID) error { return a.svc.PairSystem(r.Context(), p, dev) })
}

func (a *remoteAPI) handlePairCode(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	a.onSystem(w, r, func(dev id.ID) error { return a.svc.FinishSystem(r.Context(), p, dev, in.Code) })
}

func (a *remoteAPI) handleUnpair(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.onSystem(w, r, func(dev id.ID) error { return a.svc.ForgetSystem(r.Context(), p, dev) })
}

func (a *remoteAPI) onSystem(w http.ResponseWriter, r *http.Request, do func(id.ID) error) {
	dev, ok := pathID(w, r, "deviceId", id.Device)
	if !ok {
		return
	}
	if err := do(dev); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type answerJSON struct {
	Accept bool `json:"accept"`
}

func (a *remoteAPI) handleAnswer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in answerJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.Answer(r.Context(), p, r.PathValue("requestId"), in.Accept); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
