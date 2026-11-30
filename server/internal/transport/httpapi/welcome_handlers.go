package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/welcome"
)

// welcomeAPI serves the welcome of friends and family (ADR 0040).
type welcomeAPI struct {
	*authAPI
	svc *welcome.Service
}

func (a *welcomeAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/welcome", a.authed(a.handleGet))
	mux.HandleFunc("POST /api/v1/me/welcome/speed", a.authed(a.handleSpeed))
	mux.HandleFunc("GET /api/v1/admin/welcome/checks", a.authed(a.handleChecks))
}

func (a *welcomeAPI) handleGet(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	info, on := a.svc.Current()
	if !on {
		a.writeError(w, r, welcome.ErrOff)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (a *welcomeAPI) handleSpeed(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		DownBps int64  `json:"down_bps"`
		RttMs   int64  `json:"rtt_ms"`
		Device  string `json:"device"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	c, err := a.svc.Record(r.Context(), p, in.DownBps, in.RttMs, in.Device)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (a *welcomeAPI) handleChecks(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.Latest(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}
