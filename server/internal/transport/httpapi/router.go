// Package httpapi is the HTTP transport: routing, middleware and handlers
// for the versioned REST API (/api/v1) and the health probes.
//
// Handlers translate HTTP to calls on domain services; they hold no
// business rules. Every error leaves through apierror so clients always
// receive a problem+json body with a stable code.
package httpapi

import (
	"protoflix/server/internal/accountexport"
	"protoflix/server/internal/advice"
	"protoflix/server/internal/installkey"

	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"protoflix/server/internal/backup"
	"protoflix/server/internal/blueprint/studio"
	"protoflix/server/internal/books"
	"protoflix/server/internal/books/translate"
	"protoflix/server/internal/catalog"
	"protoflix/server/internal/diagnostic"
	"protoflix/server/internal/discovery"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/events"
	"protoflix/server/internal/federation"
	"protoflix/server/internal/guardian"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/livetv"
	"protoflix/server/internal/migration"
	"protoflix/server/internal/modules"
	modstore "protoflix/server/internal/modules/store"
	"protoflix/server/internal/musicplayer"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/notify/outside"
	"protoflix/server/internal/offline"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/privatespace"
	"protoflix/server/internal/quality"
	"protoflix/server/internal/remote"
	"protoflix/server/internal/requests"
	"protoflix/server/internal/screensaver"
	"protoflix/server/internal/subtitles"
	"protoflix/server/internal/subtitles/ai"
	"protoflix/server/internal/surfaces"
	"protoflix/server/internal/system"
	"protoflix/server/internal/together"
	"protoflix/server/internal/updates"
	"protoflix/server/internal/welcome"
	"protoflix/server/internal/workerapi"
)

// Check is a readiness check. Name is public; the error is logged, not returned.
type Check struct {
	Name string
	Func func(ctx context.Context) error
}

