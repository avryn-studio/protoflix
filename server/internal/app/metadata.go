package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/books/translate"
	"protoflix/server/internal/catalog"
	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	idsqlstore "protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/livetv"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/metadata/musicbrainz"
	"protoflix/server/internal/metadata/tmdb"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/external"
	modsqlstore "protoflix/server/internal/modules/sqlstore"
	modstore "protoflix/server/internal/modules/store"
	"protoflix/server/internal/modules/subject"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/playback"
	playbacksqlstore "protoflix/server/internal/playback/sqlstore"
	"protoflix/server/internal/quality"
	"protoflix/server/internal/requests"
	reqsqlstore "protoflix/server/internal/requests/sqlstore"
	"protoflix/server/internal/screensaver"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/subtitles"
	"protoflix/server/internal/subtitles/ai"
	"protoflix/server/internal/surfaces"
	"protoflix/server/internal/together"
	"protoflix/server/internal/transcoding/ffmpeg"
	"protoflix/server/internal/updates"
	"protoflix/server/internal/welcome"
	welcomesqlstore "protoflix/server/internal/welcome/sqlstore"
)

// Metadata job types.
const (
	jobMatch    = "metadata.match"
	jobMatchAll = "metadata.match_all"
	// matchAllEvery: unmatched items are asked again after 30 days, matched
	// ones after five months (catalog.RefreshAfter); the
	// daily pass only picks those due.
	matchAllEvery = 24 * time.Hour
)

// metadataSourceIDs are the metadata sources set under
// /admin/metadata-sources: functions of the server, not catalogue modules.
var metadataSourceIDs = []string{tmdb.ModuleID, musicbrainz.ModuleID}

// metadataParts gathers the module catalogue and the TMDB provider.
type metadataParts struct {
	mods *modules.Service
	// box seals what the server keeps secret, and the secrets modules keep.
	box  modules.Sealer
	tmdb *tmdb.Module
	// graph is the source a module made without code gives, when the TMDB
	// built in is not set up.
	graph metadataGraph
	// tv is Live TV, which a module may be a source of (role "tv").
	tv      *livetv.Service
	matcher *catalog.Matcher
	cache   *catalog.ArtworkCache
	secret  []byte // the server secret key (playback tokens derive from it)
	// downloads is the downloads module (ADR 0017), nil without libraries.
	downloads *downloads.Service
	// subtitles keeps what the subtitle module fetched (ADR 0024, lot 8).
	subtitles *subtitles.Service
	// translations makes tracks with a model (ADR 0069), nil without libraries.
	translations *ai.Service
	// books translates books with the same models (ADR 0076), nil without libraries.
	books *translate.Service
	// external are the modules that run as separate programs (ADR 0024).
	external []*external.Module
	// subjects are the modules' pseudonyms for accounts (ADR 0030).
	subjects *subject.Keys
	doctor   *playback.Doctor
	welcome  *welcome.Service
	quality  *quality.Service // quality control of the library (ADR 0072)
	// together is synced playback (ADR 0064); it reads the catalogue once there is one.
	together *together.Service
	// requests is the « Demandes » module (ADR 0071), completed once there is a catalogue.
	requests *requests.Service
	meet     *meetSwitch // the meeting point of linked servers (ADR 0052)
	// screensaver makes the TV screensaver's scenes (ADR 0043).
	screensaver *screensaver.Service
	// surfaces shows modules in the clients (ADR 0030).
	surfaces *surfaces.Registry
	// store installs modules (ADR 0024). Nil if its state cannot be read: the
	// server then runs without them.
	store   *modstore.Store
	videos  catalog.TrailerStore
	updates *updates.Service
	// brainz completes albums; brainzWake starts a pass when it is switched on.
	brainz     *musicbrainz.Module
	brainzWake chan struct{}
	log        *slog.Logger
}

// serverLanguage reads the server's language, "" when it cannot.
func serverLanguage(db *sqlitedb.DB) func() string {
	ids := idsqlstore.New(db)
	return func() string {
		l, err := ids.GetDefaultLocale(context.Background())
		if err != nil {
			return ""
		}
		return l
	}
}

