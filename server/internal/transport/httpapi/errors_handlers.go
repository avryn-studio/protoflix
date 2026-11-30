package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/logging"
)

// errorsAPI lets the admin read the latest warnings and errors of the logs
// without journalctl: grouped by kind, with a count and the latest lines,
// each with the correlation_id an error answer showed the user.
type errorsAPI struct {
	*authAPI
	recent *logging.Recent
	level  *logging.Level
}

func (a *errorsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/errors", a.authed(a.admin(a.handleList)))
	mux.HandleFunc("DELETE /api/v1/admin/errors", a.authed(a.admin(a.handleClear)))
	if a.level != nil {
		mux.HandleFunc("GET /api/v1/admin/logging", a.authed(a.admin(a.handleLevel)))
		mux.HandleFunc("PUT /api/v1/admin/logging", a.authed(a.admin(a.handleSetLevel)))
	}
}

func (a *errorsAPI) admin(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
			return
		}
		h(w, r, p)
	}
}

// handleList: ?level=error keeps the errors only (default: warnings too);
// ?correlation_id= finds the lines of one request, by its whole id or by
// the reference a person was shown (its first 12 characters; 8 at least).
func (a *errorsAPI) handleList(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	level := slog.LevelWarn
	switch r.URL.Query().Get("level") {
	case "", "warn":
	case "error":
		level = slog.LevelError
	default:
		writeProblem(w, r, badRequest("level must be warn or error"))
		return
	}
	s := a.recent.Snapshot(level)
	if cid := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("correlation_id"))); cid != "" {
		if len(cid) < 8 {
			writeProblem(w, r, badRequest("correlation_id: 8 characters at least"))
			return
		}
		kept := s.Groups[:0]
		for _, g := range s.Groups {
			var samples []logging.Sample
			for _, sm := range g.Samples {
				if strings.HasPrefix(strings.ToLower(sm.CorrelationID), cid) {
					samples = append(samples, sm)
				}
			}
			if len(samples) > 0 {
				g.Samples = samples
				kept = append(kept, g)
			}
		}
		s.Groups = kept
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s)
}

func (a *errorsAPI) handleClear(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.recent.Clear()
	a.log.InfoContext(r.Context(), "recent errors cleared")
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Error reports (ADR 0053: copied, or sent when the server can) ----------

// reportsAPI serves the reports built from the recent errors: their preview,
// the important ones waiting for the admin's answer, and the admin's choice.
type reportsAPI struct {
	*authAPI
	recent  *logging.Recent
	reports *errorreport.Service
}

func (a *reportsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/errors/{groupId}/report", a.authed(adminOnly(a.handleReport)))
	mux.HandleFunc("GET /api/v1/admin/error-reports", a.authed(adminOnly(a.handlePending)))
	mux.HandleFunc("PUT /api/v1/admin/error-reports/settings", a.authed(adminOnly(a.handleSettings)))
	mux.HandleFunc("POST /api/v1/admin/error-reports/answers", a.authed(adminOnly(a.handleAnswers)))
	mux.HandleFunc("POST /api/v1/admin/error-reports/send", a.authed(adminOnly(a.handleSend)))
}

func adminOnly(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
			return
		}
		h(w, r, p)
	}
}

func (a *reportsAPI) handleReport(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	g, ok := a.recent.Get(r.PathValue("groupId"))
	if !ok {
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "This error is no longer kept"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, a.reports.Report(r.Context(), g))
}

// pendingItem is one important error waiting for the admin's answer.
type pendingItem struct {
	ID        string             `json:"id"`
	Component string             `json:"component,omitempty"`
	Message   string             `json:"message"`
	Count     int                `json:"count"`
	LastSeen  time.Time          `json:"last_seen"`
	Report    errorreport.Report `json:"report"`
}

