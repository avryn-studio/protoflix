package httpapi

import (
	"net/http"
	"time"

	"protoflix/server/internal/identity"
)

// The routes of signing in a device by a code shown on it.
func (a *authAPI) registerPairing(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/pairings", a.handleStartPairing)
	mux.HandleFunc("POST /api/v1/auth/pairings/poll", a.handlePollPairing)
	mux.HandleFunc("POST /api/v1/me/pairings", a.authed(a.handleApprovePairing))
	mux.HandleFunc("POST /api/v1/me/pairings/lookup", a.authed(a.handleLookupPairing))
}

func (a *authAPI) handleStartPairing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Device deviceJSON `json:"device"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := a.svc.StartPairing(r.Context(), in.Device.info(), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := map[string]any{
		"code":        identity.FormatPairingCode(p.Code),
		"poll_token":  p.PollToken,
		"expires_at":  p.ExpiresAt.Format(time.RFC3339),
		"interval_ms": identity.PairingPollEvery.Milliseconds(),
	}
	// The address a phone opens from anywhere, when the admin gave one (welcome module, ADR 0040): the TV
	// reaches the server by its home address, which a phone on mobile data cannot open.
	if a.welcome != nil {
		if wi, on := a.welcome.Current(); on && wi.PublicURL != "" {
			out["public_url"] = wi.PublicURL
		}
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *authAPI) handlePollPairing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PollToken string `json:"poll_token"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	g, pending, err := a.svc.PollPairing(r.Context(), in.PollToken, a.deviceSecret(r), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if pending {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	// Only a device polls: its session is always a token, never a cookie.
	a.respondSession(w, r, http.StatusCreated, g, "token")
}

func (a *authAPI) handleLookupPairing(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	dev, err := a.svc.LookupPairing(r.Context(), p, in.Code)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device_name": dev.Name, "remote": dev.Remote})
}

func (a *authAPI) handleApprovePairing(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	dev, err := a.svc.ApprovePairing(r.Context(), p, in.Code, a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"device_name": dev.Name})
}
