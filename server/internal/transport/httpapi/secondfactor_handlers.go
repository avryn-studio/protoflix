package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Double authentication (ADR 0060).
func (a *authAPI) registerSecondFactor(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/second-factor", a.handleCompleteSecondFactor)
	mux.HandleFunc("POST /api/v1/me/second-factor", a.withPassword(a.authed(a.handleStartSecondFactor)))
	mux.HandleFunc("POST /api/v1/me/second-factor/confirm", a.authed(a.handleConfirmSecondFactor))
	mux.HandleFunc("POST /api/v1/me/second-factor/recovery-codes", a.withPassword(a.authed(a.handleRecoveryCodes)))
	mux.HandleFunc("POST /api/v1/me/second-factor/disable", a.withPassword(a.authed(a.handleDisableSecondFactor)))
	mux.HandleFunc("DELETE /api/v1/accounts/{accountId}/second-factor", a.authed(a.handleDisableSecondFactorOf))
}

type recoveryCodesJSON struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

func (a *authAPI) handleCompleteSecondFactor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge   string      `json:"challenge"`
		Code        string      `json:"code"`
		SessionMode sessionMode `json:"session_mode"`
	}
	if !decodeJSON(w, r, &in) || !a.checkMode(w, r, in.SessionMode) {
		return
	}
	g, err := a.svc.CompleteSecondFactor(r.Context(), in.Challenge, in.Code, a.deviceSecret(r), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.respondSession(w, r, http.StatusCreated, g, in.SessionMode)
}

type passwordJSON struct {
	Password string `json:"password"`
}

func (a *authAPI) handleStartSecondFactor(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in passwordJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	e, err := a.svc.StartSecondFactor(r.Context(), p, in.Password)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, struct {
		Secret string `json:"secret"`
		URI    string `json:"otpauth_uri"`
	}{e.Secret, e.URI})
}

func (a *authAPI) handleConfirmSecondFactor(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	codes, err := a.svc.ConfirmSecondFactor(r.Context(), p, in.Code)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, recoveryCodesJSON{codes})
}

func (a *authAPI) handleRecoveryCodes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in passwordJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	codes, err := a.svc.NewRecoveryCodes(r.Context(), p, in.Password)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, recoveryCodesJSON{codes})
}

func (a *authAPI) handleDisableSecondFactor(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in passwordJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.DisableSecondFactor(r.Context(), p, in.Password); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) handleDisableSecondFactorOf(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	target, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	if err := a.svc.DisableSecondFactorOf(r.Context(), p, target); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
