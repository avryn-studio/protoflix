package club

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/platform/logging"
)

// A report as a server builds it (lot 0's Build), from a real log line.
func builtReport(t *testing.T, msg string) errorreport.Report {
	t.Helper()
	rec := logging.NewRecent(0, 0)
	l := logging.New(&strings.Builder{}, slog.LevelInfo, rec)
	l.ErrorContext(context.Background(), msg, slog.String("component", "playback"))
	g := rec.Snapshot(slog.LevelError).Groups[0]
	return errorreport.Build(g, errorreport.Env{Version: "0.9.3", OS: "linux", Arch: "arm64"})
}

func TestErrorReportsReceivedAndRead(t *testing.T) {
	w := newWorld(t)
	server := w.client()
	server.origin = "" // a ProtoFlix server: no browser, no origin, no cookie

	rep := builtReport(t, "conversion failed")
	if got := server.do("POST", "/api/error-reports", rep, nil); got != 202 {
		t.Fatalf("report refused: %d", got)
	}
	rep.Count = 5
	server.do("POST", "/api/error-reports", rep, nil)

	// Free text a modified client might add is refused whole, unknown fields too.
	bad := rep
	bad.Message = "open /srv/media/Le Secret de Famille.mkv"
	server.fail("POST", "/api/error-reports", bad, 422, "report_invalid")
	server.fail("POST", "/api/error-reports", map[string]any{"schema": 1, "hostname": "pf.example.home"}, 422, "report_invalid")

	// A member without the permission reads nothing; the team does.
	member, _ := w.member("lea@example.org", "Léa")
	var e apiError
	if member.do("GET", "/api/admin/error-reports", nil, &e); e.Error.Code == "" {
		t.Fatal("a member read the error reports")
	}
	owner, _, _ := w.staff("owner@example.org", OwnerRole)
	var list struct {
		Items []ErrorReportRow `json:"items"`
		Total int              `json:"total"`
	}
	owner.okay("GET", "/api/admin/error-reports", nil, &list)
	if list.Total != 1 || list.Items[0].Reports != 2 || list.Items[0].Occurrences != 6 || list.Items[0].State != "new" {
		t.Fatalf("list: %+v", list)
	}
	it := list.Items[0]
	if strings.Contains(string(it.Report), "127.0.0.1") {
		t.Fatalf("an address was kept: %s", it.Report)
	}

	// The team marks it fixed; it comes back new if it happens again.
	owner.okay("POST", "/api/admin/error-reports/"+it.Fingerprint+"/"+it.Version, map[string]string{"state": "fixed"}, nil)
	owner.fail("POST", "/api/admin/error-reports/"+it.Fingerprint+"/"+it.Version, map[string]string{"state": "lost"}, 400, "bad_request")
	owner.fail("POST", "/api/admin/error-reports/0000000000000000/0.9.3", map[string]string{"state": "known"}, 404, "not_found")
	// The same day, a report does not reopen it: anyone may send them (audit V1, 9.1).
	server.do("POST", "/api/error-reports", rep, nil)
	owner.okay("GET", "/api/admin/error-reports?state=new", nil, &list)
	if list.Total != 0 {
		t.Fatalf("a stream of reports reopened a fixed line: %+v", list)
	}
	// After a day without it, it is new again.
	w.clock.add(25 * time.Hour)
	server.do("POST", "/api/error-reports", rep, nil)
	if _, total, err := w.s.ErrorReports(t.Context(), "new", 1); err != nil || total != 1 {
		t.Fatalf("a fixed error that comes back is new again: %d %v", total, err)
	}

	// Forgotten after 90 days without news.
	w.clock.add(91 * 24 * time.Hour)
	if err := w.s.Housekeep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, total, err := w.s.ErrorReports(t.Context(), "", 1); err != nil || total != 0 {
		t.Fatalf("kept past 90 days: %d %v", total, err)
	}
}

func TestErrorReportsAreLimited(t *testing.T) {
	w := newWorld(t)
	rep := builtReport(t, "conversion failed")
	for i := 0; i < 60; i++ {
		if err := w.s.ReceiveErrorReport(t.Context(), "203.0.113.9", rep); err != nil {
			t.Fatalf("report %d: %v", i, err)
		}
	}
	if err := w.s.ReceiveErrorReport(t.Context(), "203.0.113.9", rep); err != errReportsBusy {
		t.Fatalf("61st report from one address: %v", err)
	}
	if err := w.s.ReceiveErrorReport(t.Context(), "198.51.100.4", rep); err != nil {
		t.Fatalf("another address: %v", err)
	}
}

// The server's own sender, against this reception: what one sends, the other keeps.
func TestServerSenderReachesTheReception(t *testing.T) {
	w := newWorld(t)
	send, err := errorreport.NewHTTPSender(w.srv.URL+"/api/error-reports", "0.9.3", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := send.Send(t.Context(), builtReport(t, "conversion failed")); err != nil {
		t.Fatalf("send: %v", err)
	}
	if _, total, err := w.s.ErrorReports(t.Context(), "", 1); err != nil || total != 1 {
		t.Fatalf("received: %d %v", total, err)
	}
	// The sender refuses to send what the reception would refuse.
	bad := builtReport(t, "conversion failed")
	bad.Message = "open /srv/x"
	if err := send.Send(t.Context(), bad); !errors.Is(err, errorreport.ErrInvalid) {
		t.Fatalf("an invalid report left: %v", err)
	}
	if _, err := errorreport.NewHTTPSender("http://protoflix.club/api/error-reports", "0.9.3", false); err == nil {
		t.Fatal("plain http accepted")
	}
}