// newMetadata prepares the modules (ADR 0022) with TMDB (ADR 0016).
func newMetadata(ctx context.Context, cfg config.Config, log *slog.Logger, cdb *coordinatorDB, bus *events.Bus,
	q *jobs.Queue, libs *library.Service, catDB *catsqlstore.Store, tv *livetv.Service, pace *yield.Controller) (*metadataParts, error) {
	key, err := secretbox.LoadOrCreateKey(cfg.DataDir)
	if err != nil && !errors.Is(err, secretbox.ErrKeyExposed) {
		return nil, fmt.Errorf("secrets key: %w", err)
	}
	box, err := secretbox.New(key)
	if err != nil {
		return nil, fmt.Errorf("secrets key: %w", err)
	}
	m := &metadataParts{brainzWake: make(chan struct{}, 1), secret: key, tmdb: &tmdb.Module{BuiltInKey: buildinfo.TMDBKey, ServerLanguage: serverLanguage(cdb.db)}, matcher: catalog.NewMatcher(catDB, log.With(slog.String("component", "metadata")))}
	m.tv = tv
	m.box = box
	m.subtitles = subtitles.NewService(subtitles.NewStore(filepath.Join(cfg.DataDir, "subtitles")))
	m.videos, m.log = catDB, log.With(slog.String("component", "metadata"))
	m.tmdb.OnConfigured = func(enabled bool) {
		if m.mods != nil {
			m.mods.Recheck(context.WithoutCancel(ctx), requests.ModuleID) // it works with this source, or waits for one
		}
		if enabled {
			// Newly enabled or reconfigured: match every library now.
			if _, _, err := q.Enqueue(context.WithoutCancel(ctx), jobs.EnqueueRequest{Type: jobMatchAll,
				Label: "Recherche des fiches TMDB", IdempotencyKey: "now", MaxAttempts: 3, Priority: 30}); err != nil {
				log.WarnContext(ctx, "metadata: enqueue", slog.Any("error", err))
			}
		}
	}
	mods := []modules.Module{m.tmdb}
	if libs != nil {
		// The Mega-Debrid module's state follows its account (linked on its own screen).
		m.downloads = newDownloads(ctx, cfg, log, cdb, bus, q, libs, box, func(ctx context.Context) {
			if m.mods != nil {
				m.mods.Recheck(ctx, "debrid.megadebrid")
			}
		}, pace)
		mods = append(mods, &downloads.Module{S: m.downloads}, &downloads.ArchivesModule{S: m.downloads})
	}
	if libs != nil && q != nil {
		q.SetPrivacy(jobPrivacy(libs, m.downloads))
		q.SetHeld(func(kind string) bool {
			return (kind == jobPreviews || kind == jobMarkers || kind == jobAnalyse || kind == jobSubtitleLines || kind == jobSubtitleTranslate || kind == jobBookTranslate || kind == jobQualityCheck || kind == jobQualityRead) && !pace.Heavy().Open()
		})
	}
	if libs != nil && q != nil {
		o := ai.Options{Store: m.subtitles.Store, Queue: translationQueue{q}, Log: log.With(slog.String("component", "subtitles"))}
		if cfg.FFmpegPath != "" {
			o.Engine = ffmpeg.Engine{Path: cfg.FFmpegPath}
		}
		m.translations = ai.New(o)
		mods = append(mods, &ai.Module{S: m.translations, OnConfigured: func() {
			if m.mods != nil {
				m.mods.Recheck(context.WithoutCancel(ctx), translate.ModuleID) // the same keys
			}
		}})
		m.books = newBookTranslations(cfg, cdb.db, q, libs, m.translations, log)
		mods = append(mods, &translate.Module{S: m.books})
	}
	mods = append(mods, &livetv.FreeboxModule{S: tv}, &livetv.IPTVModule{S: tv})
	if m.downloads != nil {
		// A downloaded album the names do not make sure of is checked there (ADR 0036, §3 bis).
		m.downloads.UseAlbums(func() metadata.MusicSource {
			if src := m.brainz.Source(); src != nil {
				return src
			}
			return m.graph.albums()
		})
	}
	m.brainz = &musicbrainz.Module{Version: buildinfo.Version, OnConfigured: func(enabled bool) {
		if enabled {
			select {
			case m.brainzWake <- struct{}{}:
			default:
			}
		}
	}}
	mods = append(mods, m.brainz)
	m.doctor = playback.NewDoctor(playbacksqlstore.New(cdb.db))
	mods = append(mods, m.doctor.Module())
	if libs != nil && q != nil {
		m.quality = newQuality(cfg, cdb.db, q, bus, log)
		mods = append(mods, &quality.Module{S: m.quality})
	}
	m.welcome = welcome.New(welcomesqlstore.New(cdb.db))
	mods = append(mods, &welcome.Module{S: m.welcome})
	m.together = together.New(nil, bus, log.With(slog.String("component", "together")))
	mods = append(mods, &together.Module{S: m.together})
	m.requests = requests.New(requests.Options{Store: reqsqlstore.New(cdb.db), Source: m.titleSource})
	mods = append(mods, &requests.Module{S: m.requests})
	m.screensaver = screensaver.New(screensaver.Options{Log: log.With(slog.String("component", "screensaver"))})
	mods = append(mods, &screensaver.Module{S: m.screensaver})
	m.updates = newUpdates(cfg, log)
	modulesURL, _ := modstore.Official()
	mods = append(mods, &updates.Module{S: m.updates, DefaultURL: buildinfo.UpdateURL, ModulesURL: modulesURL})
	m.meet = &meetSwitch{}
	mods = append(mods, &meetModule{sw: m.meet})
	m.subjects = subject.NewKeys(modsqlstore.New(cdb.db), box)
	if m.downloads != nil {
		// YouTube Music knows each account by its pseudonym only (ADR 0059).
		ids := idsqlstore.New(cdb.db)
		m.downloads.SetYouTubeWho(func(ctx context.Context, account id.ID) (string, bool, error) {
			acc, err := ids.GetAccount(ctx, account)
			if err != nil {
				return "", false, err
			}
			v, err := m.subjects.Of(ctx, ytmusicwire.ModuleID, account)
			return v, acc.Role == identity.RoleAdmin, err
		})
	}
	m.surfaces = surfaces.New(surfaces.Options{Store: modsqlstore.New(cdb.db), Bus: bus, Subject: m.subjects.Of,
		Log:     log.With(slog.String("component", "surfaces")),
		Enabled: func(ctx context.Context, module string) bool { return m.mods != nil && m.mods.Enabled(ctx, module) },
		Origin: func(ctx context.Context, module string) (string, string) {
			if m.mods == nil {
				return "", ""
			}
			v, err := m.mods.Get(ctx, module)
			if err != nil {
				return "", ""
			}
			for _, n := range v.Notices {
				if n.Code == "unofficial" {
					return v.Name, n.Detail
				}
			}
			return v.Name, "official"
		}})
	mods = append(mods, m.loadDevModules(ctx, cfg, log, mods)...)
	mods = append(mods, m.loadInstalled(ctx, cfg, log, mods)...)
	m.mods = modules.NewService(modsqlstore.New(cdb.db), box, bus, mods...)
	if m.store != nil {
		m.store.SetCatalog(m.mods)
	}
	// A module's state follows its sources, added on their own screens.
	tv.SetSourcesChanged(func(ctx context.Context) {
		m.mods.Recheck(ctx, livetv.FreeboxModuleID)
		m.mods.Recheck(ctx, livetv.IPTVModuleID)
	})
	m.cache = &catalog.ArtworkCache{Dir: filepath.Join(cfg.CacheDir, "artwork"), Provider: m.provider}
	if m.downloads != nil {
		// A download says what it is from the moment it is added (V2).
		m.downloads.SetRecognizer(m.recognizer(catDB))
	}
	if err := m.mods.Start(ctx); err != nil {
		return nil, fmt.Errorf("modules: %w", err)
	}
	if err := q.EnsureRecurring(ctx, jobMatchAll, "Recherche des fiches TMDB", matchAllEvery); err != nil {
		return nil, err
	}
	// Films and series split in two by the names of their files come together once, without waiting for the day's round.
	if n, err := catDB.AskAgainSplit(ctx, time.Now().UTC()); err != nil {
		log.WarnContext(ctx, "metadata: split works", slog.Any("error", err))
	} else if n > 0 {
		log.InfoContext(ctx, "metadata: split works asked for again", slog.Int("works", n))
		if _, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobMatchAll,
			Label: "Recherche des fiches TMDB", IdempotencyKey: "now", MaxAttempts: 3, Priority: 30}); err != nil {
			log.WarnContext(ctx, "metadata: enqueue", slog.Any("error", err))
		}
	}
	return m, nil
}

