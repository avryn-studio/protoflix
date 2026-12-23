package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/notify/outside"
	"protoflix/server/internal/platform/apierror"
)

// notifyOutsideAPI: the administrator's destinations outside ProtoFlix (ADR
// 0034). An address or a token comes in and never goes out again; only a
// webhook's signing secret is shown, once, by the answer that makes it.
type notifyOutsideAPI struct {
	*authAPI
	svc *outside.Service
}

func (a *notifyOutsideAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/notification-destinations", a.authed(a.adminOnly(a.handleList)))
	mux.HandleFunc("POST /api/v1/admin/notification-destinations", a.withPassword(a.authed(a.adminOnly(a.handleCreate))))
	mux.HandleFunc("PATCH /api/v1/admin/notification-destinations/{destinationId}", a.withPassword(a.authed(a.adminOnly(a.handleUpdate))))
	mux.HandleFunc("DELETE /api/v1/admin/notification-destinations/{destinationId}", a.authed(a.adminOnly(a.handleDelete)))
	mux.HandleFunc("POST /api/v1/admin/notification-destinations/{destinationId}/test", a.authed(a.adminOnly(a.handleTest)))
}

func (a *notifyOutsideAPI) adminOnly(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
			return
		}
		h(w, r, p)
	}
}

func (a *notifyOutsideAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.List(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"destinations": list, "events": a.svc.Events()})
}

type destinationAnswer struct {
	Destination outside.View `json:"destination"`
	// Secret signs a webhook's messages: in this answer only.
	Secret string `json:"secret,omitempty"`
}

func (a *notifyOutsideAPI) handleCreate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in outside.Input
	if !decodeJSON(w, r, &in) {
		return
	}
	v, secret, err := a.svc.Create(r.Context(), p, in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.audit(r, p, "added", v)
	writeJSON(w, http.StatusCreated, destinationAnswer{Destination: v, Secret: secret})
}

func (a *notifyOutsideAPI) handleUpdate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in outside.Input
	if !decodeJSON(w, r, &in) {
		return
	}
	v, secret, err := a.svc.Update(r.Context(), p, r.PathValue("destinationId"), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.audit(r, p, "updated", v)
	writeJSON(w, http.StatusOK, destinationAnswer{Destination: v, Secret: secret})
}

func (a *notifyOutsideAPI) audit(r *http.Request, p identity.Principal, what string, v outside.View) {
	_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "notification_destination."+what, "notification_destination",
		map[string]any{"destination": v.ID, "kind": v.Kind, "name": v.Name, "local_network": v.LocalNetwork, "enabled": v.Enabled})
}

func (a *notifyOutsideAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	did := r.PathValue("destinationId")
	if err := a.svc.Delete(r.Context(), p, did); err != nil {
		a.writeError(w, r, err)
		return
	}
	_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "notification_destination.removed", "notification_destination", map[string]any{"destination": did})
	w.WriteHeader(http.StatusNoContent)
}

// handleTest answers 200 either way: a service that refuses is the trial's
// result, not a failure of this request.
func (a *notifyOutsideAPI) handleTest(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	reason, err := a.svc.Test(r.Context(), p, r.PathValue("destinationId"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": reason == "", "error": reason})
}
