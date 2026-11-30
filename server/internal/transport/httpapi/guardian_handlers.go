package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"protoflix/server/internal/guardian"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
)

// guardianAPI serves the library guardian to the admin (ADR 0032).
type guardianAPI struct {
	*authAPI
	svc    *guardian.Service
	verify func(ctx context.Context) (string, error)
}

func (a *guardianAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/guardian", a.authed(a.admin(a.handleOverview)))
	mux.HandleFunc("GET /api/v1/admin/guardian/disks/{diskId}/loss", a.authed(a.admin(a.handleLoss)))
	mux.HandleFunc("GET /api/v1/admin/guardian/files", a.authed(a.admin(a.handleFiles)))
	mux.HandleFunc("POST /api/v1/admin/guardian/verify", a.authed(a.admin(a.handleVerify)))
	mux.HandleFunc("POST /api/v1/admin/guardian/files/{fileId}/accept", a.authed(a.admin(a.handleAccept)))
	mux.HandleFunc("POST /api/v1/admin/guardian/alerts/{alertId}/acknowledge", a.authed(a.admin(a.handleAcknowledge)))
	mux.HandleFunc("GET /api/v1/admin/guardian/sources/{sourceId}/sha256sums", a.authed(a.admin(a.handleSums)))
}

// admin lets only administrators through.
func (a *guardianAPI) admin(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
			return
		}
		h(w, r, p)
	}
}

func (a *guardianAPI) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, guardian.ErrNotFound):
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "Resource not found"))
	case errors.Is(err, guardian.ErrNothingToAccept):
		writeProblem(w, r, apierror.New(http.StatusConflict, "nothing_to_accept", "the file has no other content to accept"))
	default:
		logRequestError(r, a.log, slog.LevelError, "guardian: request failed", err, http.StatusInternalServerError, string(apierror.CodeInternal))
		writeProblem(w, r, apierror.New(http.StatusInternalServerError, apierror.CodeInternal, "Internal error"))
	}
}

func (a *guardianAPI) handleOverview(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	ov, err := a.svc.Overview(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (a *guardianAPI) handleLoss(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	disk, ok := pathID(w, r, "diskId", id.Disk)
	if !ok {
		return
	}
	d, err := a.svc.DiskLoss(r.Context(), disk)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *guardianAPI) handleFiles(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	list, err := a.svc.ProblemFiles(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *guardianAPI) handleVerify(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	if !a.svc.Enabled() {
		writeProblem(w, r, apierror.New(http.StatusConflict, "guardian_disabled", "checksums are off (PROTOFLIX_GUARDIAN_RATE_MIB=0)"))
		return
	}
	if a.verify == nil {
		writeProblem(w, r, apierror.New(http.StatusServiceUnavailable, "unavailable", "no job queue"))
		return
	}
	job, err := a.verify(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job})
}

func (a *guardianAPI) handleAccept(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	file, ok := pathID(w, r, "fileId", id.File)
	if !ok {
		return
	}
	if err := a.svc.Accept(r.Context(), file); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *guardianAPI) handleAcknowledge(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	alert, ok := pathID(w, r, "alertId", id.GuardianEvent)
	if !ok {
		return
	}
	if err := a.svc.Acknowledge(r.Context(), alert); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *guardianAPI) handleSums(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	src, ok := pathID(w, r, "sourceId", id.Source)
	if !ok {
		return
	}
	// Written as it is read: a large library is a long list.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="SHA256SUMS"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := a.svc.SourceSums(r.Context(), src, w); err != nil {
		if errors.Is(err, guardian.ErrNotFound) {
			w.Header().Del("Content-Disposition")
		}
		a.fail(w, r, err)
	}
}
