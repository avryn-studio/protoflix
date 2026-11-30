package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules/store"
	"protoflix/server/internal/platform/apierror"
)

// The module store (ADR 0024): what can be installed, and installing it. Every
// route is for an administrator, and everything that changes a module is audited.
type moduleStoreAPI struct {
	*modulesAPI
	store *store.Store
}

var (
	sourceIDPattern = regexp.MustCompile(`^src_[0-9a-f]{16}$`)
	fileTokenRe     = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

func (a *moduleStoreAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/module-store", a.authed(a.admin(a.handleOverview)))
	mux.HandleFunc("POST /api/v1/admin/module-store/check", a.authed(a.admin(a.handleCheck)))
	mux.HandleFunc("POST /api/v1/admin/module-store/install", a.authed(a.admin(a.handleInstall)))
	mux.HandleFunc("POST /api/v1/admin/module-store/sources", a.authed(a.admin(a.handleAddSource)))
	mux.HandleFunc("DELETE /api/v1/admin/module-store/sources/{sourceId}", a.authed(a.admin(a.handleRemoveSource)))
	mux.HandleFunc("POST /api/v1/admin/module-store/files", a.authed(a.admin(a.handleUpload)))
	mux.HandleFunc("POST /api/v1/admin/module-store/files/{token}/install", a.authed(a.admin(a.handleInstallFile)))
	mux.HandleFunc("POST /api/v1/admin/modules/{moduleId}/rollback", a.authed(a.admin(a.handleRollback)))
}

// An installation outlives the request: closing a tab must not stop an update
// half way.
func detached(r *http.Request) context.Context { return context.WithoutCancel(r.Context()) }

// audit keeps a trace. What is done is done: a failure here is logged, and does
// not turn a success into an error.
func (a *moduleStoreAPI) audit(ctx context.Context, p identity.Principal, action string, details map[string]any) {
	if err := a.authAPI.svc.RecordAdminAction(ctx, p, action, "module", details); err != nil {
		a.log.ErrorContext(ctx, "modules: audit", slog.String("action", action), slog.Any("error", err))
	}
}

func (a *moduleStoreAPI) handleOverview(w http.ResponseWriter, _ *http.Request, _ identity.Principal) {
	writeJSON(w, http.StatusOK, a.store.Overview())
}

// handleCheck is the one request that asks repositories what exists.
func (a *moduleStoreAPI) handleCheck(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	ctx, cancel := context.WithTimeout(detached(r), 5*time.Minute)
	defer cancel()
	ov, err := a.store.Check(ctx)
	a.writeEvents(ctx)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

// writeEvents audits what the store did on its own, such as stopping a module
// whose key is revoked.
func (a *moduleStoreAPI) writeEvents(ctx context.Context) {
	if err := WriteModuleEvents(ctx, a.store, a.authAPI.svc); err != nil {
		a.log.ErrorContext(ctx, "modules: audit", slog.Any("error", err))
	}
}

// WriteModuleEvents writes to the audit log what is waiting in the store. Called at
// server start too, for what happened with the server stopped.
func WriteModuleEvents(ctx context.Context, st *store.Store, ids *identity.Service) error {
	events := st.DrainEvents()
	for i, e := range events {
		if err := ids.RecordSystemAction(ctx, e.Action, "module", e.Details); err != nil {
			st.PutBackEvents(events[i:])
			return err
		}
	}
	return nil
}

// respondInstalled audits the outcome of an installation, whichever it was, and
// answers with the module as it now is.
func (a *moduleStoreAPI) respondInstalled(w http.ResponseWriter, r *http.Request, p identity.Principal, moduleID string, details map[string]any, err error) {
	ctx := detached(r)
	details["module"] = moduleID
	a.writeEvents(ctx)
	var rb *store.RolledBack
	if errors.As(err, &rb) {
		details["version"], details["reason"] = rb.Version, rb.Reason
		if v, gerr := a.svc.Get(ctx, moduleID); gerr == nil && v.Installation != nil {
			details["source"], details["official"] = v.Installation.Source, v.Installation.Official
		}
		a.audit(ctx, p, "module.update_failed", details)
		a.writeError(w, r, err)
		return
	}
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	v, err := a.svc.Get(ctx, moduleID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if v.Installation != nil {
		details["version"], details["source"], details["official"] = v.Installation.Version, v.Installation.Source, v.Installation.Official
	}
	a.audit(ctx, p, "module.installed", details)
	writeJSON(w, http.StatusOK, v)
}

func (a *moduleStoreAPI) handleInstall(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Source             string `json:"source"`
		Module             string `json:"module"`
		Sequence           uint64 `json:"sequence"`
		CapabilitiesDigest string `json:"capabilities_digest"`
		AcceptRisk         bool   `json:"accept_risk"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	err := a.store.Install(detached(r), in.Source, in.Module, in.Sequence, in.CapabilitiesDigest, in.AcceptRisk)
	a.respondInstalled(w, r, p, in.Module, map[string]any{"risk_accepted": in.AcceptRisk}, err)
}

func (a *moduleStoreAPI) handleUpload(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		writeProblem(w, r, badRequest("Content-Type: application/octet-stream expected"))
		return
	}
	// Bounded inside: a file cut at the limit fails its checks.
	o, err := a.store.StageFile(idleBody{Reader: r.Body, rc: http.NewResponseController(w)})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (a *moduleStoreAPI) handleInstallFile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	token := r.PathValue("token")
	if !fileTokenRe.MatchString(token) {
		writeProblem(w, r, notFoundProblem())
		return
	}
	var in struct {
		CapabilitiesDigest string `json:"capabilities_digest"`
		AcceptRisk         bool   `json:"accept_risk"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	moduleID, err := a.store.InstallFile(detached(r), token, in.CapabilitiesDigest, in.AcceptRisk)
	a.respondInstalled(w, r, p, moduleID, map[string]any{"risk_accepted": in.AcceptRisk, "from_file": true}, err)
}

func (a *moduleStoreAPI) handleAddSource(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Name       string `json:"name"`
		URL        string `json:"url"`
		PublicKey  string `json:"public_key"`
		AcceptRisk bool   `json:"accept_risk"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if !in.AcceptRisk {
		a.writeError(w, r, store.ErrRisk)
		return
	}
	src, err := a.store.AddSource(in.Name, in.URL, in.PublicKey)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.audit(detached(r), p, "module.source_added", map[string]any{"source": src.ID, "name": src.Name, "url": src.URL})
	writeJSON(w, http.StatusCreated, src)
}

func (a *moduleStoreAPI) handleRemoveSource(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid := r.PathValue("sourceId")
	if !sourceIDPattern.MatchString(sid) {
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "not found"))
		return
	}
	if err := a.store.RemoveSource(sid); err != nil {
		a.writeError(w, r, err)
		return
	}
	a.audit(detached(r), p, "module.source_removed", map[string]any{"source": sid})
	w.WriteHeader(http.StatusNoContent)
}

func (a *moduleStoreAPI) handleRollback(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	mid, ok := a.moduleID(w, r)
	if !ok {
		return
	}
	ctx := detached(r)
	if err := a.store.Rollback(ctx, mid); err != nil {
		a.writeError(w, r, err)
		return
	}
	v, err := a.svc.Get(ctx, mid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	details := map[string]any{"module": mid}
	if v.Installation != nil {
		details["version"], details["source"], details["official"] = v.Installation.Version, v.Installation.Source, v.Installation.Official
	}
	a.audit(ctx, p, "module.rolled_back", details)
	writeJSON(w, http.StatusOK, v)
}
