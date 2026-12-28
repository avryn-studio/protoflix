// Package app assembles the process: it wires configuration, logging and
// transports, starts the enabled roles and stops them gracefully.
//
// Every goroutine started here is owned by Run: Run does not return before
// all of them have exited.
package app

import (
	"protoflix/server/internal/accountexport"
	"protoflix/server/internal/installkey"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/sqlitedb"

	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"protoflix/server/internal/migration"
	migsqlstore "protoflix/server/internal/migration/sqlstore"
	"runtime"
	"slices"
	"sync"
	"time"

	"protoflix/server/internal/backup"
	"protoflix/server/internal/blueprint/studio"
	"protoflix/server/internal/books"
	"protoflix/server/internal/catalog"
	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/discovery"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/events"
	"protoflix/server/internal/guardian"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	libsqlstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/livetv"
	"protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/mediaanalysis/ffprobe"
	masqlstore "protoflix/server/internal/mediaanalysis/sqlstore"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/sandbox"
	modstore "protoflix/server/internal/modules/store"
	"protoflix/server/internal/musicplayer"
	mpsqlstore "protoflix/server/internal/musicplayer/sqlstore"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/offline"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/dns"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/platform/readahead"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/platform/telemetry"
	"protoflix/server/internal/playback"
	playbacksqlstore "protoflix/server/internal/playback/sqlstore"
	"protoflix/server/internal/privatespace"
	privstore "protoflix/server/internal/privatespace/sqlstore"
	"protoflix/server/internal/remote"
	remotestore "protoflix/server/internal/remote/sqlstore"
	"protoflix/server/internal/scanner"
	scansqlstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/system"
	"protoflix/server/internal/transcoding"
	"protoflix/server/internal/transcoding/ffmpeg"
	"protoflix/server/internal/transport/httpapi"
	"protoflix/server/internal/updates"
	"protoflix/server/internal/workerapi"
	workerstore "protoflix/server/internal/workerapi/sqlstore"
)

// Options holds what tests or the command line can inject.
type Options struct {
	// Listener, when set, is used by the api role instead of cfg.HTTPAddr.
	Listener net.Listener
	// AdminListener, when set, enables the admin endpoints on it even if
	// cfg.AdminAddr is empty (tests).
	AdminListener net.Listener
}