func (a *reportsAPI) handlePending(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	out := struct {
		Mode string `json:"mode"`
		// Sending: "send" when the admin switched sending on, else "copy".
		Sending string `json:"sending"`
		// Reception: where reports would go ("" when this server cannot send
		// at all); SendingEnabled: the admin's switch.
		Reception      string        `json:"reception"`
		SendingEnabled bool          `json:"sending_enabled"`
		Pending        []pendingItem `json:"pending"`
	}{Mode: string(a.reports.Mode()), Sending: a.reports.Sending(), Pending: []pendingItem{}}
	out.Reception, out.SendingEnabled = a.reports.Reception()
	for _, g := range a.reports.Pending() {
		if len(out.Pending) == 20 {
			break
		}
		out.Pending = append(out.Pending, pendingItem{ID: g.ID, Component: g.Component, Message: g.Message, Count: g.Count,
			LastSeen: g.LastSeen, Report: a.reports.Report(r.Context(), g)})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func (a *reportsAPI) handleSettings(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		Mode string `json:"mode"`
		// Sending: the admin's switch, sending to the project on or off.
		Sending *bool `json:"sending"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Sending == nil && in.Mode == "" {
		writeProblem(w, r, badRequest("mode or sending expected"))
		return
	}
	var err error
	if in.Sending != nil {
		err = a.reports.SetSending(*in.Sending)
		if err == nil {
			a.log.WarnContext(r.Context(), "error reports: sending to the project switched", slog.Bool("on", *in.Sending))
		}
	}
	if err == nil && in.Mode != "" {
		err = a.reports.SetMode(errorreport.Mode(in.Mode))
	}
	switch {
	case errors.Is(err, errorreport.ErrUnavailable):
		writeProblem(w, r, apierror.New(http.StatusConflict, "not_available", "This server cannot send reports (PROTOFLIX_ERROR_REPORTS_URL=off)"))
	case errors.Is(err, errorreport.ErrSendingOff):
		writeProblem(w, r, apierror.New(http.StatusConflict, "sending_off", "Switch sending to the project on first"))
	case errors.Is(err, errorreport.ErrUnknown):
		writeProblem(w, r, badRequest("mode must be ask, never or auto"))
	case err != nil:
		a.writeError(w, r, err)
	default:
		reception, on := a.reports.Reception()
		writeJSON(w, http.StatusOK, map[string]any{"mode": a.reports.Mode(), "sending_enabled": on, "reception": reception})
	}
}

func (a *reportsAPI) handleAnswers(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		GroupIDs []string `json:"group_ids"`
		Decision string   `json:"decision"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if len(in.GroupIDs) == 0 || len(in.GroupIDs) > 100 {
		writeProblem(w, r, badRequest("group_ids: 1 to 100 ids"))
		return
	}
	if in.Decision == string(errorreport.Sent) {
		// "sent" is recorded by sending, never claimed.
		writeProblem(w, r, badRequest("decision must be copied or declined"))
		return
	}
	switch err := a.reports.Answer(in.GroupIDs, errorreport.Decision(in.Decision)); {
	case errors.Is(err, errorreport.ErrUnknown):
		writeProblem(w, r, badRequest("decision must be copied or declined"))
	case err != nil:
		a.writeError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleSend sends the reports of these groups now: the admin's "Envoyer".
func (a *reportsAPI) handleSend(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		GroupIDs []string `json:"group_ids"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if len(in.GroupIDs) == 0 || len(in.GroupIDs) > 20 {
		writeProblem(w, r, badRequest("group_ids: 1 to 20 ids"))
		return
	}
	n, err := a.reports.SendGroups(r.Context(), in.GroupIDs)
	switch {
	case errors.Is(err, errorreport.ErrUnavailable):
		writeProblem(w, r, apierror.New(http.StatusConflict, "not_available", "This server cannot send reports (PROTOFLIX_ERROR_REPORTS_URL=off)"))
	case errors.Is(err, errorreport.ErrSendingOff):
		writeProblem(w, r, apierror.New(http.StatusConflict, "sending_off", "Switch sending to the project on first"))
	case err != nil && n == 0:
		// The project's reception did not take them: worth trying again later.
		a.log.WarnContext(r.Context(), "error reports: not sent", slog.Any("error", err))
		writeProblem(w, r, apierror.New(http.StatusBadGateway, "report_not_sent", "The project's reception did not take the report"))
	default:
		writeJSON(w, http.StatusOK, map[string]int{"sent": n})
	}
}

// loggingState is the journal's level: now, the configuration's, and until
// when a change holds.
type loggingState struct {
	Level string     `json:"level"`
	Base  string     `json:"base"`
	Until *time.Time `json:"until,omitempty"`
}

func (a *errorsAPI) state() loggingState {
	l, until := a.level.Get()
	st := loggingState{Level: strings.ToLower(l.String()), Base: strings.ToLower(a.level.Base().String())}
	if !until.IsZero() {
		st.Until = &until
	}
	return st
}

func (a *errorsAPI) handleLevel(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, a.state())
}

// handleSetLevel changes the level for a while (minutes, 60 by default, a
// day at most), then it comes back to the configuration's by itself.
func (a *errorsAPI) handleSetLevel(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		Level   string `json:"level"`
		Minutes int    `json:"minutes"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(in.Level)); err != nil || in.Level == "" {
		writeProblem(w, r, badRequest("level must be debug, info, warn or error"))
		return
	}
	if in.Minutes < 0 || in.Minutes > int(logging.MaxTemporary/time.Minute) {
		writeProblem(w, r, badRequest("minutes: 1 to 1440"))
		return
	}
	d := time.Duration(in.Minutes) * time.Minute
	if d == 0 {
		d = time.Hour
	}
	a.level.Set(l, d)
	// At warn, so the change itself stays in the admin's recent errors and the journal at any level.
	a.log.WarnContext(r.Context(), "log level changed", slog.String("level", strings.ToLower(l.String())), slog.Int("minutes", int(d/time.Minute)))
	writeJSON(w, http.StatusOK, a.state())
}