// Options configures the handler.
type Options struct {
	Logger *slog.Logger
	// ServerKey is the installation key (notify.LoadOrCreateInstallKey): /server/info gives its
	// public half and signs a client's nonce with it, so that phones and TVs pin this server
	// (audit V1, 6.6). Nil: neither.
	ServerKey ed25519.PrivateKey
	// KeyHistory: the acts of succession of ServerKey, oldest first (ADR 0066).
	KeyHistory     []installkey.Act
	Build          buildinfo.Info
	Roles          []string
	ReadyChecks    []Check
	TrustedProxies []netip.Prefix
	// CheckTimeout bounds each readiness check. Defaults to 2s.
	CheckTimeout time.Duration
	// TracerProvider and MeterProvider default to the OpenTelemetry globals
	// (no-ops until telemetry.Setup runs).
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider

	// Identity enables accounts and sessions. Nil: identity routes are absent
	// (health-only handler, used by tests of the bare transport).
	Identity *identity.Service
	// LocalNetworks classify clients as local or remote (rights, quick code).
	LocalNetworks []netip.Prefix
	// NotLocal are addresses counted as remote even inside LocalNetworks: a
	// container's gateway, through which visitors may all arrive (audit V1, 10.3).
	NotLocal []netip.Addr
	// PlainPasswordFromOutside accepts a password from outside the home over
	// plain HTTP; refused otherwise (audit V1, 10.3).
	PlainPasswordFromOutside bool
	// AccountExport gives an account a copy of its data (audit V1, 7.6).
	AccountExport *accountexport.Service
	// AllowedOrigins are extra browser origins accepted for cookie requests.
	AllowedOrigins []string
	// Jobs and Events enable /api/v1/jobs and /api/v1/events (need Identity).
	Jobs   *jobs.Queue
	Events *events.Bus
	// Closing is closed when the server stops: the event streams end, which a shutdown waits for.
	Closing <-chan struct{}
	// LiveTV enables /api/v1/tv (ADR 0021; needs Identity).
	LiveTV *livetv.Service
	// Libraries enables /api/v1/libraries (needs Identity).
	Libraries *library.Service
	// Catalog enables /api/v1/items (needs Identity).
	Catalog *catalog.Service
	// Private enables « Ma bibliothèque » (ADR 0018).
	Private *privatespace.Service
	// Books enables /api/v1/books (ADR 0073).
	Books *books.Service
	// BookTranslations enables /api/v1/books/{id}/translations (ADR 0076).
	BookTranslations *translate.Service
	// Artwork is the image cache served by /api/v1/artwork.
	Artwork *catalog.ArtworkCache
	// Updates enables /api/v1/admin/updates (ADR 0027).
	Updates *updates.Service
	// Workers enables /api/v1/admin/workers, the remote workers (ADR 0020);
	// WorkerPin is the installation key's hash their tokens carry, and
	// InternalAPI says whether their API listens.
	Workers     workerapi.Store
	WorkerPin   []byte
	InternalAPI bool
	// Modules enables /api/v1/modules and /api/v1/admin/modules.
	Modules *modules.Service
	// MetadataSources are the functions of the server set under
	// /api/v1/admin/metadata-sources (needs Modules).
	MetadataSources []string
	// Surfaces enables /api/v1/surfaces and /api/v1/admin/surfaces (ADR 0030).
	Surfaces *surfaces.Registry
	// ModuleStore enables /api/v1/admin/module-store (ADR 0024).
	ModuleStore *modstore.Store
	// Studio enables /api/v1/admin/blueprints, the editor of described modules
	// (ADR 0038; needs Modules).
	Studio *studio.Studio
	// Playback enables /api/v1/playback and /api/v1/media (Direct Play).
	Playback *playback.Service
	// Downloads enables /api/v1/downloads (ADR 0017).
	Downloads *downloads.Service
	// Subtitles enables /api/v1/items/{id}/subtitles (ADR 0024, lot 8).
	Subtitles *subtitles.Service
	// Translations enables /api/v1/items/{id}/subtitles/translations and its settings
	// (ADR 0069). It needs Modules.
	Translations *ai.Service
	// Migration enables /api/v1/admin/migration (ADR 0031).
	Migration *migration.Service
	// System enables /api/v1/admin/server.
	System *system.Service
	// RecentErrors enables /api/v1/admin/errors: the latest warnings and
	// errors of the logs, grouped, for the admin.
	RecentErrors *logging.Recent
	// LogLevel enables /api/v1/admin/logging: the journal's level, changed
	// for a while (needs RecentErrors).
	LogLevel *logging.Level
	// Diagnostic enables /api/v1/admin/diagnostic: the bundle the admin
	// copies or downloads to describe a problem (ADR 0053).
	Diagnostic *diagnostic.Service
	// ErrorReports enables /api/v1/admin/error-reports and the report of a
	// recent error (ADR 0053; needs RecentErrors).
	ErrorReports *errorreport.Service
	// Guardian enables /api/v1/admin/guardian (ADR 0032); GuardianVerify
	// queues a checksum pass now.
	Guardian *guardian.Service
	// Quality enables /api/v1/admin/quality (ADR 0072).
	Quality *quality.Service
	// Backup enables /api/v1/admin/backup (ADR 0070).
	Backup *backup.Service
	// Welcome enables the welcome of friends and family (ADR 0040).
	Welcome *welcome.Service
	// Advice enables titles advised between accounts.
	Advice *advice.Service
	// Requests enables the titles asked to the administrators (ADR 0071).
	Requests *requests.Service
	// Together enables synced playback (ADR 0064).
	Together       *together.Service
	GuardianVerify func(ctx context.Context) (string, error)
	// Notify enables /api/v1/me/notifications (ADR 0034).
	Notify *notify.Service
	// NotifyOutside enables /api/v1/admin/notification-destinations (ADR 0034).
	NotifyOutside *outside.Service
	// Offline enables /api/v1/me/offline (mobile plan, step 7).
	Offline *offline.Service
	// Screensaver enables /api/v1/screensaver/scene (ADR 0043).
	Screensaver *screensaver.Service
	// Remote enables /api/v1/remote, a phone driving a TV (ADR 0044; needs Events).
	Remote *remote.Service
	// MusicPlayer enables the music queue, its settings, radio and feedback
	// (ADR 0057; with the music of Catalog).
	MusicPlayer *musicplayer.Service
	// Federation enables /api/v1/federation, links between servers (ADR 0050).
	Federation *federation.Service
	// WebDir, when set, serves the built web interface from this folder.
	WebDir string
	// ClientsDir holds the native clients the package carries (android-tv.apk
	// and its build metadata); empty: none to hand out.
	ClientsDir string
	// TakenClientsDir holds the newer builds taken from the project's channel
	// (ADR 0063); empty: none.
	TakenClientsDir string
}

