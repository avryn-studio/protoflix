package httpapi

import (
	"net/http"
	"strings"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/screensaver"
)

// screensaverAPI serves the TV screensaver's scene (ADR 0043).
type screensaverAPI struct {
	*authAPI
	svc *screensaver.Service
}

func (a *screensaverAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/screensaver/scene", a.authed(a.handleScene))
}

func (a *screensaverAPI) handleScene(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if _, _, ok := client(w, r); !ok {
		return
	}
	sc, err := a.svc.Scene(r.Context(), p, a.language(r, p))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, sc)
}

// language words Home Assistant's values: the account's, else the server's,
// else what the TV asks for.
func (a *screensaverAPI) language(r *http.Request, p identity.Principal) string {
	if acc, _, _, err := a.authAPI.svc.Me(r.Context(), p); err == nil && acc.Locale != "" {
		return acc.Locale
	}
	if l, _ := a.authAPI.svc.DefaultLocale(r.Context()); l != "" {
		return l
	}
	l := r.Header.Get("Accept-Language")
	if i := strings.IndexAny(l, ",;"); i >= 0 {
		l = l[:i]
	}
	return strings.TrimSpace(l)
}