// loadDevModules loads a developer's unsigned modules, when asked for by the
// environment (ADR 0024). A module with something wrong is left out and logged.
func (m *metadataParts) loadDevModules(ctx context.Context, cfg config.Config, log *slog.Logger, builtin []modules.Module) []modules.Module {
	if cfg.ModulesDevDir == "" {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		log.ErrorContext(ctx, "modules: cannot find this program", slog.Any("error", err))
		return nil
	}
	taken := make([]string, len(builtin))
	for i, b := range builtin {
		taken[i] = b.Manifest().ID
	}
	log.WarnContext(ctx, "modules: loading unsigned modules for development", slog.String("dir", cfg.ModulesDevDir))
	found, errs := external.Discover(cfg.ModulesDevDir, taken, external.Options{
		DataDir: cfg.DataDir, Launcher: self, LauncherArgs: []string{"module-exec"}, Development: true, Sealer: m.box,
		Log: log.With(slog.String("component", "modules")), Surfaces: m.surfaces, Forgets: m.subjects,
		Changed: func(id string) {
			if m.mods != nil {
				m.mods.Recheck(context.WithoutCancel(ctx), id)
			}
		},
		// A described module of the folder runs on the folder's engine, or on the one
		// installed from the official repository (ADR 0038).
		Engines: func(id string, format int) *external.Engine {
			if m.store != nil {
				return m.store.Engine(id, format)
			}
			return nil
		},
	})
	for _, err := range errs {
		log.WarnContext(ctx, "modules: left out", slog.Any("error", err))
	}
	out := make([]modules.Module, len(found))
	for i, f := range found {
		out[i] = f
		if f.Manifest().ID == torrentwire.ModuleID && m.downloads != nil {
			out[i] = &downloads.TorrentModule{TorrentProgram: f, S: m.downloads}
		}
		if f.Manifest().ID == archivewire.ModuleID && m.downloads != nil {
			out[i] = &downloads.RarModule{ArchiveProgram: f, S: m.downloads}
		}
		if f.Manifest().ID == ytmusicwire.ModuleID && m.downloads != nil {
			out[i] = &downloads.YTMusicModule{TorrentProgram: f, S: m.downloads}
		}
		m.external = append(m.external, f)
	}
	return out
}

