package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	"protoflix/server/internal/events"
	"protoflix/server/internal/livetv"
	tvsqlstore "protoflix/server/internal/livetv/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/secretbox"
)

// liveTV is the live TV service with the stream hub it owns.
type liveTV struct {
	svc *livetv.Service
	hub *livetv.Hub
}

// newLiveTV prepares live TV (ADR 0021): the secrets key, the FFmpeg stream
// hub and the service. Without FFmpeg, channels and the guide still work;
// watching answers tv_unavailable.
func newLiveTV(cfg config.Config, log *slog.Logger, cdb *coordinatorDB, bus *events.Bus) (*liveTV, error) {
	key, err := secretbox.LoadOrCreateKey(cfg.DataDir)
	if errors.Is(err, secretbox.ErrKeyExposed) {
		log.Warn("secrets key file is too open", slog.String("file", filepath.Join(cfg.DataDir, secretbox.KeyFile)), slog.Any("warning", err))
	} else if err != nil {
		return nil, fmt.Errorf("secrets key: %w", err)
	}
	box, err := secretbox.New(key)
	if err != nil {
		return nil, fmt.Errorf("secrets key: %w", err)
	}

	tv := &liveTV{}
	if cfg.FFmpegPath == "" {
		log.Warn("ffmpeg not found: live TV can list channels but not play them (set PROTOFLIX_FFMPEG_PATH)")
	} else {
		encoder := livetv.DetectEncoder(context.Background(), cfg.FFmpegPath)
		log.Info("live tv encoder", slog.String("encoder", encoder))
		tv.hub, err = livetv.NewHub(filepath.Join(cfg.DataDir, "live"), livetv.FFmpegRunner{Path: cfg.FFmpegPath, Encoder: encoder}, 2, log)
		if err != nil {
			return nil, err
		}
	}

	name := serverName(context.Background(), cdb)
	store := tvsqlstore.New(cdb.db).Sealed(box)
	// IPTV addresses saved in clear before 00061 are sealed now (audit V1, 7.1).
	if n, c, err := store.SealExisting(context.Background()); err != nil {
		log.Warn("live tv: sealing addresses", slog.Any("error", err))
	} else if n+c > 0 {
		log.Info("live tv: addresses sealed", slog.Int("sources", n), slog.Int("channels", c))
	}
	tv.svc = livetv.New(livetv.Config{
		Store:      store,
		Box:        box,
		Hub:        tv.hub,
		Events:     bus,
		ServerName: name,
		Name:       func() string { return serverName(context.Background(), cdb) },
		// Channels without programmes look broken: start with a free guide.
		DefaultGuideURL:   livetv.FreeGuideURL,
		AppVersion:        buildinfo.Get().Version,
		ProgrammeImageDir: filepath.Join(cfg.CacheDir, "tv-images"),
		Log:               log.With(slog.String("component", "livetv")),
	})
	return tv, nil
}

// close stops every FFmpeg process (before the database closes).
func (tv *liveTV) close() {
	if tv.hub != nil {
		tv.hub.Close()
	}
}