// Run starts the roles enabled in cfg and blocks until ctx is cancelled or
// a role fails. On return every role has stopped.
func Run(ctx context.Context, cfg config.Config, log *slog.Logger, o Options) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	keepMemoryPrivate(log)
	dns.Use(cfg.DNS)

	var wg sync.WaitGroup
	start := func(name string, fn func(context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(ctx); err != nil && !errors.Is(err, context.Canceled) {
				cancel(fmt.Errorf("role %s: %w", name, err))
			}
		}()
	}

	roles := make([]string, len(cfg.Roles))
	for i, r := range cfg.Roles {
		roles[i] = string(r)
	}
	log.InfoContext(ctx, "protoflix starting", slog.Any("roles", roles), slog.String("version", buildinfo.Get().Version))
	// Before any child: a cgroup that divides holds no process (audit V1, 5.2).
	if sandbox.Supported {
		if runtime.GOOS == "windows" {
			log.InfoContext(ctx, "modules: each in a container and a job of its own")
		} else if why := sandbox.SetupCgroups(); why != "" {
			log.InfoContext(ctx, "modules: no cgroup of their own, the launcher's limits only", slog.String("reason", why))
		} else {
			log.InfoContext(ctx, "modules: each in its own cgroup")
		}
		// A module that fills the disk of the database stops (audit V1, 5.2).
		guard := external.DiskGuard{DataDir: cfg.DataDir, Log: log} // read now: cfg is replaced below
		start("modules-disk", func(ctx context.Context) error {
			guard.Run(ctx)
			return nil
		})
	}

	tel, err := telemetry.Setup(ctx, telemetry.Options{
		Version: buildinfo.Get().Version, Roles: roles, OTLPEndpoint: cfg.OTLPEndpoint,
	}, log)
	if err != nil {
		return err
	}
	defer func() {
		// Flush pending spans even when ctx is already cancelled.
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := tel.Shutdown(sctx); err != nil {
			log.WarnContext(ctx, "telemetry shutdown", slog.Any("error", err))
		}
	}()

	// The api role makes this process the coordinator: the only one that
	// opens the database (ADR 0020). It is prepared before any role starts
	// so that a locked, outdated or misplaced database stops startup cleanly.
	var (
		cdb   *coordinatorDB
		queue *jobs.Queue
		bus   *events.Bus
		tv    *liveTV
		libs  *library.Service
		scan  *scanner.Scanner
		an    *mediaanalysis.Analyzer
		anDB  *masqlstore.Store
		catDB *catsqlstore.Store
		ident *catalog.Identifier
		meta  *metadataParts
		// previews stays nil without FFmpeg: this server cannot make any.
		previews *transcoding.PreviewStore
		guard    *guardian.Service
		offsite  *backup.Service
		shelf    *books.Service
	)
	cfg = withoutOldEngines(ctx, cfg, log)
	// Downloads and heavy tasks give way to what is watched (ADR 0068).
	pace := yield.New(yield.Options{Log: log.With(slog.String("component", "pace")), CPUTimes: ffmpeg.Engine{}.CPUTimes})
	bench := &benchJob{} // the quick bench's job, its service known once the API runs
	if cfg.HasRole(config.RoleAPI) {
		var err error
		if cdb, err = openCoordinatorDB(ctx, cfg, log); err != nil {
			return err
		}
		defer func() {
			if err := cdb.Close(); err != nil {
				log.WarnContext(ctx, "database close", slog.Any("error", err))
			}
		}()
		bus = events.NewBus(1024)
		if queue, err = jobs.NewQueue(cdb.db, jobs.QueueOptions{Bus: bus, Logger: log}); err != nil {
			return fmt.Errorf("job queue: %w", err)
		}
		defer queue.Close()
		if err := queue.EnsureRecurring(ctx, jobPurgeJobs, "Nettoyage de l'historique des tâches", 24*time.Hour); err != nil {
			return fmt.Errorf("job queue: %w", err)
		}
		// Live TV: after the database in this function, so its FFmpeg
		// processes stop before the database closes (defers run in reverse).
		if tv, err = newLiveTV(cfg, log, cdb, bus); err != nil {
			return fmt.Errorf("live tv: %w", err)
		}
		defer tv.close()
		for _, r := range livetv.Recurring() {
			if err := queue.EnsureRecurring(ctx, r.Type, r.Label, r.Every); err != nil {
				return fmt.Errorf("job queue: %w", err)
			}
		}
		libOpts := library.Options{DataDir: cfg.DataDir, PrivateDir: cfg.PrivateDir, Bus: bus, Logger: log, Scan: scanRequester(queue), IsMedia: scanner.IndexableAny, Places: openedPlaces(log)}
		if cfg.FFmpegPath != "" {
			if previews, err = transcoding.NewPreviewStore(ffmpeg.Engine{Path: cfg.FFmpegPath},
				transcoding.PreviewOptions{Dir: filepath.Join(cfg.CacheDir, "previews"), Logger: log.With(slog.String("component", "previews"))}); err != nil {
				return err
			}
			libOpts.Previews = func(ctx context.Context, src library.Source) error { return enqueuePreviews(ctx, queue, src) }
		}
		libs = library.NewService(libsqlstore.New(cdb.db), libOpts)
		// Before any module starts (newMetadata).
		probed, sources := cfg, libs.Sources // cfg is replaced below
		sandbox.SetProbePaths(func() ([]string, error) { return closedToModules(ctx, probed, sources) })
		shelf = newBooks(cfg, cdb.db, libs, log)
		defer shelf.Close()
		guard = newGuardian(cfg, cdb.db, libs, bus, log)
		scan = scanner.New(scansqlstore.New(cdb.db), scanner.Options{Logger: log.With(slog.String("component", "scanner")),
			Admit: privateQuota(libs, sqlstore.New(cdb.db).GetPolicy, log.With(slog.String("component", "private")))})
		anDB = masqlstore.New(cdb.db)
		catDB = catsqlstore.New(cdb.db)
		if _, err := catDB.RefreshSortKeys(ctx); err != nil {
			return fmt.Errorf("catalogue: %w", err)
		}
		ident = catalog.NewIdentifier(catDB, catalog.IdentifierOptions{Analyses: cfg.FFprobePath != "", Logger: log.With(slog.String("component", "catalog"))})
		if meta, err = newMetadata(ctx, cfg, log, cdb, bus, queue, libs, catDB, tv.svc, pace); err != nil {
			return err
		}
		if meta.books != nil {
			meta.books.SetShelf(shelf)
		}
		defer meta.closeExternal()
		if cfg.FFprobePath == "" {
			log.WarnContext(ctx, "ffprobe not found: files are indexed but not analysed (set PROTOFLIX_FFPROBE_PATH)")
		} else {
			pr := ffprobe.New(ctx, cfg.FFprobePath)
			if pr.Engine() == "" {
				log.WarnContext(ctx, "ffprobe did not answer -version: media analysis disabled", slog.String("path", cfg.FFprobePath))
			} else {
				an = mediaanalysis.NewAnalyzer(anDB, pr, mediaanalysis.Options{Logger: log.With(slog.String("component", "analysis"))})
				log.InfoContext(ctx, "media analysis engine", slog.String("engine", pr.Engine()))
			}
		}
		for _, r := range []struct {
			typ, label string
			every      time.Duration
		}{
			{jobProbeSources, "Vérification des sources des bibliothèques", probeSourcesEvery},
			{jobScanAll, "Réconciliation complète des bibliothèques", scanAllEvery},
		} {
			if err := queue.EnsureRecurring(ctx, r.typ, r.label, r.every); err != nil {
				return fmt.Errorf("job queue: %w", err)
			}
		}
		if offsite, err = newBackup(ctx, cfg, cdb.db, queue, bus, log); err != nil {
			return fmt.Errorf("backups: %w", err)
		}
		if err := ensureGuardianJobs(ctx, queue, guard); err != nil {
			return fmt.Errorf("job queue: %w", err)
		}
		if err := ensureLoudnessJob(ctx, queue, cfg.FFmpegPath); err != nil {
			return fmt.Errorf("job queue: %w", err)
		}
		if err := ensureQualityJob(ctx, queue); err != nil {
			return fmt.Errorf("job queue: %w", err)
		}
		if meta.downloads != nil {
			if err := queue.EnsureRecurring(ctx, downloads.JobFollows, "Playlists YouTube Music suivies", downloads.FollowsEvery); err != nil {
				return fmt.Errorf("job queue: %w", err)
			}
		}
		if err := queue.TakeBackLocal(ctx); err != nil {
			log.WarnContext(ctx, "jobs of the last run not taken back yet", slog.Any("error", err))
		}
		start("livetv", tv.svc.Run)
		start("api", func(ctx context.Context) error {
			return runAPI(ctx, cfg, log, roles, o.Listener, cdb, queue, bus, tv.svc, libs, catDB, meta, previews, guard, offsite, bench, pace, shelf)
		})
		start("backup", func(ctx context.Context) error {
			offsite.Run(ctx)
			return nil
		})
		start("pace", func(ctx context.Context) error {
			pace.Run(ctx)
			return nil
		})
		start("reaper", func(ctx context.Context) error { return runReaper(ctx, queue, log) })
	}
	if cfg.AdminAddr != "" || o.AdminListener != nil {
		start("admin", func(ctx context.Context) error { return runAdmin(ctx, cfg.AdminAddr, o.AdminListener, tel, log) })
	}
	if cfg.HasRole(config.RoleWorker) {
		if queue != nil {
			specs := append(maintenanceHandlers(queue, cdb.db), libraryHandlers(libs)...)
			specs = append(specs, scanHandlers(libs, scan, queue, shelf, an != nil)...)
			specs = append(specs, givingWay(pace, bookHandlers(libs, shelf))...)
			specs = append(specs, givingWay(pace, analysisHandlers(libs, an, anDB, queue, previews != nil))...)
			specs = append(specs, givingWay(pace, previewHandlers(libs, catDB, previews))...)
			specs = append(specs, givingWay(pace, translationHandlers(meta.translations))...)
			specs = append(specs, givingWay(pace, bookTranslationHandlers(meta.books))...)
			specs = append(specs, guardianHandlers(guard)...)
			specs = append(specs, givingWay(pace, qualityHandlers(meta.quality))...)
			specs = append(specs, backupHandlers(offsite)...)
			specs = append(specs, loudnessHandlers(cfg.FFmpegPath, catDB, guard)...)
			specs = append(specs, offlineHandlers(cfg, cdb.db)...)
			specs = append(specs, bench.handlers()...)
			if previews != nil {
				specs = append(specs, givingWay(pace, markerHandlers(libs, catDB, ffmpeg.Engine{Path: cfg.FFmpegPath}.AudioFingerprint, recapCues(ffmpeg.Engine{Path: cfg.FFmpegPath}), log.With(slog.String("component", "markers"))))...)
			}
			specs = append(specs, catalogHandlers(libs, ident, catDB, func(ctx context.Context, l library.Library) {
				meta.afterIdentify(ctx, queue, l)
			})...)
			specs = append(specs, meta.handlers(libs, queue)...)
			if meta.downloads != nil {
				specs = append(specs, meta.downloads.Handlers()...)
			}
			if tv != nil {
				specs = append(specs, tv.svc.JobHandlers()...)
			}
			// What the administrator leaves to remote workers is not run here.
			specs = slices.DeleteFunc(specs, func(s jobs.HandlerSpec) bool { return slices.Contains(cfg.RemoteJobs, s.Type) })
			if len(cfg.RemoteJobs) > 0 {
				log.InfoContext(ctx, "jobs left to remote workers", slog.Any("types", cfg.RemoteJobs))
			}
			start("worker", func(ctx context.Context) error { return runLocalWorker(ctx, queue, specs, log) })
		} else {
			// A remote worker is another command, with its own settings (ADR 0020).
			log.WarnContext(ctx, "worker role without the api role: a remote worker runs `protoflix worker` instead; idling")
			start("worker", func(ctx context.Context) error { return idleRole(ctx, log, config.RoleWorker) })
		}
	}
	if cfg.HasRole(config.RoleScanner) {
		if libs != nil && queue != nil {
			start("scanner", newSourceWatcher(libs, queue, log).Run)
		} else {
			start("scanner", func(ctx context.Context) error { return idleRole(ctx, log, config.RoleScanner) })
		}
	}

	<-ctx.Done()
	wg.Wait()

	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	log.InfoContext(ctx, "protoflix stopped")
	return nil
}