// loadInstalled opens the module store and returns what is installed. Nothing here
// can stop the server (ADR 0024, criterion 8).
func (m *metadataParts) loadInstalled(ctx context.Context, cfg config.Config, log *slog.Logger, others []modules.Module) []modules.Module {
	self, err := os.Executable()
	if err != nil {
		log.ErrorContext(ctx, "modules: cannot find this program", slog.Any("error", err))
		return nil
	}
	url, key := modstore.Official()
	st, err := modstore.New(modstore.Options{DataDir: cfg.DataDir, Launcher: self, LauncherArgs: []string{"module-exec"},
		OfficialURL: url, OfficialKey: key, Log: log.With(slog.String("component", "modules")), Surfaces: m.surfaces, Forgets: m.subjects, Sealer: m.box,
		Purged: func(ctx context.Context, id string) error {
			if id == downloads.DebridModuleID && m.downloads != nil {
				return m.downloads.ForgetDebrid(ctx)
			}
			return nil
		},
		Build: func(d external.Definition, execDir string, o external.Options) modstore.Runner {
			program := external.New(d, execDir, o)
			if slices.Contains(d.Roles, blueprint.RoleMetadata) {
				return &metadataModule{metadataProgram: program, graph: &m.graph, changed: m.tmdb.OnConfigured}
			}
			if slices.Contains(d.Roles, blueprint.RoleTV) && m.tv != nil {
				return &livetv.SourceModule{ModuleProgram: program, S: m.tv, Recordings: slices.Contains(d.Roles, blueprint.RoleRecordings)}
			}
			if slices.Contains(d.Roles, blueprint.RoleMusic) {
				return &metadataModule{metadataProgram: program, graph: &m.graph, changed: m.brainz.OnConfigured, music: true}
			}
			if d.ID == subtitles.ModuleID || slices.Contains(d.Roles, blueprint.RoleSubtitles) {
				return &subtitles.Module{Program: program, S: m.subtitles}
			}
			if m.downloads == nil {
				return program
			}
			switch {
			case d.ID == downloads.DebridModuleID || slices.Contains(d.Roles, blueprint.RoleDebrid):
				return &downloads.DebridModule{DebridProgram: program, S: m.downloads}
			case downloads.IsClientModule(d.ID) || slices.Contains(d.Roles, blueprint.RoleTransfer):
				return &downloads.ClientModule{DebridProgram: program, S: m.downloads}
			case slices.Contains(d.Roles, blueprint.RoleDownloads):
				return &downloads.PolicyModule{PolicyProgram: program, S: m.downloads}
			case d.ID == downloads.SearchModuleID || slices.Contains(d.Roles, blueprint.RoleSearch):
				return &downloads.SearchModule{DebridProgram: program, S: m.downloads}
			case d.ID == torrentwire.ModuleID:
				return &downloads.TorrentModule{TorrentProgram: program, S: m.downloads}
			case d.ID == archivewire.ModuleID:
				return &downloads.RarModule{ArchiveProgram: program, S: m.downloads}
			case d.ID == ytmusicwire.ModuleID:
				return &downloads.YTMusicModule{TorrentProgram: program, S: m.downloads}
			}
			return program
		},
		Changed: func(id string) {
			if m.mods != nil {
				m.mods.Recheck(context.WithoutCancel(ctx), id)
			}
		}})
	if err != nil {
		log.ErrorContext(ctx, "modules: installed modules left out", slog.Any("error", err))
		return nil
	}
	m.store = st
	taken := make([]string, len(others))
	for i, o := range others {
		taken[i] = o.Manifest().ID
	}
	return st.Load(taken)
}

