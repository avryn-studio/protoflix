package app

import (
	"context"
	"fmt"

	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/config"
)

// closedToModules lists what no module may ever read, besides DATA_DIR: every
// library, the accounts' private ones included, and the server's own folders
// where they lie elsewhere. Windows tries them before a module starts
// (sandbox.SetProbePaths); when the libraries cannot be listed, none starts.
func closedToModules(ctx context.Context, cfg config.Config, sources func(context.Context) ([]library.Source, error)) ([]string, error) {
	all, err := sources(ctx)
	if err != nil {
		return nil, fmt.Errorf("library sources: %w", err)
	}
	out := make([]string, 0, len(all)+6)
	for _, src := range all {
		out = append(out, src.Root)
	}
	for _, dir := range []string{cfg.PrivateDir, cfg.CacheDir, cfg.TranscodeDir, cfg.BackupDir(), cfg.LogDir, cfg.SmartDir} {
		if dir != "" {
			out = append(out, dir)
		}
	}
	return out, nil
}
