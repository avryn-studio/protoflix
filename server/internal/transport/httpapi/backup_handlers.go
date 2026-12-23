package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"protoflix/server/internal/backup"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
)

// backupAPI serves the encrypted backups to the admin (ADR 0070). What could
// send the server's data elsewhere asks for the password: a stolen session
// alone must not carry the database away.
type backupAPI struct {
	guardianAPI // its admin check
	svc         *backup.Service
}

func (a *backupAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/backup", a.authed(a.admin(a.handleView)))
	mux.HandleFunc("PUT /api/v1/admin/backup/schedule", a.authed(a.admin(a.handleSchedule)))
	mux.HandleFunc("PUT /api/v1/admin/backup/key", a.withPassword(a.authed(a.admin(a.handleSetKey))))
	mux.HandleFunc("POST /api/v1/admin/backup/key/check", a.withPassword(a.authed(a.admin(a.handleCheckKey))))
	mux.HandleFunc("POST /api/v1/admin/backup/destinations", a.withPassword(a.authed(a.admin(a.handleAdd))))
	mux.HandleFunc("PUT /api/v1/admin/backup/destinations/{destinationId}", a.withPassword(a.authed(a.admin(a.handleChange))))
	mux.HandleFunc("DELETE /api/v1/admin/backup/destinations/{destinationId}", a.authed(a.admin(a.handleDelete)))
	mux.HandleFunc("POST /api/v1/admin/backup/run", a.authed(a.admin(a.handleRun)))
}

func (a *backupAPI) fail(w http.ResponseWriter, r *http.Request, err error) {
	var be *backup.Error
	if errors.As(err, &be) {
		writeProblem(w, r, apierror.New(be.Status, apierror.Code(be.Code), be.Message))
		return
	}
	a.writeError(w, r, err)
}

// done records the action and answers with the new state.
func (a *backupAPI) done(w http.ResponseWriter, r *http.Request, p identity.Principal, action string, details map[string]any) {
	if err := a.authAPI.svc.RecordAdminAction(r.Context(), p, action, "server", details); err != nil {
		a.log.WarnContext(r.Context(), "backup: action not recorded", slog.Any("error", err))
	}
	a.handleView(w, r, p)
}

func (a *backupAPI) handleView(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	v, err := a.svc.View(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *backupAPI) handleSchedule(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in backup.Schedule
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.SetSchedule(r.Context(), in); err != nil {
		a.fail(w, r, err)
		return
	}
	a.done(w, r, p, "backup.schedule_changed", map[string]any{"enabled": in.Enabled, "every_days": in.EveryDays, "hour": in.Hour})
}

func (a *backupAPI) handleSetKey(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		RecoveryKey string `json:"recovery_key"`
		Password    string `json:"password"`
	}
	if !decodeJSON(w, r, &in) || !a.confirmed(w, r, p, in.Password) {
		return
	}
	if err := a.svc.SetRecoveryKey(r.Context(), in.RecoveryKey); err != nil {
		a.fail(w, r, err)
		return
	}
	a.done(w, r, p, "backup.key_changed", nil)
}

func (a *backupAPI) handleCheckKey(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		RecoveryKey string `json:"recovery_key"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	keyID, matches, err := a.svc.CheckRecoveryKey(r.Context(), in.RecoveryKey)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": keyID, "matches": matches})
}

type destinationInput struct {
	backup.Input
	Password string `json:"password"`
}

func (a *backupAPI) handleAdd(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.save(w, r, p, nil)
}

func (a *backupAPI) handleChange(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if d, ok := pathID(w, r, "destinationId", id.BackupDestination); ok {
		a.save(w, r, p, &d)
	}
}

func (a *backupAPI) save(w http.ResponseWriter, r *http.Request, p identity.Principal, at *id.ID) {
	var in destinationInput
	if !decodeJSON(w, r, &in) || !a.confirmed(w, r, p, in.Password) {
		return
	}
	d, err := a.svc.SaveDestination(r.Context(), at, in.Input)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.done(w, r, p, "backup.destination_saved", map[string]any{"destination": id.Encode(id.BackupDestination, d), "kind": string(in.Kind)})
}

func (a *backupAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	d, ok := pathID(w, r, "destinationId", id.BackupDestination)
	if !ok {
		return
	}
	if err := a.svc.DeleteDestination(r.Context(), d); err != nil {
		a.fail(w, r, err)
		return
	}
	a.done(w, r, p, "backup.destination_removed", map[string]any{"destination": id.Encode(id.BackupDestination, d)})
}

func (a *backupAPI) handleRun(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	job, err := a.svc.BackUpNow(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job})
}

func (a *backupAPI) confirmed(w http.ResponseWriter, r *http.Request, p identity.Principal, password string) bool {
	if err := a.authAPI.svc.ConfirmPassword(r.Context(), p, password); err != nil {
		a.writeError(w, r, err)
		return false
	}
	return true
}
