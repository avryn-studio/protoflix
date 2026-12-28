package app

import (
	"crypto/ed25519"
	"log/slog"
	"os"
	"path/filepath"

	"protoflix/server/internal/modules/store"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/updates"
)

// newUpdates prepares the updates of this server (ADR 0027). Without the
// package's units, or without keys, it can say why it does nothing.
func newUpdates(cfg config.Config, log *slog.Logger) *updates.Service {
	log = log.With(slog.String("component", "updates"))
	keys, err := updates.ParseKeys(buildinfo.UpdateKeys)
	if err != nil {
		log.Warn("updates: keys of this build ignored", slog.Any("error", err))
	}
	layout := ""
	if cfg.UpdateCheckOnly {
		layout = updates.LayoutManual
	} else if cfg.SelfUpdate && cfg.Container {
		layout = updates.LayoutDocker
	} else if cfg.SelfUpdate {
		if exe, err := os.Executable(); err == nil {
			layout = updates.LayoutOf(exe)
		}
	}
	return updates.New(updates.Options{Dir: filepath.Join(cfg.DataDir, updates.FolderName), Version: buildinfo.Version,
		Keys: keys, Root: releaseRoot(), Layout: layout, Log: log, AllowLocal: buildinfo.UpdateAllowLocal == "1",
		ClientsDir: cfg.ClientsDir, Ask: updates.Asker(layout)})
}

// releaseRoot is the project's root key, the one of the official module
// repository: it also names the keys of server releases (ADR 0027).
func releaseRoot() ed25519.PublicKey {
	_, k := store.Official()
	return k
}