// NewHandler returns the root handler with all middleware applied.
func NewHandler(o Options) http.Handler {
	if o.CheckTimeout <= 0 {
		o.CheckTimeout = 2 * time.Second
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", handleLive)
	mux.HandleFunc("GET /readyz", o.handleReady)
	mux.HandleFunc("GET /api/v1/server/info", o.handleInfo)

	var auth *authAPI
	if o.Identity != nil {
		auth = &authAPI{svc: o.Identity, log: o.Logger, proxies: o.TrustedProxies, localNets: o.LocalNetworks, notLocal: o.NotLocal, plainFromOutside: o.PlainPasswordFromOutside,
			allowedOrigins: map[string]bool{}, casts: o.Remote}
		for _, origin := range o.AllowedOrigins {
			auth.allowedOrigins[origin] = true
		}
		auth.register(mux)
		if o.Jobs != nil {
			(&jobsAPI{authAPI: auth, q: o.Jobs}).register(mux)
		}
		if o.Events != nil {
			(&eventsAPI{authAPI: auth, bus: o.Events, closing: o.Closing}).register(mux)
		}
		if o.LiveTV != nil {
			auth.registerLiveTV(mux, o.LiveTV)
		}
		if o.Catalog != nil {
			(&catalogAPI{authAPI: auth, svc: o.Catalog, cache: o.Artwork}).register(mux)
			if o.Catalog.MusicEnabled() {
				(&catalogAPI{authAPI: auth, svc: o.Catalog, cache: o.Artwork}).registerMusic(mux)
			}
		}
		if o.Private != nil {
			(&privateAPI{authAPI: auth, svc: o.Private}).register(mux)
			auth.privateUsage = o.Private.Usage
		}
		if o.Books != nil {
			(&booksAPI{authAPI: auth, svc: o.Books}).register(mux)
		}
		if o.Playback != nil {
			(&playbackAPI{authAPI: auth, svc: o.Playback}).register(mux)
		}
		if o.Updates != nil {
			(&updatesAPI{authAPI: auth, svc: o.Updates, mods: o.Modules}).register(mux)
		}
		if o.Workers != nil {
			(&workersAPI{authAPI: auth, store: o.Workers, pin: o.WorkerPin, open: o.InternalAPI}).register(mux)
		}
		if o.Modules != nil {
			mods := &modulesAPI{authAPI: auth, svc: o.Modules}
			mods.register(mux)
			if len(o.MetadataSources) > 0 {
				(&metadataSourcesAPI{modulesAPI: mods, ids: o.MetadataSources}).register(mux)
			}
			if o.ModuleStore != nil {
				(&moduleStoreAPI{modulesAPI: mods, store: o.ModuleStore}).register(mux)
			}
			if o.Studio != nil {
				(&blueprintAPI{modulesAPI: mods, studio: o.Studio, store: o.ModuleStore}).register(mux)
			}
		}
		if o.Surfaces != nil {
			(&surfacesAPI{authAPI: auth, reg: o.Surfaces}).register(mux)
		}
		if o.Libraries != nil {
			(&libraryAPI{authAPI: auth, svc: o.Libraries}).register(mux)
		}
		if o.Downloads != nil {
			(&downloadsAPI{authAPI: auth, svc: o.Downloads}).register(mux)
			if o.Catalog != nil && o.Catalog.MusicEnabled() {
				(&ytmusicAPI{authAPI: auth, dl: o.Downloads, music: o.Catalog, play: o.Playback}).register(mux)
			}
		}
		if o.Translations != nil && o.Modules != nil {
			(&translationsAPI{authAPI: auth, svc: o.Translations, mods: o.Modules}).register(mux)
		}
		if o.Books != nil && o.BookTranslations != nil {
			(&bookTranslationsAPI{authAPI: auth, svc: o.BookTranslations}).register(mux)
		}
		if o.Subtitles != nil {
			(&subtitlesAPI{authAPI: auth, svc: o.Subtitles}).register(mux)
		}
		if o.Migration != nil {
			(&migrationAPI{authAPI: auth, svc: o.Migration}).register(mux)
		}
		if o.System != nil {
			(&serverAPI{authAPI: auth, svc: o.System}).register(mux)
		}
		// The apps' own errors, kept with the server's (ADR 0053 § 5).
		(&clientErrorsAPI{authAPI: auth}).register(mux)
		if o.AccountExport != nil {
			(&exportAPI{authAPI: auth, svc: o.AccountExport}).register(mux)
		}
		if o.Diagnostic != nil {
			(&diagnosticAPI{authAPI: auth, svc: o.Diagnostic}).register(mux)
		}
		if o.RecentErrors != nil {
			(&errorsAPI{authAPI: auth, recent: o.RecentErrors, level: o.LogLevel}).register(mux)
			if o.ErrorReports != nil {
				(&reportsAPI{authAPI: auth, recent: o.RecentErrors, reports: o.ErrorReports}).register(mux)
			}
		}
		if o.Together != nil {
			(&togetherAPI{authAPI: auth, svc: o.Together}).register(mux)
		}
		if o.Welcome != nil {
			auth.welcome = o.Welcome
			(&welcomeAPI{authAPI: auth, svc: o.Welcome}).register(mux)
		}
		if o.Guardian != nil {
			(&guardianAPI{authAPI: auth, svc: o.Guardian, verify: o.GuardianVerify}).register(mux)
		}
		if o.Quality != nil {
			(&qualityAPI{guardianAPI{authAPI: auth}, o.Quality}).register(mux)
		}
		if o.Backup != nil {
			(&backupAPI{guardianAPI{authAPI: auth}, o.Backup}).register(mux)
		}
		if o.Notify != nil {
			(&notifyAPI{authAPI: auth, svc: o.Notify}).register(mux)
		}
		if o.Advice != nil {
			(&adviceAPI{authAPI: auth, svc: o.Advice}).register(mux)
		}
		if o.Requests != nil {
			(&requestsAPI{authAPI: auth, svc: o.Requests, cache: o.Artwork}).register(mux)
		}
		if o.NotifyOutside != nil {
			(&notifyOutsideAPI{authAPI: auth, svc: o.NotifyOutside}).register(mux)
		}
		if o.Offline != nil {
			(&offlineAPI{authAPI: auth, svc: o.Offline}).register(mux)
		}
		if o.MusicPlayer != nil {
			(&musicPlayerAPI{authAPI: auth, svc: o.MusicPlayer}).register(mux)
		}
		if o.Remote != nil {
			(&remoteAPI{authAPI: auth, svc: o.Remote}).register(mux)
		}
		if o.Screensaver != nil {
			(&screensaverAPI{authAPI: auth, svc: o.Screensaver}).register(mux)
		}
		if o.Federation != nil {
			(&federationAPI{authAPI: auth, svc: o.Federation, mods: o.Modules}).register(mux)
		}
		if o.ClientsDir != "" {
			(&clientsAPI{authAPI: auth, dir: o.ClientsDir, taken: o.TakenClientsDir}).register(mux)
		}
	}

	if o.TracerProvider == nil {
		o.TracerProvider = otel.GetTracerProvider()
	}
	if o.MeterProvider == nil {
		o.MeterProvider = otel.GetMeterProvider()
	}
	obs, err := newHTTPObs(o.TracerProvider, o.MeterProvider)
	if err != nil {
		// Instrument creation only fails on invalid names or options,
		// which are constants here: a programming error.
		panic(fmt.Sprintf("httpapi: instruments: %v", err))
	}

	var h http.Handler = structuredFallback(mux)
	if o.WebDir != "" {
		h = withWeb(o.WebDir, h)
	}
	h = withCompression(h) // the web and the listings only (compress.go, audit V1 13.4)
	h = withBaseHeaders(o.TrustedProxies, h)
	if auth != nil {
		h = auth.withCSRF(mux, h)
	}
	h = withRecover(o.Logger, h)
	h = withObservability(o.Logger, obs, o.TrustedProxies, h)
	h = withCorrelationID(h)
	return h
}

// apiCSP closes every API answer to what a page could do with it: nothing loads from it, nothing frames
// it. Routes serving a file (images, subtitles, a module's picture) set their own, as strict.
const apiCSP = "default-src 'none'; frame-ancestors 'none'"

// hstsMaxAge: half a year. Only sent over HTTPS (direct, or said by a declared proxy), for the host
// alone: a server reached by its address on the home network gets none, browsers ignore it there.
const hstsMaxAge = "max-age=15552000"

// withBaseHeaders gives every answer the defences that cost nothing (audit V1, 2.6): no type
// guessing, no address of the page sent elsewhere, the API never framed nor run as a page, and
// HTTPS remembered once used. Handlers that need others set their own over these.
func withBaseHeaders(proxies []netip.Prefix, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if p := path.Clean("/" + r.URL.Path); strings.HasPrefix(p, "/api/") || p == "/livez" || p == "/readyz" {
			h.Set("Content-Security-Policy", apiCSP)
		}
		if r.TLS != nil || (peerTrusted(r, proxies) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
			h.Set("Strict-Transport-Security", hstsMaxAge)
		}
		next.ServeHTTP(w, r)
	})
}

