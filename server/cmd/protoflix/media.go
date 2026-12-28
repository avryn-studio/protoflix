package main

import (
	"log/slog"
	"os"

	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/mediaexec"
)

// endWithServer ties the engines to this process: none is left if it is killed.
func endWithServer(log *slog.Logger) {
	if err := mediaexec.EndWithServer(); err != nil {
		log.Warn("media engines may outlive a server killed at once", slog.Any("error", err))
	}
}

// confineMedia confines FFmpeg and ffprobe (ADR 0028), and says plainly when
// this machine cannot do all of it.
func confineMedia(cfg config.Config, log *slog.Logger) {
	if !cfg.IsolateMedia || !sandbox.Supported {
		log.Warn("media engines not confined: a flaw in a decoder would reach the database and the secrets key")
		return
	}
	exe, err := os.Executable()
	if err == nil {
		err = mediaexec.Configure(exe)
	}
	if err == nil {
		err = mediaexec.Check(cfg.FFmpegPath, cfg.FFprobePath)
	}
	if err != nil {
		log.Warn("media engines not confined: a flaw in a decoder would reach the database and the secrets key", slog.Any("error", err))
		return
	}
	if cfg.MediaService != "" {
		if err := mediaServiceUp(cfg.MediaService); err != nil {
			log.Error("media service unreachable: engines run here, confined as this machine allows", slog.Any("error", err))
		} else {
			mediaexec.UseService(cfg.MediaService)
			log.Info("media engines run under the media service's account", slog.String("socket", cfg.MediaService))
			return
		}
	}
	if c := sandbox.Current(); !c.Files {
		log.Warn("media engines confined without Landlock: no network, but a flaw in a decoder could read and change the database and the secrets key",
			slog.String("reason", c.Reason))
		return
	}
	log.Info("media engines confined")
}
