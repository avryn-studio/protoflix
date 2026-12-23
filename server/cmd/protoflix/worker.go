package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/offline"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/transcoding"
	"protoflix/server/internal/transcoding/ffmpeg"
	"protoflix/server/internal/workerapi"
)

// workerCmd: protoflix worker
//
// A remote worker (ADR 0020, V2 step 3a): this machine runs jobs for a ProtoFlix
// server, the coordinator, without its database. Settings, by environment:
//
//	PROTOFLIX_COORDINATOR_URL     https://host:port of the coordinator's PROTOFLIX_INTERNAL_ADDR
//	PROTOFLIX_WORKER_TOKEN_FILE   file holding the token the administration gave (pfw1_…)
//	PROTOFLIX_SOURCE_MAP          the coordinator's source folders as seen here:
//	                              /srv/films=/mnt/nas/films;/srv/series  (alone: the same path)
//	PROTOFLIX_WORKER_DIR          working folder (default: the cache folder's worker/)
//	PROTOFLIX_WORKER_CONCURRENCY  conversions at once (default 1)
//	PROTOFLIX_WORKER_PLAYBACK     0: no conversion during playback (step 3d); offered by default with FFmpeg
//
// FFmpeg and ffprobe are found as the server finds them (PROTOFLIX_FFMPEG_PATH,
// PROTOFLIX_FFPROBE_PATH, ProtoFlix's own, PATH): with FFmpeg the worker converts
// copies for phones, with ffprobe it analyses files.
func workerCmd(args []string, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: protoflix worker   (settings by environment: see the deployment guide)")
		return exitUsage
	}
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return exitUsage
	}
	log := logging.NewWith(stderr, logging.Options{Format: cfg.LogFormat, Level: logging.NewLevel(cfg.LogLevel)})
	endWithServer(log)
	w, err := workerSettings(os.Getenv, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "worker: %v\n", err)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// What this machine can do: convert with FFmpeg, analyse with ffprobe.
	var types []string
	if cfg.FFmpegPath != "" {
		types = append(types, offline.JobConvert, transcoding.JobPreviews, catalog.JobMarkers, catalog.JobLoudness)
	}
	var prober *ffprobe.Prober
	if cfg.FFprobePath != "" {
		if prober = ffprobe.New(ctx, cfg.FFprobePath); prober.Engine() != "" {
			types = append(types, mediaanalysis.JobType)
		}
	}
	if len(types) == 0 {
		fmt.Fprintln(stderr, "worker: neither FFmpeg nor ffprobe found: set PROTOFLIX_FFMPEG_PATH or PROTOFLIX_FFPROBE_PATH")
		return exitUsage
	}
	client, err := workerapi.NewClient(w.coordinator, w.token, workerapi.Hello{Version: buildinfo.Get().Version,
		Types: types, Roots: w.roots()})
	if err != nil {
		fmt.Fprintf(stderr, "worker: %v\n", err)
		return exitUsage
	}
	var refused atomic.Bool
	go func() {
		select {
		case <-client.Refused():
			refused.Store(true)
			log.ErrorContext(ctx, "the coordinator refuses this worker's token: revoked, or not its token; stopping")
			stop()
		case <-ctx.Done():
		}
	}()

	// The coordinator may not be up yet: it is asked again, more and more slowly.
	var coordinatorVersion string
	for wait := time.Second; ; wait = min(wait*2, time.Minute) {
		reply, err := client.Hello(ctx)
		if err == nil {
			log.InfoContext(ctx, "worker connected", slog.String("coordinator", w.coordinator), slog.String("instance", client.Instance()),
				slog.Any("types", reply.Types), slog.Any("roots", w.roots()))
			if len(reply.Types) == 0 {
				log.WarnContext(ctx, "the coordinator hands out none of this worker's jobs")
			}
			coordinatorVersion = reply.Version
			break
		}
		log.WarnContext(ctx, "coordinator not reached", slog.Any("error", err), slog.Duration("retry_in", wait))
		select {
		case <-ctx.Done():
			if refused.Load() {
				return exitError
			}
			return exitOK
		case <-time.After(wait):
		}
	}
	var specs []jobs.HandlerSpec
	if slices.Contains(types, offline.JobConvert) {
		specs = append(specs, jobs.HandlerSpec{Type: offline.JobConvert, Concurrency: w.concurrency, Timeout: 12 * time.Hour,
			Handler: offline.RemoteHandler(ffmpeg.Engine{Path: cfg.FFmpegPath}, w.mapRoot, filepath.Join(w.dir, "offline"), client.Upload)})
	}
	if slices.Contains(types, mediaanalysis.JobType) {
		specs = append(specs, jobs.HandlerSpec{Type: mediaanalysis.JobType, Concurrency: 1, Timeout: 12 * time.Hour,
			Handler: mediaanalysis.RemoteHandler(prober, w.mapRoot, client.Call)})
	}
	if cfg.FFmpegPath != "" {
		more, err := ffmpegSpecs(ffmpeg.Engine{Path: cfg.FFmpegPath}, w, client, log)
		if err != nil {
			fmt.Fprintf(stderr, "worker: %v\n", err)
			return exitError
		}
		specs = append(specs, more...)
	}
	runner, err := jobs.NewRunner(client, specs, jobs.RunnerOptions{Worker: jobs.WorkerInfo{ID: client.Instance(), Kind: "remote"}, PollInterval: 3 * time.Second, Logger: log})
	if err != nil {
		fmt.Fprintf(stderr, "worker: %v\n", err)
		return exitError
	}
	// Conversions during playback (ADR 0020, step 3d): with FFmpeg, this
	// worker offers its first chain to the coordinator, unless told not to.
	busy := runner.Busy
	if cfg.FFmpegPath != "" && strings.TrimSpace(os.Getenv("PROTOFLIX_WORKER_PLAYBACK")) != "0" {
		mgr, err := transcoding.NewManager(ffmpeg.Engine{Path: cfg.FFmpegPath, CacheDir: w.dir},
			transcoding.Options{Dir: filepath.Join(w.dir, "playback"), KeepPlaces: true, Logger: log.With(slog.String("component", "transcoding"))})
		if err != nil {
			fmt.Fprintf(stderr, "worker: %v\n", err)
			return exitError
		}
		defer mgr.Shutdown()
		play := workerapi.NewPlayWorker(client, mgr, w.mapRoot, w.roots(), buildinfo.Get().Version, log.With(slog.String("component", "playback")))
		go play.Run(ctx)
		busy = func() bool { return runner.Busy() || play.Busy() }
	}
	// Kept at the coordinator's version, between two jobs (updates).
	upd := newWorkerUpdates(cfg, busy, log)
	go upd.Run(ctx)
	upd.follow(ctx, coordinatorVersion)
	// Said again from time to time: the administration shows when it was last
	// seen, and the worker learns the coordinator's version.
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				reply, err := client.Hello(ctx)
				if err != nil {
					if ctx.Err() == nil {
						log.WarnContext(ctx, "coordinator not reached", slog.Any("error", err))
					}
					continue
				}
				upd.follow(ctx, reply.Version)
			}
		}
	}()
	if err := runner.Run(ctx); err != nil {
		log.ErrorContext(ctx, "worker stopped", slog.Any("error", err))
		return exitError
	}
	if refused.Load() {
		return exitError
	}
	return exitOK
}