// closeExternal ends the external modules' programs.
func (m *metadataParts) closeExternal() {
	for _, e := range m.external {
		e.Close()
	}
	if m.store != nil {
		m.store.Close()
	}
}

// provider returns the provider of a source tag, nil when unusable: the TMDB
// with the administrator's key, else the module that takes its role, else the
// TMDB that works by itself (ADR 0074).
func (m *metadataParts) provider(source string) metadata.Provider {
	if source != "provider:tmdb" {
		return nil
	}
	m.tmdb.Follow()
	c := m.tmdb.Provider()
	// A module installed to take its role was chosen; the one that works by
	// itself was not.
	if c != nil && !m.tmdb.ByDefault() {
		return c
	}
	if p, _ := m.graph.get(); p != nil {
		return p
	}
	if c != nil {
		return c
	}
	return nil
}

// sourceEnabled says whether the films and series source is on: the TMDB built
// in, or a module in its role.
func (m *metadataParts) sourceEnabled(ctx context.Context) bool {
	if m.tmdb.Provider() != nil {
		return m.mods.Enabled(ctx, tmdb.ModuleID)
	}
	p, _ := m.graph.get()
	return p != nil
}

// choose applies an administrator's choice.
func (m *metadataParts) choose(ctx context.Context, itemID id.ID, kind catalog.Kind, provider, externalID string) (id.ID, error) {
	p := m.provider("provider:" + provider)
	if p == nil {
		return itemID, modules.ErrDisabled
	}
	return m.matcher.Apply(ctx, p, itemID, kind, externalID)
}

