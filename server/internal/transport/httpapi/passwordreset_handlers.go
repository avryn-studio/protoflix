package httpapi

import (
	"net/http"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// The routes of a way back in after a forgotten password (ADR 0056): an administrator asks a code for a
// member; the page the code opens names the account, then sets the new password.
func (a *authAPI) registerPasswordResets(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/accounts/{accountId}/password-resets", a.authed(a.handleCreatePasswordReset))
	mux.HandleFunc("POST /api/v1/auth/password-resets/lookup", a.handleLookupPasswordReset)
	mux.HandleFunc("POST /api/v1/auth/password-resets/redeem", a.withPassword(a.handleRedeemPasswordReset))
}

func (a *authAPI) handleCreatePasswordReset(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	target, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	var in struct {
		// Password is the caller's, for an administrator's account. A client from before sends no body.
		Password string `json:"password"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &in) {
		return
	}
	res, err := a.svc.CreatePasswordReset(r.Context(), p, target, in.Password)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"code":       res.Code,
		"path":       identity.ResetPagePath + "#" + res.Code,
		"expires_at": res.ExpiresAt.Format(time.RFC3339),
	})
}

func (a *authAPI) handleLookupPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	info, err := a.svc.LookupPasswordReset(r.Context(), in.Code, a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email":        info.Email,
		"display_name": info.DisplayName,
		"color":        info.Color,
		"expires_at":   info.ExpiresAt.Format(time.RFC3339),
	})
}

func (a *authAPI) handleRedeemPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code        string      `json:"code"`
		Password    string      `json:"password"`
		Device      deviceJSON  `json:"device"`
		SessionMode sessionMode `json:"session_mode"`
	}
	if !decodeJSON(w, r, &in) || !a.checkMode(w, r, in.SessionMode) {
		return
	}
	g, err := a.svc.RedeemPasswordReset(r.Context(), in.Code, in.Password, in.Device.info(), a.deviceSecret(r), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.respondSession(w, r, http.StatusCreated, g, in.SessionMode)
}