type workerConfig struct {
	coordinator string
	token       string
	sources     [][2]string // the coordinator's folder, this machine's
	dir         string
	concurrency int
}

func (w workerConfig) roots() []string {
	out := make([]string, 0, len(w.sources))
	for _, s := range w.sources {
		out = append(out, s[0])
	}
	return out
}

func (w workerConfig) mapRoot(root string) (string, bool) {
	for _, s := range w.sources {
		if s[0] == root {
			return s[1], true
		}
	}
	return "", false
}

func workerSettings(getenv func(string) string, cfg config.Config) (workerConfig, error) {
	w := workerConfig{coordinator: strings.TrimSpace(getenv("PROTOFLIX_COORDINATOR_URL")), concurrency: 1,
		dir: filepath.Join(cfg.CacheDir, "worker")}
	if w.coordinator == "" {
		return w, fmt.Errorf("PROTOFLIX_COORDINATOR_URL is not set")
	}
	tf := strings.TrimSpace(getenv("PROTOFLIX_WORKER_TOKEN_FILE"))
	if tf == "" {
		return w, fmt.Errorf("PROTOFLIX_WORKER_TOKEN_FILE is not set")
	}
	b, err := os.ReadFile(tf)
	if err != nil {
		return w, err
	}
	w.token = strings.TrimSpace(string(b))
	for part := range strings.SplitSeq(getenv("PROTOFLIX_SOURCE_MAP"), ";") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		from, to, ok := strings.Cut(part, "=")
		if !ok {
			to = from
		}
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if !filepath.IsAbs(to) || from == "" {
			return w, fmt.Errorf("PROTOFLIX_SOURCE_MAP %q: expected the coordinator's folder=an absolute folder here", part)
		}
		w.sources = append(w.sources, [2]string{from, filepath.Clean(to)})
	}
	if len(w.sources) == 0 {
		return w, fmt.Errorf("PROTOFLIX_SOURCE_MAP is empty: this worker would see no file of the coordinator")
	}
	if v := strings.TrimSpace(getenv("PROTOFLIX_WORKER_DIR")); v != "" {
		w.dir = filepath.Clean(v)
	}
	if v := strings.TrimSpace(getenv("PROTOFLIX_WORKER_CONCURRENCY")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 16 {
			return w, fmt.Errorf("PROTOFLIX_WORKER_CONCURRENCY %q: expected 1 to 16", v)
		}
		w.concurrency = n
	}
	return w, nil
}

