package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/system"
)

// serverAPI serves the machine's state to the admin.
type serverAPI struct {
	*authAPI
	svc *system.Service
}

func (a *serverAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/server", a.authed(a.handleReport))
}

func (a *serverAPI) handleReport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.IsAdmin() {
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
		return
	}
	// Its words (the places' labels) in the admin's language.
	writeJSON(w, http.StatusOK, a.svc.Report(r.Context()).In(a.textLocale(r, p)))
}
