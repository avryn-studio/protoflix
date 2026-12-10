package httpapi

import (
	"encoding/json"
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/updates"
)

type updatesAPI struct {
	*authAPI
	svc *updates.Service
	// mods holds the switch and the settings (updates.ModuleID); nil in
	// tests without them.
	mods *modules.Service
}

// updateView is the status with the function's switch and settings.
type updateView struct {
	updates.Status
	Feature *modules.Feature `json:"feature,omitempty"`
}

func (a *updatesAPI) view(r *http.Request, st updates.Status) (updateView, error) {
	v := updateView{Status: st}
	if a.mods == nil {
		return v, nil
	}
	f, err := a.mods.Feature(r.Context(), updates.ModuleID)
	if err != nil {
		return v, err
	}
	v.Feature = &f
	return v, nil
}

func (a *updatesAPI) write(w http.ResponseWriter, r *http.Request, code int, st updates.Status) {
	v, err := a.view(r, st)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, code, v)
}

func (a *updatesAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/updates", a.authed(a.admin(a.handleStatus)))
	if a.mods != nil {
		mux.HandleFunc("PATCH /api/v1/admin/updates", a.authed(a.admin(a.handleSettings)))
	}
	mux.HandleFunc("POST /api/v1/admin/updates/check", a.authed(a.admin(a.handleCheck)))
	mux.HandleFunc("POST /api/v1/admin/updates/apply", a.authed(a.admin(a.handleApply)))
	mux.HandleFunc("POST /api/v1/admin/updates/apps/{platform}/take", a.authed(a.admin(a.handleTakeApp)))
}

func (a *updatesAPI) admin(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
			return
		}
		h(w, r, p)
	}
}

func (a *updatesAPI) handleStatus(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	a.write(w, r, http.StatusOK, a.svc.Status())
}

// handleSettings switches updates on or off and sets them, as a module's PATCH.
func (a *updatesAPI) handleSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Enabled  *bool                      `json:"enabled"`
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	who := p.AccountID
	if _, err := a.mods.Update(r.Context(), updates.ModuleID, in.Enabled, in.Settings, &who); err != nil {
		a.writeError(w, r, err)
		return
	}
	a.write(w, r, http.StatusOK, a.svc.Status())
}

func (a *updatesAPI) handleCheck(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	st, err := a.svc.Check(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.write(w, r, http.StatusOK, st)
}

func (a *updatesAPI) handleApply(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Force bool `json:"force"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &in) {
		return
	}
	st, err := a.svc.Apply(in.Force)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	target := ""
	if st.Latest != nil {
		target = st.Latest.Version
	}
	_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "update.requested", "server", map[string]any{"from": st.Current, "to": target, "force": in.Force})
	a.write(w, r, http.StatusAccepted, st)
}

// handleTakeApp is the click that takes a newer build of an app from the channel (ADR 0063).
func (a *updatesAPI) handleTakeApp(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	platform := r.PathValue("platform")
	st, err := a.svc.TakeApp(platform)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	target := ""
	for _, app := range st.Apps {
		if app.Platform == platform && app.Latest != nil {
			target = app.Latest.VersionName
		}
	}
	_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "update.app_requested", platform, map[string]any{"to": target})
	a.write(w, r, http.StatusAccepted, st)
}