// ffmpegSpecs are the jobs FFmpeg does besides conversions (ADR 0020, step
// 3c): previews, markers of series, loudness of music. One at a time each:
// they read whole files, as on the coordinator.
func ffmpegSpecs(eng ffmpeg.Engine, w workerConfig, client *workerapi.Client, log *slog.Logger) ([]jobs.HandlerSpec, error) {
	previews, err := transcoding.NewPreviewStore(eng, transcoding.PreviewOptions{Dir: filepath.Join(w.dir, "previews"),
		Logger: log.With(slog.String("component", "previews"))})
	if err != nil {
		return nil, err
	}
	cues := func(ctx context.Context, root, rel string, stream int, length time.Duration) ([]catalog.Cue, error) {
		read, err := eng.SubtitleCues(ctx, root, rel, stream, length)
		if err != nil {
			return nil, err
		}
		out := make([]catalog.Cue, len(read))
		for i, c := range read {
			out[i] = catalog.Cue{StartMs: c.StartMs, EndMs: c.EndMs, Text: c.Text}
		}
		return out, nil
	}
	measure := func(ctx context.Context, root, rel string) (catalog.LoudnessMeasure, error) {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			return catalog.LoudnessMeasure{}, err // the disk went: not the file's fault
		}
		l, err := eng.Loudness(ctx, root, rel)
		return catalog.LoudnessMeasure{LUFS: l.LUFS, PeakDB: l.PeakDB}, err
	}
	unreadable := func(err error) bool { return errors.Is(err, transcoding.ErrUnreadable) }
	return []jobs.HandlerSpec{
		{Type: transcoding.JobPreviews, Concurrency: 1, Timeout: 24 * time.Hour,
			Handler: transcoding.RemotePreviewsHandler(previews, w.mapRoot, filepath.Join(w.dir, "previews-out"), client.Upload, client.Call)},
		{Type: catalog.JobMarkers, Concurrency: 1, Timeout: 12 * time.Hour,
			Handler: catalog.RemoteMarkersHandler(eng.AudioFingerprint, cues, w.mapRoot, client.Call, log.With(slog.String("component", "markers")))},
		// The coordinator's budget: a pass every hour, of 20 minutes at most.
		{Type: catalog.JobLoudness, Concurrency: 1, Timeout: 50 * time.Minute,
			Handler: catalog.RemoteLoudnessHandler(measure, unreadable, w.mapRoot, client.Call, 20*time.Minute)},
	}, nil
}
