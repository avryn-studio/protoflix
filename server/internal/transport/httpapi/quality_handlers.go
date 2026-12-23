package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/quality"
)

// qualityAPI serves quality control to the administrator (ADR 0072). While the
// module is off, every route answers module_disabled.
type qualityAPI struct {
	guardianAPI
	svc *quality.Service
}

func (a *qualityAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/quality", a.authed(a.admin(a.handleOverview)))
	mux.HandleFunc("POST /api/v1/admin/quality/check", a.authed(a.admin(a.handleCheck)))
	mux.HandleFunc("GET /api/v1/admin/quality/findings", a.authed(a.admin(a.handleFindings)))
	mux.HandleFunc("PUT /api/v1/admin/quality/findings/{findingId}/ignored", a.authed(a.admin(a.handleIgnore(true))))
	mux.HandleFunc("DELETE /api/v1/admin/quality/findings/{findingId}/ignored", a.authed(a.admin(a.handleIgnore(false))))
	mux.HandleFunc("GET /api/v1/admin/quality/files", a.authed(a.admin(a.handleFiles)))
	mux.HandleFunc("POST /api/v1/admin/quality/files/{fileId}/read", a.authed(a.admin(a.handleRead)))
}

func (a *qualityAPI) fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *quality.Error
	if errors.As(err, &e) {
		writeProblem(w, r, apierror.New(e.Status, apierror.Code(e.Code), e.Message))
		return
	}
	logRequestError(r, a.log, slog.LevelError, "quality: request failed", err, http.StatusInternalServerError, string(apierror.CodeInternal))
	writeProblem(w, r, apierror.New(http.StatusInternalServerError, apierror.CodeInternal, "Internal error"))
}

func (a *qualityAPI) handleOverview(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	v, err := a.svc.Overview(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *qualityAPI) handleFindings(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	q := r.URL.Query()
	l, err := a.svc.Findings(r.Context(), quality.Kind(q.Get("kind")), q.Get("ignored") == "true")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (a *qualityAPI) handleFiles(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	l, err := a.svc.Files(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (a *qualityAPI) handleCheck(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	a.job(w, r, a.svc.CheckNow)
}

func (a *qualityAPI) handleRead(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	file, ok := pathID(w, r, "fileId", id.File)
	if !ok {
		return
	}
	a.job(w, r, func(ctx context.Context) (string, error) { return a.svc.AskRead(ctx, file) })
}

func (a *qualityAPI) job(w http.ResponseWriter, r *http.Request, start func(context.Context) (string, error)) {
	job, err := start(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job})
}

func (a *qualityAPI) handleIgnore(ignored bool) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
		finding, ok := pathID(w, r, "findingId", id.QualityFinding)
		if !ok {
			return
		}
		if err := a.svc.SetIgnored(r.Context(), finding, ignored); err != nil {
			a.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
