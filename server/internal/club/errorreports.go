package club

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"time"

	"protoflix/server/internal/errorreport"
)

/*
 * Error reports from ProtoFlix servers (ADR 0053, lot 1). A server sends one
 * only when its admin said so (in its window, or by choosing automatic
 * sending). The service keeps no address and nothing that ties a report to
 * a server: the address counts against a limit in memory, as for sign-ups.
 * Each report is checked against the allowlist the servers build with
 * (errorreport.Validate): a report this service would not have accepted
 * from an honest server is refused whole.
 */

// PermErrorReports reads the error reports and sorts them.
const PermErrorReports = "error_reports.read"

const (
	errorReportLife    = 90 * 24 * time.Hour
	errorReportMaxBody = 32 << 10
	errorReportsPage   = 50
)

// Error report states, for the team.
var errorReportStates = map[string]bool{"new": true, "known": true, "fixed": true, "ignored": true}

var (
	errReportInvalid = Refuse(422, "report_invalid", "Ce rapport n'est pas un rapport d'erreur de ProtoFlix.")
	errReportsBusy   = Refuse(429, "rate_limited", "Trop de rapports reçus : réessayez plus tard.")
)

// ipKey counts a client: an IPv4 address alone, an IPv6 by its /64 (one machine gets a whole one).
func ipKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	return netip.PrefixFrom(a, 64).Masked().String()
}

// senderOf counts an address by its network: an IPv4 /24, an IPv6 /64. One machine gets a whole /64,
// and would use up the day's reports of every server by turning its addresses (audit V1, 7.4).
func senderOf(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	bits := 64
	if a.Is4() {
		bits = 24
	}
	return netip.PrefixFrom(a, bits).Masked().String()
}

// ReceiveErrorReport keeps one report. ip is for the limits only, never stored.
func (s *Service) ReceiveErrorReport(ctx context.Context, ip string, r errorreport.Report) error {
	if err := errorreport.Validate(r); err != nil {
		return errReportInvalid
	}
	now := s.o.Now()
	// 60 an hour from one address, 5000 a day in all: enough for honest servers.
	if !s.lim.take("error-report:"+senderOf(ip), now, time.Hour, 60) || !s.lim.take("error-report:*", now, 24*time.Hour, 5000) {
		return errReportsBusy
	}
	body, err := json.Marshal(r)
	if err != nil {
		return err
	}
	n := ms(now)
	_, err = s.db.Writer().ExecContext(ctx, `
		INSERT INTO error_reports (fingerprint, version, level, component, message, source, report, reports, occurrences, first_at, last_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)
		ON CONFLICT (fingerprint, version) DO UPDATE SET
			report = excluded.report, reports = reports + 1, occurrences = occurrences + excluded.occurrences,
			last_at = excluded.last_at,
			-- A kind the team marked fixed that comes back is new again, after a day
			-- without it: anyone may send reports, and a stream of them must not
			-- reopen a line the team closed (audit V1, 9.1). last_at is the old one here.
			state = CASE WHEN state = 'fixed' AND last_at < ? THEN 'new' ELSE state END`,
		r.Fingerprint, r.Software.Version, r.Level, r.Component, r.Message, r.Source, string(body), r.Count, n, n, ms(now.Add(-24*time.Hour)))
	return err
}

// ErrorReportRow is one kind of error, in one version, as the team sees it.
type ErrorReportRow struct {
	Fingerprint string          `json:"fingerprint"`
	Version     string          `json:"version"`
	Level       string          `json:"level"`
	Component   string          `json:"component"`
	Message     string          `json:"message"`
	Source      string          `json:"source"`
	Reports     int             `json:"reports"`
	Occurrences int             `json:"occurrences"`
	FirstAt     time.Time       `json:"first_at"`
	LastAt      time.Time       `json:"last_at"`
	State       string          `json:"state"`
	Report      json.RawMessage `json:"report"`
}

// ErrorReports lists them, the most recently received first; state "" for all.
func (s *Service) ErrorReports(ctx context.Context, state string, page int) ([]ErrorReportRow, int, error) {
	if state != "" && !errorReportStates[state] {
		return nil, 0, Refuse(400, "bad_request", "État inconnu.")
	}
	if page < 1 {
		page = 1
	}
	total, err := s.count(ctx, `SELECT count(*) FROM error_reports WHERE ? = '' OR state = ?`, state, state)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `
		SELECT fingerprint, version, level, component, message, source, reports, occurrences, first_at, last_at, state, report
		FROM error_reports WHERE ? = '' OR state = ? ORDER BY last_at DESC LIMIT ? OFFSET ?`,
		state, state, errorReportsPage, (page-1)*errorReportsPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ErrorReportRow{}
	for rows.Next() {
		var e ErrorReportRow
		var first, last int64
		var report string
		if err := rows.Scan(&e.Fingerprint, &e.Version, &e.Level, &e.Component, &e.Message, &e.Source,
			&e.Reports, &e.Occurrences, &first, &last, &e.State, &report); err != nil {
			return nil, 0, err
		}
		e.FirstAt, e.LastAt, e.Report = fromMS(first), fromMS(last), json.RawMessage(report)
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// SetErrorReportState records the team's view of a kind of error.
func (s *Service) SetErrorReportState(ctx context.Context, who *Who, fingerprint, version, state string) error {
	if !errorReportStates[state] {
		return Refuse(400, "bad_request", "État inconnu.")
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE error_reports SET state = ? WHERE fingerprint = ? AND version = ?`, state, fingerprint, version)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errNotFound
		}
		return s.audit(ctx, tx, who, "error_report.state", fingerprint+"@"+version, state)
	})
}

// forgetErrorReports drops the kinds not seen for 90 days (Housekeep).
func (s *Service) forgetErrorReports(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM error_reports WHERE last_at < ?`, ms(now.Add(-errorReportLife)))
	return err
}

// ----- HTTP -----

// receiveErrorReport takes a report from a server: no cookie, no account,
// no origin (a server is not a browser). A strict JSON object, 32 KiB at most.
func (h *Handler) receiveErrorReport(w http.ResponseWriter, r *http.Request) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		h.Fail(w, Refuse(415, "json_required", "Le corps de la demande doit être du JSON."))
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, errorReportMaxBody+1))
	if err != nil || len(b) > errorReportMaxBody {
		h.Fail(w, Refuse(413, "too_large", "Rapport trop grand."))
		return
	}
	var rep errorreport.Report
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rep); err != nil || dec.More() {
		h.Fail(w, errReportInvalid)
		return
	}
	if err := h.S.ReceiveErrorReport(r.Context(), h.ClientIP(r), rep); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusAccepted, ok)
}

func (h *Handler) staffErrorReports(w http.ResponseWriter, r *http.Request, who *Who) {
	list, total, err := h.S.ErrorReports(r.Context(), r.URL.Query().Get("state"), page(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": list, "total": total})
}

func (h *Handler) setErrorReportState(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ State string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.SetErrorReportState(r.Context(), who, r.PathValue("fingerprint"), r.PathValue("version"), in.State); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, ok)
}
