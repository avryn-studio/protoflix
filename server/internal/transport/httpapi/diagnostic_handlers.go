package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"protoflix/server/internal/diagnostic"
	"protoflix/server/internal/identity"
)

// diagnosticAPI serves the diagnostic bundle (ADR 0053): what describes the
// server and its last log lines, each text reduced as in an error report.
type diagnosticAPI struct {
	*authAPI
	svc *diagnostic.Service
}

func (a *diagnosticAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/diagnostic", a.authed(adminOnly(a.handleBundle)))
}

// handleBundle: ?lines= the log lines (1 to 2000, 400 by default);
// ?download=1 asks for a file.
func (a *diagnosticAPI) handleBundle(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	lines := diagnostic.DefaultLines
	if v := r.URL.Query().Get("lines"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 2000 {
			writeProblem(w, r, badRequest("lines must be between 1 and 2000"))
			return
		}
		lines = n
	}
	b := a.svc.Bundle(r.Context(), lines)
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		name := "protoflix-diagnostic-" + time.Now().UTC().Format("20060102-150405") + ".json"
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	a.log.InfoContext(r.Context(), "diagnostic bundle made", "log_lines", len(b.Log))
	writeJSON(w, http.StatusOK, b)
}