// SetupCodeFile is the file, in the data folder, that holds the code asked to
// create the first administrator while none exists.
const SetupCodeFile = "setup-code"

func runAPI(ctx context.Context, cfg config.Config, log *slog.Logger, roles []string, ln net.Listener, cdb *coordinatorDB, queue *jobs.Queue, bus *events.Bus, tv *livetv.Service, libs *library.Service, catDB *catsqlstore.Store, meta *metadataParts, previews *transcoding.PreviewStore, guard *guardian.Service, offsite *backup.Service, bench *benchJob, pace *yield.Controller, shelf *books.Service) error {
	started := time.Now()
	setupToken := cfg.SetupToken
	if setupToken == "" {
		setupToken = identity.NewSetupToken()
	}
	// The code also goes to a file readable by the server's user and root only,
	// for a newcomer who does not know journalctl (install.sh and postinst
	// print it): removed once the administrator exists.
	codeFile := filepath.Join(cfg.DataDir, SetupCodeFile)
	// The server's key seals the second factors (ADR 0060), like the other secrets kept in the base.
	idKey, err := secretbox.LoadOrCreateKey(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("identity: %w", err)
	}
	idBox, err := secretbox.New(idKey)
	if err != nil {
		return fmt.Errorf("identity: %w", err)
	}
	ids, err := identity.NewService(sqlstore.New(cdb.db).WithBox(idBox), identity.Options{Logger: log, LibrariesExist: libs.Exist, SetupToken: setupToken, Tickets: idBox,
		OnSetup: func() { _ = os.Remove(codeFile) }})
	if err != nil {
		return fmt.Errorf("identity: %w", err)
	}
	// One name everywhere (decided by the owner, 2026-12-10): the sign-in screen, invitations and
	// /server/info say « ProtoFlix (machine) » like discovery, until the administrator names it.
	ids.SetDefaultServerName(machineServerName)
	// `protoflix account reset-password` writes there (ADR 0056).
	ids.SetLocalResetFile(filepath.Join(cfg.DataDir, identity.LocalResetFile))
	if meta != nil && meta.store != nil {
		audit := func(ctx context.Context) {
			if err := httpapi.WriteModuleEvents(ctx, meta.store, ids); err != nil {
				log.ErrorContext(ctx, "modules: audit", slog.Any("error", err))
			}
		}
		audit(ctx)
		go meta.store.RunAuto(ctx, func() modstore.AutoPolicy {
			check, install := meta.updates.ModulePolicy()
			return modstore.AutoPolicy{Check: check, Install: install}
		}, audit)
		// `protoflix module update` asks there.
		go serveModuleUpdates(ctx, cfg.DataDir, log, func(ctx context.Context, only []string) ([]modstore.LocalUpdate, error) {
			done, err := meta.store.UpdateOfficial(ctx, only)
			ctx = context.WithoutCancel(ctx)
			audit(ctx)
			for _, u := range done {
				action := map[string]string{modstore.LocalUpdated: "module.installed", modstore.LocalWentBack: "module.update_failed"}[u.Outcome]
				if action == "" {
					continue
				}
				details := map[string]any{"module": u.ID, "version": u.Version, "source": modstore.OfficialID, "official": true, "on_this_machine": true}
				if u.Reason != "" {
					details["reason"] = u.Reason
				}
				if err := ids.RecordSystemAction(ctx, action, "module", details); err != nil {
					log.ErrorContext(ctx, "modules: audit", slog.Any("error", err))
				}
			}
			return done, err
		})
	}
	_ = os.Remove(codeFile) // last start's: a code changes at each start
	if need, err := ids.SetupRequired(ctx); err == nil && need {
		if cfg.SetupToken != "" {
			log.WarnContext(ctx, "no account yet: create the administrator in the web interface, with the code set in PROTOFLIX_SETUP_TOKEN")
		} else {
			// Shown only while it is of use: it serves once, and changes at each start.
			log.WarnContext(ctx, "no account yet: create the administrator in the web interface, with this code",
				slog.String("setup_code", setupToken), slog.String("setup_code_file", codeFile))
			if err := os.WriteFile(codeFile, []byte(setupToken+"\n"), 0o600); err != nil {
				log.WarnContext(ctx, "setup code: file not written", slog.Any("error", err))
			}
		}
	}
	cat := catalog.NewService(catDB, libs.VisibleIDs)
	meta.together.SetTitles(togetherTitles{cat})
	cat.SetPrivate(func(ctx context.Context, p identity.Principal) (id.ID, bool) {
		l, _, ok, err := libs.PrivateOf(ctx, p.AccountID)
		return l.ID, err == nil && ok
	})
	music := catalog.MusicOptions{Store: catDB, CoverDir: filepath.Join(cfg.CacheDir, "covers")}
	if cfg.FFmpegPath != "" {
		music.ExtractCover = ffmpeg.Engine{Path: cfg.FFmpegPath}.ExtractCover
	}
	cat.EnableMusic(music)
	cat.EnableTrailers(catalog.TrailerOptions{Store: catDB,
		Languages: func(ctx context.Context, p identity.Principal) []string {
			var langs []string
			if prefs, err := ids.Preferences(ctx, p); err == nil {
				langs = prefs.AudioLanguages
			}
			if acc, _, _, err := ids.Me(ctx, p); err == nil {
				langs = append(langs[:len(langs):len(langs)], acc.Locale)
			}
			return langs
		},
		ExternalAllowed: func() bool { return meta != nil && meta.tmdb.VideosAllowed() }})
	go meta.runMusicBrainz(ctx, libs, cat, log)
	if meta.downloads != nil {
		// A filed album's card links its cover only when it has one.
		meta.downloads.SetCoverCheck(func(ctx context.Context, item string) bool {
			album, err := id.Decode(id.Item, item)
			return err == nil && cat.HasAlbumCover(ctx, album)
		})
	}
	cat.SetReview(catDB, meta.choose)
	cat.SetCuration(catDB, meta.provider)
	cat.SetSavedSubtitles(meta.subtitles.Store.Saved)
	meta.subtitles.SetCatalog(cat)
	if meta.translations != nil {
		meta.translations.SetCatalog(cat)
	}
	go sweepSubtitles(ctx, meta.subtitles.Store, catDB, log)
	if meta.books != nil {
		go sweepBookTranslations(ctx, meta.books, log)
	}
	plays := playbacksqlstore.New(cdb.db)
	cat.SetProgress(func(ctx context.Context, accountID id.ID, items []id.ID) (map[id.ID]catalog.Progress, error) {
		rs, err := plays.ProgressOf(ctx, accountID, items)
		out := make(map[id.ID]catalog.Progress, len(rs))
		for k, r := range rs {
			out[k] = catalog.Progress{PositionMs: r.PositionMs, Completed: r.Completed}
		}
		return out, err
	})
	var canEncode func() bool // set when the media engine runs
	var hardwareEncoder func() string
	var readAhead *readahead.Manager // nil: off
	if cfg.ReadAheadMiB > 0 {
		readAhead = readahead.New(readahead.Options{Budget: int64(cfg.ReadAheadMiB) << 20, Logger: log.With(slog.String("component", "readahead"))})
		cat.SetWake(readAhead.Wake)
	}
	popts := playback.Options{AllowExperimental: cfg.PlaybackExperimental, ReadAhead: readAhead, Logger: log.With(slog.String("component", "playback")),
		VoiceBoost: func(ctx context.Context, p identity.Principal) bool {
			prefs, err := ids.Preferences(ctx, p)
			return err == nil && prefs.VoiceBoost != nil && *prefs.VoiceBoost
		},
		StyledAsText: func(ctx context.Context, p identity.Principal) bool {
			prefs, err := ids.Preferences(ctx, p)
			return err == nil && prefs.BurnStyledSubtitles != nil && !*prefs.BurnStyledSubtitles
		},
		// A film watched while it downloads (ADR 0048).
		Arrival: catDB.Arrival}
	if cfg.FFmpegPath == "" {
		log.WarnContext(ctx, "ffmpeg not found: only files playable as they are will play (set PROTOFLIX_FFMPEG_PATH)")
	} else {
		mgr, err := transcoding.NewManager(ffmpeg.Engine{Path: cfg.FFmpegPath, ReadAhead: readAhead, ReserveDir: cfg.TranscodeDir, CacheDir: cfg.CacheDir},
			transcoding.Options{Dir: cfg.TranscodeDir, Hybrid: cfg.TranscodeHybrid, Logger: log.With(slog.String("component", "transcoding"))})
		if err != nil {
			return err
		}
		defer mgr.Shutdown()
		popts.Runner = mgr
		ffmpeg.SetReserveGate(mgr.CardRoom)     // a waiting reserve never takes a viewer's place
		popts.Hybrid = mgr                      // the administrator's choice (playback.TranscodeSettings)
		popts.Policy = mgr                      // the power mode (ADR 0062)
		mgr.SetBenchPlanner(playback.BenchPlan) // the quick bench plans as playback does (ADR 0062)
		popts.EnqueueBench = func(ctx context.Context) (string, error) { return enqueueBench(ctx, queue) }
		canEncode = mgr.CanEncodeVideo
		hardwareEncoder = func() string { return mgr.Hardware().Encoder }
		subs, err := transcoding.NewSubtitleCache(ffmpeg.Engine{Path: cfg.FFmpegPath},
			transcoding.SubtitleOptions{Dir: filepath.Join(cfg.CacheDir, "subtitles"), Logger: log.With(slog.String("component", "subtitles"))})
		if err != nil {
			return err
		}
		defer subs.Shutdown()
		popts.Subtitles = subs
	}
	var playHub *workerapi.PlayHub
	if popts.Runner != nil && cfg.InternalAddr != "" {
		// Conversions during playback on remote workers too (ADR 0020, step 3d).
		playHub, err = workerapi.NewPlayHub(workerapi.PlayOptions{Dir: filepath.Join(cfg.CacheDir, "worker-playback"), Version: buildinfo.Version,
			Logger: log.With(slog.String("component", "workerapi"))})
		if err != nil {
			return err
		}
		popts.Runner = playHub.Runner(popts.Runner)
		go playHub.Run(ctx)
	}
	fed, err := newFederation(cfg, cdb, libs, ids, meta.welcome, pace, log)
	if err != nil {
		return fmt.Errorf("federation: %w", err)
	}
	cat.SetOrigins(fed.Origins) // what linked servers share, on the cards
	cat.SetTwins(fed.Twins)     // a film held twice shows once
	fed.SetImported(cat.ForgetTwins)
	go forgetTwinsOnChange(ctx, bus, cat) // a scan may bring a film a link shares too
	popts.Remote = fed.Remote()
	popts.NoConvertHere = cfg.FederationNoConvertHere
	popts.Runner = fed.Runner(popts.Runner) // the conversions of linked servers too
	cat.SetOnChange(libs.CatalogChanged)
	libs.OnCatalogChange(func(id.ID) { cat.ForgetTotals() })
	if previews != nil {
		cat.SetPreviews(previewLayouts{store: previews, fed: fed})
		fed.SetPreviews(fedPreviews{previews}) // seek bar images go across links
	}
	popts.Events, popts.Pace = bus, pace
	if meta != nil {
		popts.Doctor = meta.doctor
	}
	play := playback.NewService(plays, cat.Playable, playback.NewSigner(meta.secret), popts)
	if err := play.ApplyTranscodeSettings(ctx); err != nil {
		log.WarnContext(ctx, "transcoding settings unreadable: hybrid conversions as configured", slog.Any("error", err))
	}
	if popts.EnqueueBench != nil {
		bench.play.Store(play)
		go benchIfDue(ctx, play, queue, log) // waits for the detection
	}
	fed.SetPlayback(play)
	if meta.cache != nil {
		meta.cache.Provider = federatedArtwork(fed, meta.cache.Provider)
		fed.SetSynced(keepLinkedArtwork(ctx, fed, cat, meta.cache, log))
		fed.SetArtworkFetch(artworkFetch(cat, meta.cache))
	}
	go fed.Run(ctx)
	go fed.RunTunnels(ctx) // the reverse connection: reachable without an open port
	if meta.meet != nil {
		meta.meet.attach(fed)
	}
	go fed.RunMeet(ctx) // through two boxes, when the meeting point is on (ADR 0052)
	if cfg.FederationTLSAddr != "" {
		// Its own HTTPS for linked servers, pinned by its key (links v2).
		go func() {
			if err := fed.ServeTLS(ctx, cfg.FederationTLSAddr); err != nil {
				log.ErrorContext(ctx, "federation: own HTTPS not open", slog.String("address", cfg.FederationTLSAddr), slog.Any("error", err))
			}
		}()
	}
	if err := play.LoadPlacement(ctx); err != nil {
		log.WarnContext(ctx, "transcoding: the placement chosen in the administration could not be read: the defaults stand", slog.Any("error", err))
	}
	if n, err := play.Recover(ctx); err != nil {
		return fmt.Errorf("playback: %w", err)
	} else if n > 0 {
		log.InfoContext(ctx, "playback: conversions of the previous run ended", slog.Int("sessions", n))
	}
	go runPlaybackReaper(ctx, play, log)
	busy := func(ctx context.Context) (bool, error) {
		if tv != nil && tv.Streaming() > 0 {
			return true, nil
		}
		return play.HasLive(ctx)
	}
	meta.updates.SetBusy(busy)
	guard.SetBusy(busy) // the guardian reads nothing while someone watches (ADR 0032)
	go meta.updates.Run(ctx)
	var prober mediaanalysis.Prober
	if cfg.FFprobePath != "" {
		prober = ffprobe.New(ctx, cfg.FFprobePath)
	}
	spaces, err := privatespace.New(privstore.New(cdb.db), libs, privatespace.Options{Dir: cfg.PrivateDir, MaxTotal: cfg.PrivateMaxBytes, Prober: prober, IsMedia: scanner.IndexableAny, CheckBook: books.CheckFile,
		ThumbDir: filepath.Join(cfg.CacheDir, "photos"), MakeThumbnail: ffmpeg.Engine{Path: cfg.FFmpegPath}.Thumbnail,
		Logger: log.With(slog.String("component", "private"))})
	if err != nil {
		return err
	}
	if err := spaces.Settle(ctx); err != nil {
		log.WarnContext(ctx, "private spaces: folders not settled", slog.Any("error", err))
	}
	// A copy of an account's data, for itself (audit V1, 7.6).
	exports, err := accountexport.New(accountexport.Options{Dir: filepath.Join(cfg.DataDir, "exports"),
		Rows: func(ctx context.Context, account id.ID) (map[string][]map[string]any, error) {
			return sqlitedb.AccountRows(ctx, cdb.db.Reader(), account.Bytes())
		},
		Files:   spaces.AccountDir,
		Version: buildinfo.Get().Version,
		Log:     log.With(slog.String("component", "export"))})
	if err != nil {
		return err
	}
	// New rights end the account's playbacks, which start again under them (audit V1, 11.1).
	ids.SetPolicyChanged(func(ctx context.Context, account id.ID) {
		if err := play.RightsChanged(context.WithoutCancel(ctx), account); err != nil {
			log.WarnContext(ctx, "playback: ending after new rights", slog.Any("error", err))
		}
	})
	ids.SetAccountCleanup(func(ctx context.Context, account id.ID) error {
		if err := play.EndAccount(ctx, account); err != nil {
			return err
		}
		// Modules kept data under its pseudonyms: each is asked to drop them.
		if meta != nil && meta.subjects != nil {
			if err := meta.subjects.ForgetAccount(ctx, account); err != nil {
				return err
			}
		}
		if meta.downloads != nil {
			if err := meta.downloads.ForgetAccount(ctx, account); err != nil {
				return err
			}
		}
		// Its links and what they brought (audit V1, 7.6).
		if err := fed.ForgetAccount(ctx, account); err != nil {
			return err
		}
		if err := exports.Remove(account); err != nil {
			return err
		}
		return spaces.RemoveAccount(ctx, account)
	})
	if meta.downloads != nil {
		go meta.downloads.RunExpiry(ctx) // a failure leaves the list after a while
		accounts := sqlstore.New(cdb.db)
		meta.downloads.SetPrivate(downloads.PrivateSpace{Target: spaces.DownloadTarget,
			Room: func(ctx context.Context, account id.ID) (int64, error) {
				pol, err := accounts.GetPolicy(ctx, account)
				if err != nil {
					return 0, err
				}
				return spaces.Room(ctx, account, pol.PrivateQuotaBytes)
			}})
	}
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := spaces.Purge(ctx); err != nil && ctx.Err() == nil {
					log.WarnContext(ctx, "private space: abandoned uploads", slog.Any("error", err))
				} else if n > 0 {
					log.InfoContext(ctx, "private space: abandoned uploads removed", slog.Int("uploads", n))
				}
			}
		}
	}()
	go func() {
		if n, err := cat.AnalyzeCachedArtwork(ctx, meta.cache); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "artwork: tones of cached images", slog.Any("error", err))
		} else if n > 0 {
			log.InfoContext(ctx, "artwork: tones of cached images", slog.Int("images", n))
		}
	}()
	if catDB != nil {
		// Titles read from file names before naming learnt dashes and capitals (revue V1, 2.9).
		go func() {
			if n, err := catDB.RetitleFromFileNames(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "catalog: titles from file names", slog.Any("error", err))
			} else if n > 0 {
				log.InfoContext(ctx, "catalog: titles from file names read again", slog.Int("films", n))
			}
		}()
	}
	meta.screensaver.SetSources(screensaverSources(cat, spaces))
	notes, notesOutside, err := newNotify(cfg, cdb.db, bus, guard, meta, ids, log)
	if err != nil {
		return fmt.Errorf("notifications: %w", err)
	}
	go notes.Run(ctx)
	advised := newAdvice(cdb.db, cat, bus, notes, log)
	defer advised.Wait()
	arrivals := newRequests(cdb.db, meta, cat, bus, notes, log)
	arrivals.Add(lookForWishes(cdb.db, cat, notes, log))
	go arrivals.Run(ctx)
	go notesOutside.Run(ctx)
	fed.SetCopyDone(copyNotifier(notes, log))
	fed.SetLinkDead(deadLinkNotifier(notes, log))
	copies := newOffline(cfg, cdb.db, queue, offline.Options{Media: cat.Playable, Plan: play.Preview,
		// A title a link shares goes to a phone only if it may be copied (ADR 0050).
		Linked: func(ctx context.Context, f id.ID) (bool, string, error) {
			linked, lv, err := fed.LinkedFile(ctx, f)
			return linked, string(lv), err
		},
		OpenLinked: fed.OpenLinkedFile}, log)
	go copies.Run(ctx)
	sys := system.New(system.Options{DataDir: cfg.DataDir, CacheDir: cfg.CacheDir, TranscodeDir: cfg.TranscodeDir,
		FFmpegPath: cfg.FFmpegPath, EngineVersion: ffmpeg.Engine{Path: cfg.FFmpegPath}.Version, DBVersion: cdb.db.SQLiteVersion, CanEncode: canEncode, HardwareEncoder: hardwareEncoder, Started: started})
	tvs := remote.New(remotestore.New(cdb.db), bus, log.With(slog.String("component", "remote")))
	if err := tvs.DriveSystem(ctx, remotestore.NewSystem(cdb.db, idBox)); err != nil {
		return err
	}
	tvs.LendTitles(meta.secret, fedAccounts{sqlstore.New(cdb.db)}, cat)
	var player *musicplayer.Service
	if cat.MusicEnabled() {
		po := musicplayer.Options{Store: mpsqlstore.New(cdb.db), Library: cat, Bus: bus, TVs: tvs,
			Logger: log.With(slog.String("component", "musicplayer"))}
		if meta.downloads != nil {
			po.YouTube = playerYouTube{dl: meta.downloads, log: po.Logger}
		}
		player = musicplayer.New(po)
	}
	serverKey, err := notify.LoadOrCreateInstallKey(cfg.DataDir)
	if err != nil {
		return err
	}
	keyHistory, err := installkey.LoadHistory(cfg.DataDir)
	if err != nil {
		return err
	}
	workers := workerstore.New(cdb.db)
	if cfg.InternalAddr != "" {
		// The internal API of the remote workers, in TLS with the installation key (ADR 0020).
		api := workerapi.NewServer(workerapi.Options{Version: buildinfo.Version, Queue: queue, Store: workers, Kinds: remoteKinds(remoteParts{cfg: cfg, db: cdb.db, libs: libs, queue: queue, catDB: catDB, previews: previews, guard: guard}), Key: serverKey,
			Dir: filepath.Join(cfg.CacheDir, "worker-uploads"), Play: playHub, Logger: log.With(slog.String("component", "workerapi"))})
		go func() {
			if err := api.Serve(ctx, cfg.InternalAddr); err != nil {
				log.ErrorContext(ctx, "internal API for remote workers not open", slog.String("address", cfg.InternalAddr), slog.Any("error", err))
			}
		}()
	}
	reports := errorReports(cfg, log, bus, sys)
	handler := httpapi.NewHandler(httpapi.Options{
		Logger:                   log,
		Diagnostic:               newDiagnostic(log, started, sys, play, meta.mods, guard, reports),
		ServerKey:                serverKey,
		KeyHistory:               keyHistory,
		RecentErrors:             logging.RecentOf(log),
		LogLevel:                 logging.LevelOf(log),
		ErrorReports:             reports,
		Build:                    buildinfo.Get(),
		Roles:                    roles,
		TrustedProxies:           cfg.TrustedProxies,
		ReadyChecks:              []httpapi.Check{{Name: "database", Func: cdb.db.Ping}},
		Identity:                 ids,
		WebDir:                   cfg.WebDir,
		ClientsDir:               cfg.ClientsDir,
		TakenClientsDir:          updates.TakenClientsDir(cfg.DataDir),
		LocalNetworks:            cfg.LocalNetworks,
		NotLocal:                 containerGateways(cfg, log),
		PlainPasswordFromOutside: cfg.PlainPasswordFromOutside,
		AccountExport:            exports,
		AllowedOrigins:           cfg.AllowedOrigins,
		Jobs:                     queue,
		Events:                   bus,
		LiveTV:                   tv,
		Libraries:                libs,
		Catalog:                  cat,
		Artwork:                  meta.cache,
		Modules:                  meta.mods,
		MetadataSources:          metadataSourceIDs,
		Surfaces:                 newSurfaces(meta, ids, cat),
		Updates:                  meta.updates,
		Workers:                  workers,
		WorkerPin:                workerapi.Pin(serverKey.Public().(ed25519.PublicKey)),
		InternalAPI:              cfg.InternalAddr != "",
		ModuleStore:              meta.store,
		Studio:                   studio.New(cfg.DataDir),
		Playback:                 play,
		Private:                  spaces,
		Books:                    shelf,
		Downloads:                meta.downloads,
		Subtitles:                meta.subtitles,
		Translations:             meta.translations,
		BookTranslations:         meta.books,
		Guardian:                 guard,
		Quality:                  meta.quality,
		Backup:                   offsite,
		Welcome:                  meta.welcome,
		Together:                 meta.together,
		GuardianVerify:           guardianRequester(queue),
		Notify:                   notes,
		Advice:                   advised,
		Requests:                 meta.requests,
		NotifyOutside:            notesOutside,
		Offline:                  copies,
		Screensaver:              meta.screensaver,
		Federation:               fed,
		Remote:                   tvs,
		MusicPlayer:              player,
		Migration:                migration.NewService(migsqlstore.New(cdb.db), migration.Options{Changed: libs.CatalogChanged}),
		System:                   sys,
		Closing:                  ctx.Done(),
	})
	srv := httpapi.NewServer(cfg.HTTPAddr, handler, log)
	fed.SetAppHandler(handler) // the apps' ways through the boxes reach the same API (ADR 0067)

	if ln == nil {
		var err error
		ln, err = net.Listen("tcp", cfg.HTTPAddr)
		if err != nil {
			return fmt.Errorf("listen %s: %w", cfg.HTTPAddr, err)
		}
	}
	outbound.AddOwnPort(ln.Addr())
	ln = httpapi.LimitListener(ln, httpapi.MaxConns, httpapi.MaxConnsPerAddr, cfg.TrustedProxies)
	log.InfoContext(ctx, "http listening", slog.String("addr", ln.Addr().String()))
	if !cfg.DiscoveryOff {
		if addr, ok := ln.Addr().(*net.TCPAddr); ok && announced(addr) {
			rec := discoveryRecords(serverName(ctx, cdb), addr.Port)
			rec.Fingerprint = discovery.Fingerprint(serverKey.Public().(ed25519.PublicKey))
			// A name given in the settings is announced at once, without a restart (V2, administration).
			rec.Live = discovery.NewName(rec.Instance)
			ids.SetServerRenamed(func(name string) { rec.Live.Set(dnsLabel(name)) })
			go discovery.Run(ctx, rec, log.With(slog.String("component", "discovery")))
		}
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http serve: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	if err != nil {
		log.WarnContext(ctx, "http shutdown incomplete, closing connections", slog.Any("error", err))
		_ = srv.Close()
	}
	if serr := <-serveErr; serr != nil && !errors.Is(serr, http.ErrServerClosed) {
		return fmt.Errorf("http serve: %w", serr)
	}
	return err
}

// idleRole is a placeholder until job and scan handlers exist: it reports
// that the role runs with nothing registered, then waits for shutdown.
func idleRole(ctx context.Context, log *slog.Logger, r config.Role) error {
	log.InfoContext(ctx, "role started, no handler registered", slog.String("role", string(r)))
	<-ctx.Done()
	log.InfoContext(ctx, "role stopped", slog.String("role", string(r)))
	return nil
}
