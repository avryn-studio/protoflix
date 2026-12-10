package app

import (
	"path/filepath"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/offline"
	offlinestore "protoflix/server/internal/offline/sqlstore"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/transcoding/ffmpeg"
)

// offlineDir holds the converted copies, in the cache: the transcode folder is emptied at start.
func offlineDir(cfg config.Config) string { return filepath.Join(cfg.CacheDir, "offline") }

// offlineHandlers runs the conversions of copies for phones (mobile plan, step 7).
func offlineHandlers(cfg config.Config, db *sqlitedb.DB) []jobs.HandlerSpec {
	if cfg.FFmpegPath == "" {
		return nil
	}
	return []jobs.HandlerSpec{{Type: offline.JobConvert, LocalOnly: true, Timeout: 12 * time.Hour,
		Handler: offline.Handler(offlinestore.New(db), ffmpeg.Engine{Path: cfg.FFmpegPath}, offlineDir(cfg), time.Now)}}
}