type matchPayload struct {
	LibraryID string `json:"library_id"`
}

// enqueueMatch queues the matching of a library (one live per library).
func enqueueMatch(ctx context.Context, q *jobs.Queue, l library.Library) error {
	lid := id.Encode(id.Library, l.ID)
	_, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobMatch, Label: "Fiches TMDB de " + l.Name, LabelParams: map[string]string{"library": l.Name}, Priority: 30,
		MaxAttempts: 5, IdempotencyKey: "match:" + l.ID.String(), Payload: matchPayload{LibraryID: lid},
		Subject: &jobs.Subject{Kind: "library", ID: lid, LibraryID: lid}})
	return err
}

// afterIdentify queues matching once new files are identified.
func (m *metadataParts) afterIdentify(ctx context.Context, q *jobs.Queue, l library.Library) {
	if m == nil || m.provider("provider:tmdb") == nil || (l.Kind != library.Movies && l.Kind != library.Series) {
		return
	}
	_ = enqueueMatch(ctx, q, l)
}

// handlers run matching (local: the coordinator writes the catalogue).
func (m *metadataParts) handlers(libs *library.Service, q *jobs.Queue) []jobs.HandlerSpec {
	if m == nil || libs == nil {
		return nil
	}
	return []jobs.HandlerSpec{
		{Type: jobMatch, LocalOnly: true, Timeout: 6 * time.Hour,
			Handler: func(ctx context.Context, l jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
				var in matchPayload
				if err := json.Unmarshal(l.Payload, &in); err != nil {
					return nil, jobs.Permanent("bad_payload", err)
				}
				lid, err := id.Decode(id.Library, in.LibraryID)
				if err != nil {
					return nil, jobs.Permanent("bad_payload", err)
				}
				p := m.provider("provider:tmdb")
				if p == nil || !m.sourceEnabled(ctx) {
					return nil, jobs.Permanent("module_disabled", errors.New("the TMDB module is disabled or not working"))
				}
				c, err := m.matcher.MatchLibrary(ctx, p, lid, nil)
				if errors.Is(err, metadata.ErrUnauthorized) {
					return nil, jobs.Permanent("unauthorized", err)
				}
				if err != nil {
					return nil, err // provider unavailable: retried with backoff
				}
				libs.CatalogChanged(lid)
				m.syncVideos(ctx, lid)
				return json.Marshal(c)
			}},
		{Type: jobMatchAll, LocalOnly: true, Timeout: 5 * time.Minute,
			Handler: func(ctx context.Context, _ jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
				if m.provider("provider:tmdb") == nil {
					return json.Marshal(map[string]int{"libraries": 0})
				}
				all, err := libs.All(ctx)
				if err != nil {
					return nil, err
				}
				n := 0
				for _, l := range all {
					if l.Kind == library.Movies || l.Kind == library.Series {
						if err := enqueueMatch(ctx, q, l); err != nil {
							return nil, err
						}
						n++
					}
				}
				if err := m.matcher.PurgeUnused(ctx); err != nil {
					return nil, err
				}
				if gone := m.cache.ForgetOld(); gone > 0 {
					m.log.InfoContext(ctx, "metadata: images kept for six months removed", slog.Int("images", gone))
				}
				return json.Marshal(map[string]int{"libraries": n})
			}},
	}
}

// musicBrainzEvery: often enough to see new albums, and to get past the hours
// when the service is too busy. A pass only asks what is due.
const musicBrainzEvery = time.Hour

