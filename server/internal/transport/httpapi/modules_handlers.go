package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/apierror"
)

// headerConfirmPurge must repeat the module's id: erasing is never one
// accidental click away.
const headerConfirmPurge = "X-Confirm-Purge"

type modulesAPI struct {
	*authAPI
	svc *modules.Service
}

var moduleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_.]{1,63}$`)

func (a *modulesAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/modules", a.authed(a.handleActive))
	mux.HandleFunc("GET /api/v1/admin/modules", a.authed(a.admin(a.handleList)))
	mux.HandleFunc("GET /api/v1/admin/modules/{moduleId}", a.authed(a.admin(a.handleGet)))
	mux.HandleFunc("PATCH /api/v1/admin/modules/{moduleId}", a.authed(a.admin(a.handleUpdate)))
	mux.HandleFunc("POST /api/v1/admin/modules/{moduleId}/purge", a.authed(a.admin(a.handlePurge)))
}

func (a *modulesAPI) handlePurge(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	mid, ok := a.moduleID(w, r)
	if !ok {
		return
	}
	who := p.AccountID
	err := a.svc.Purge(r.Context(), mid, r.Header.Get(headerConfirmPurge), &who, func(ctx context.Context) error {
		return a.authAPI.svc.RecordAdminAction(ctx, p, "module.purged", "module", map[string]any{"module": mid})
	})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *modulesAPI) admin(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
			return
		}
		h(w, r, p)
	}
}

func (a *modulesAPI) handleActive(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	ids, err := a.svc.Active(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ids)
}

func (a *modulesAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	views, err := a.svc.List(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	// Each module's words in the admin's language, when its manifest has them.
	l := a.textLocale(r, p)
	for i := range views {
		views[i] = views[i].In(l)
	}
	writeJSON(w, http.StatusOK, views)
}

func (a *modulesAPI) moduleID(w http.ResponseWriter, r *http.Request) (string, bool) {
	v := r.PathValue("moduleId")
	// A function of the server is set where it is used, not here.
	if !moduleIDPattern.MatchString(v) || a.svc.IsCore(v) {
		writeProblem(w, r, notFoundProblem())
		return "", false
	}
	return v, true
}

func (a *modulesAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	mid, ok := a.moduleID(w, r)
	if !ok {
		return
	}
	v, err := a.svc.Get(r.Context(), mid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v.In(a.textLocale(r, p)))
}

func (a *modulesAPI) handleUpdate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	mid, ok := a.moduleID(w, r)
	if !ok {
		return
	}
	var in struct {
		Enabled  *bool                      `json:"enabled"`
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	who := p.AccountID
	v, err := a.svc.Update(r.Context(), mid, in.Enabled, in.Settings, &who)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v.In(a.textLocale(r, p)))
}