// structuredFallback replaces the mux's plain-text 404/405 with problem+json.
// ServeMux.Handler returns an empty pattern when no route applies; its
// handler is run against a recorder only to learn which status (and Allow
// header) the mux chose.
func structuredFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		rec := &probeWriter{header: http.Header{}, Code: http.StatusOK}
		h.ServeHTTP(rec, r)
		id := CorrelationID(r.Context())
		switch rec.Code {
		case http.StatusMethodNotAllowed:
			if allow := rec.header.Get("Allow"); allow != "" {
				w.Header().Set("Allow", allow)
			}
			apierror.Write(w, id, apierror.New(http.StatusMethodNotAllowed, apierror.CodeMethodNotAllowed, "Method not allowed"))
		case http.StatusNotFound:
			apierror.Write(w, id, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "Resource not found"))
		default:
			// Redirects (e.g. path cleaning) are passed through as-is.
			mux.ServeHTTP(w, r)
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func handleLive(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "alive"})
}

type checkResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (o Options) handleReady(w http.ResponseWriter, r *http.Request) {
	results := make([]checkResult, 0, len(o.ReadyChecks))
	ready := true
	for _, c := range o.ReadyChecks {
		ctx, cancel := context.WithTimeout(r.Context(), o.CheckTimeout)
		err := c.Func(ctx)
		cancel()
		status := "ok"
		if err != nil {
			ready = false
			status = "failing"
			o.Logger.WarnContext(r.Context(), "readiness check failed",
				slog.String("check", c.Name), slog.Any("error", err))
		}
		results = append(results, checkResult{Name: c.Name, Status: status})
	}
	if !ready {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "checks": results})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "checks": results})
}