// runMusicBrainz completes the albums of the shared libraries. Private ones are
// not among them: libs.All does not list them.
func (m *metadataParts) runMusicBrainz(ctx context.Context, libs *library.Service, cat *catalog.Service, log *slog.Logger) {
	if libs == nil {
		return
	}
	t := time.NewTicker(musicBrainzEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.brainzWake:
		}
		// The MusicBrainz built in when it is on, else a module in its role.
		src := m.brainz.Source()
		if src == nil {
			src = m.graph.albums()
		}
		if src == nil {
			continue
		}
		all, err := libs.All(ctx)
		if err != nil {
			log.WarnContext(ctx, "musicbrainz: libraries", slog.Any("error", err))
			continue
		}
		for _, l := range all {
			if l.Kind != library.Music {
				continue
			}
			n, err := cat.EnrichMusic(ctx, src, l.ID)
			if n > 0 {
				libs.CatalogChanged(l.ID)
			}
			if err != nil && ctx.Err() == nil {
				log.InfoContext(ctx, "musicbrainz: pass stopped, the rest waits", slog.Any("error", err))
				break
			}
		}
	}
}

// syncVideos asks for the trailers of a library. A failure costs no more than
// their absence until the next run, so it does not fail the match.
func (m *metadataParts) syncVideos(ctx context.Context, libraryID id.ID) {
	var c metadata.VideoProvider
	if t := m.tmdb.Provider(); t != nil && m.tmdb.VideosAllowed() {
		c = t
	} else if p, videos := m.graph.get(); t == nil && p != nil && videos {
		c, _ = p.(metadata.VideoProvider)
	}
	if c == nil {
		return
	}
	if _, err := m.matcher.SyncVideos(ctx, c, m.videos, libraryID); err != nil && ctx.Err() == nil {
		m.log.WarnContext(ctx, "trailers: provider failed", slog.Any("error", err))
	}
}

// runPlaybackReaper ends playback sessions left without heartbeat.
func runPlaybackReaper(ctx context.Context, play *playback.Service, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for minute := 0; ; minute++ {
		if minute%60 == 0 {
			if n, err := play.PurgeHistory(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "playback: purging the history", slog.Any("error", err))
			} else if n > 0 {
				log.InfoContext(ctx, "playback: history past its retention removed", slog.Int64("sessions", n))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := play.ExpireIdle(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "playback: expiring idle sessions", slog.Any("error", err))
			}
		}
	}
}

// sweepSubtitles forgets, each day, the subtitles saved for files the libraries
// no longer hold: gone from the base, or deleted for a month, which leaves a disk
// unplugged for a while the time to come back.
func sweepSubtitles(ctx context.Context, store *subtitles.Store, cat *catsqlstore.Store, log *slog.Logger) {
	const grace = 30 * 24 * time.Hour
	t := time.NewTimer(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		n, err := store.Sweep(ctx, func(ctx context.Context, files []id.ID) ([]id.ID, error) {
			return cat.GoneFiles(ctx, files, time.Now().Add(-grace))
		})
		if err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "subtitles: files gone", slog.Any("error", err))
		} else if n > 0 {
			log.InfoContext(ctx, "subtitles: saved subtitles of files gone removed", slog.Int("files", n))
		}
		t.Reset(24 * time.Hour)
	}
}

// jobPrivacy tells the jobs on an account's private space: those whose subject names its library (a
// scan, an analysis, a match), and the downloads into it. They are that account's alone, administrators
// included (ADR 0018, audit V1 2.2).
func jobPrivacy(libs *library.Service, dl *downloads.Service) func(ctx context.Context, j jobs.Job) (*id.ID, error) {
	return func(ctx context.Context, j jobs.Job) (*id.ID, error) {
		if j.Subject == nil {
			return nil, nil
		}
		if j.Subject.LibraryID != "" {
			lib, err := id.Decode(id.Library, j.Subject.LibraryID)
			if err != nil {
				return nil, nil
			}
			owner, err := libs.OwnerOf(ctx, lib)
			if errors.Is(err, library.ErrNotFound) {
				return nil, nil
			}
			return owner, err
		}
		if j.Subject.Kind == "download" && dl != nil {
			d, err := id.Decode(id.Download, j.Subject.ID)
			if err != nil {
				return nil, nil
			}
			return dl.PrivateOwner(ctx, d)
		}
		return nil, nil
	}
}
