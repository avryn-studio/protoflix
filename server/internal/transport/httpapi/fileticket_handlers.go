package httpapi

import (
	"context"
	"net/http"
	"time"

	"protoflix/server/internal/identity"
)

// fileTicketOut is an address that opens one file without the session's token.
type fileTicketOut struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// giveTicket answers with the address of target under route, for the caller's session.
func (a *authAPI) giveTicket(w http.ResponseWriter, r *http.Request, route, target string, life time.Duration) {
	token, isBearer := bearerToken(r)
	if !isBearer {
		token = a.readCookie(r, cookieSession)
	}
	t, until, err := a.svc.FileTicket(token, target, life)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, fileTicketOut{URL: route + t, ExpiresAt: until})
}

// ticketed wraps a handler whose caller shows a file ticket in the path instead of a session.
func (a *authAPI) ticketed(target func(*http.Request) string, h func(http.ResponseWriter, *http.Request, identity.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := a.svc.AuthenticateTicket(r.Context(), r.PathValue("ticket"), target(r), a.meta(r))
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		ctx := context.WithValue(withPrincipalLog(r.Context(), p), principalKey{}, p)
		h(w, r.WithContext(ctx), p)
	}
}