type serverInfo struct {
	Name       string   `json:"name"`
	APIVersion string   `json:"api_version"`
	Version    string   `json:"version"`
	Commit     string   `json:"commit,omitempty"`
	Roles      []string `json:"roles"`
	// SetupRequired is true while no account exists (first run).
	SetupRequired *bool `json:"setup_required,omitempty"`
	// DefaultLocale is the server's language, known before any login.
	DefaultLocale string `json:"default_locale,omitempty"`
	// Key is the installation's public key ("ed25519:" and base64), Fingerprint its short
	// form, as announced over mDNS. Proof signs the "nonce" of the request (base64url,
	// 16 to 64 bytes) after discovery.ProofPrefix: only the holder of the key can make it.
	// A client pins Key at its first connection, then checks Proof before sending a
	// password or a session token to that address again (audit V1, 6.6).
	Key         string `json:"key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Proof       string `json:"proof,omitempty"`
	// KeyHistory: how the key came to be the one above, oldest first (ADR 0066). A client
	// that pinned an older key follows it and pins Key instead.
	KeyHistory []installkey.Act `json:"key_history,omitempty"`
}

func (o Options) handleInfo(w http.ResponseWriter, r *http.Request) {
	info := serverInfo{
		Name:       identity.DefaultServerName,
		APIVersion: "v1",
		Version:    o.Build.Version,
		Commit:     o.Build.Commit,
		Roles:      o.Roles,
	}
	if o.Identity != nil {
		if need, err := o.Identity.SetupRequired(r.Context()); err == nil {
			info.SetupRequired = &need
		}
		if l, err := o.Identity.DefaultLocale(r.Context()); err == nil {
			info.DefaultLocale = l
		}
		info.Name = shownServerName(r.Context(), o.Identity)
	}
	if o.ServerKey != nil {
		pub := o.ServerKey.Public().(ed25519.PublicKey)
		info.Key = "ed25519:" + base64.StdEncoding.EncodeToString(pub)
		info.Fingerprint = discovery.Fingerprint(pub)
		info.KeyHistory = installkey.Last(o.KeyHistory, installkey.MaxServed)
		if raw := r.URL.Query().Get("nonce"); raw != "" {
			nonce, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
			if err != nil || len(nonce) < 16 || len(nonce) > 64 {
				writeProblem(w, r, apierror.New(http.StatusBadRequest, "invalid_nonce", "nonce: 16 to 64 bytes in base64url"))
				return
			}
			info.Proof = base64.RawURLEncoding.EncodeToString(discovery.Proof(o.ServerKey, nonce))
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, info)
}

// probeWriter records what the mux's fallback handler would answer.
type probeWriter struct {
	header http.Header
	Code   int
	wrote  bool
}

func (p *probeWriter) Header() http.Header { return p.header }
func (p *probeWriter) Write(b []byte) (int, error) {
	p.wrote = true
	return len(b), nil
}
func (p *probeWriter) WriteHeader(code int) {
	if !p.wrote {
		p.Code, p.wrote = code, true
	}
}

func marshalJSON(v any) ([]byte, error) { return json.Marshal(v) }
