package httpapi

import (
	"io"
	"net/http"
	"strconv"

	"protoflix/server/internal/accountexport"
	"protoflix/server/internal/identity"
)

// exportAPI gives an account a copy of its data (audit V1, 7.6).
type exportAPI struct {
	*authAPI
	svc *accountexport.Service
}

func (a *exportAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/export", a.authed(a.handleStatus))
	mux.HandleFunc("POST /api/v1/me/export", a.withPassword(a.authed(a.handleStart)))
	mux.HandleFunc("GET /api/v1/me/export/archive", a.authed(a.handleArchive))
}

func (a *exportAPI) handleStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	writeJSON(w, http.StatusOK, a.svc.Status(p.AccountID))
}

// handleStart asks for the password: a stolen session alone must not carry
// away everything the account has.
func (a *exportAPI) handleStart(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.authAPI.svc.ConfirmPassword(r.Context(), p, in.Password); err != nil {
		a.writeError(w, r, err)
		return
	}
	st, err := a.svc.Start(r.Context(), p.AccountID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, st)
}

func (a *exportAPI) handleArchive(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	f, st, err := a.svc.Open(p.AccountID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size, 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="protoflix-mes-donnees-`+st.ReadyAt.Format("2006-01-02")+`.zip"`)
	_, _ = io.Copy(w, f)
}
