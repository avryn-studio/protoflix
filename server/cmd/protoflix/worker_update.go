package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/updates"
)

// workerUpdates keeps a remote worker at its coordinator's version (ADR 0020,
// 0027): a worker of another version would have its analyses refused. It
// installs, between two jobs, the release the coordinator runs, as the server
// does, through the package's root service; never one the coordinator does
// not run yet.
type workerUpdates struct {
	svc  *updates.Service
	log  *slog.Logger
	own  string
	dir  string
	last map[string]time.Time // coordinator version → when it was looked for
}

// failedRetry: how long a version that failed to install waits before it is
// asked for again.
const failedRetry = 6 * time.Hour

// newWorkerUpdates returns nil where nothing installs updates: a worker
// started by hand, or one whose administrator only wants to be told.
func newWorkerUpdates(cfg config.Config, busy func() bool, log *slog.Logger) *workerUpdates {
	if !cfg.SelfUpdate || cfg.UpdateCheckOnly || cfg.Container {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	log = log.With(slog.String("component", "updates"))
	keys, err := updates.ParseKeys(buildinfo.UpdateKeys)
	if err != nil {
		log.Warn("updates: keys of this build ignored", slog.Any("error", err))
	}
	dir := filepath.Join(cfg.DataDir, updates.FolderName)
	svc := updates.New(updates.Options{Dir: dir, Version: buildinfo.Version,
		Keys: keys, Root: releaseRoot(), Layout: updates.LayoutOf(exe), Log: log, AllowLocal: buildinfo.UpdateAllowLocal == "1"})
	// Notify: it looks every day, and installs only what follow asks for.
	svc.Configure(updates.Settings{Enabled: true, URL: buildinfo.UpdateURL, Policy: updates.PolicyNotify})
	svc.SetBusy(func(context.Context) (bool, error) { return busy(), nil })
	if why := svc.Unavailable(); why != "" {
		log.Warn("updates: this worker will not follow its coordinator", slog.String("why", why))
		return nil
	}
	return &workerUpdates{svc: svc, log: log, own: buildinfo.Version, dir: dir, last: map[string]time.Time{}}
}

// Run does the service's work until ctx ends.
func (u *workerUpdates) Run(ctx context.Context) {
	if u != nil {
		u.svc.Run(ctx)
	}
}

// follow is told the coordinator's version at each hello.
func (u *workerUpdates) follow(ctx context.Context, coordinator string) {
	if u == nil || coordinator == "" || !updates.Newer(coordinator, u.own) {
		return
	}
	if t, ok := u.last[coordinator]; ok && time.Since(t) < time.Hour {
		return
	}
	u.last[coordinator] = time.Now()
	// An installation of this version that failed is not asked again at once:
	// the worker is restarted after it, and would ask at each start.
	if r, err := updates.ReadResult(u.dir); err == nil && !r.OK && r.To == coordinator && time.Since(r.FinishedAt) < failedRetry {
		u.log.WarnContext(ctx, "updates: this version failed to install here; asked again later",
			slog.String("version", coordinator), slog.String("error", r.Error), slog.Time("retry_after", r.FinishedAt.Add(failedRetry)))
		return
	}
	st, err := u.svc.Check(ctx)
	if err != nil {
		u.log.WarnContext(ctx, "updates: the channel did not answer", slog.Any("error", err))
		return
	}
	if st.Latest == nil || st.Latest.Version != coordinator {
		latest := ""
		if st.Latest != nil {
			latest = st.Latest.Version
		}
		u.log.WarnContext(ctx, "updates: the coordinator's version is not the channel's latest; this worker waits",
			slog.String("coordinator", coordinator), slog.String("latest", latest))
		return
	}
	if _, err := u.svc.Apply(false); err != nil {
		u.log.WarnContext(ctx, "updates: not asked", slog.Any("error", err))
		return
	}
	u.log.InfoContext(ctx, "updates: following the coordinator", slog.String("from", u.own), slog.String("to", coordinator))
}
