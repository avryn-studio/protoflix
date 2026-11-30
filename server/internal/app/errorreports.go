package app

import (
	"context"
	"log/slog"
	"net/url"
	"path/filepath"
	"runtime"

	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/events"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/system"
)

// errorReports keeps the admin's choice about error reports and tells the
// admins when an important error waits for an answer (ADR 0053). Nil when
// the logger keeps no recent errors.
func errorReports(cfg config.Config, log *slog.Logger, bus *events.Bus, sys *system.Service) *errorreport.Service {
	recent := logging.RecentOf(log)
	if recent == nil {
		return nil
	}
	version := buildinfo.Get().Version
	// Somewhere to send reports only when the owner set it (ADR 0053, lot 1).
	// The admin switches sending on in the server's settings; until then it is never used.
	var send func(context.Context, errorreport.Report) error
	reception := ""
	if cfg.ErrorReportsURL != "" {
		if s, err := errorreport.NewHTTPSender(cfg.ErrorReportsURL, version, false); err != nil {
			log.Warn("error reports: reception address refused, reports can only be copied", slog.Any("error", err))
		} else {
			send = s.Send
			if u, err := url.Parse(cfg.ErrorReportsURL); err == nil {
				reception = u.Host
			}
		}
	}
	return errorreport.New(errorreport.Options{
		Send:      send,
		Reception: reception,
		Env: func(ctx context.Context) errorreport.Env {
			b := buildinfo.Get()
			commit := b.Commit
			if len(commit) > 12 {
				commit = commit[:12]
			}
			env := errorreport.Env{Version: b.Version, Commit: commit, OS: runtime.GOOS, Arch: runtime.GOARCH}
			if sys != nil {
				rep := sys.Report(ctx)
				if rep.Engine.State == "ok" {
					env.Engine, env.EngineV = "ffmpeg", rep.Engine.Version
				}
				env.Hardware = rep.Encoding.Hardware
			}
			return env
		},
		Recent:    recent,
		StatePath: filepath.Join(cfg.DataDir, "error-reports.json"),
		Version:   version,
		Publish: func() {
			if bus != nil {
				bus.Publish("error_report", "pending", map[string]string{}, events.Audience{Admins: true})
			}
		},
		Logger: log.With(slog.String("component", "error_reports")),
	})
}
