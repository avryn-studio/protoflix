// Package config loads and validates the server configuration.
//
// Configuration comes from environment variables prefixed with PROTOFLIX_.
// Loading is strict: unknown roles, malformed addresses or invalid proxy
// ranges stop the process with an explicit error instead of being ignored.
// The database is an embedded SQLite file inside DataDir (ADR 0019); it has
// no connection string and no password. Use Redacted for display, so future
// secrets stay masked.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/platform/dns"
)

// Prefix is the prefix shared by every environment variable.
const Prefix = "PROTOFLIX_"

// Role is an execution role of the binary.
type Role string

// Known roles. They can run in one process or be split across several.
const (
	RoleAPI     Role = "api"
	RoleWorker  Role = "worker"
	RoleScanner Role = "scanner"
)

// AllRoles lists every role, in start order.
var AllRoles = []Role{RoleAPI, RoleWorker, RoleScanner}

// Defaults.
const (
	DefaultHTTPAddr        = "127.0.0.1:8096"
	DefaultDataDir         = "data"
	DefaultShutdownTimeout = 15 * time.Second
)

// Config is the validated configuration.
type Config struct {
	HTTPAddr string
	DataDir  string
	// DNS: the servers asked instead of the machine's, for this program only.
	DNS []netip.AddrPort
	// CacheDir holds regenerable files (artwork cache). Default
	// DataDir/cache; may live on another disk.
	CacheDir string
	// TranscodeDir holds temporary segments, emptied at startup. Default
	// CacheDir/transcode: a fast disk with room is best.
	TranscodeDir string
	// PrivateDir holds the accounts' private spaces (ADR 0018).
	PrivateDir string
	// SetupToken fixes the first-run code, for automated installs. Empty: a
	// new code at each start, shown in the logs while no account exists.
	SetupToken string
	LogLevel   slog.Level
	// LogFormat: json (default, for the journal) or text (development).
	LogFormat string
	// LogDir holds the log files besides the journal (ADR 0053): DataDir/logs
	// by default, empty when PROTOFLIX_LOG_DIR=off.
	LogDir string
	// LogMaxMiB: what the log files may take in all; LogKeepDays: how long
	// an older file stays.
	LogMaxMiB, LogKeepDays int
	Roles                  []Role
	TrustedProxies         []netip.Prefix
	ShutdownTimeout        time.Duration
	// AutoMigrate applies pending migrations at startup (after a backup)
	// instead of refusing to start. Default false; the Docker image sets it.
	AutoMigrate bool
	// PlainPasswordFromOutside lets a password come from outside the home
	// over plain HTTP (audit V1, 10.3). Off: refused, the owner's choice of
	// 2026-12-10; the administrator turns it on for a server not yet behind HTTPS.
	PlainPasswordFromOutside bool
	// FederationLoopback lets a linked server be on this very machine (two
	// servers side by side, for a trial). Default false (ADR 0050).
	FederationLoopback bool
	// FederationNoConvertHere: never offer to convert a linked server's file
	// on this server, reading it from there (ADR 0050);
	// PROTOFLIX_FEDERATION_CONVERT_HERE=false. That server converts it or refuses.
	FederationNoConvertHere bool
	// FederationTLSAddr opens this server's own HTTPS for linked servers
	// (host:port), its certificate made of the installation key and pinned
	// by the other server: a direct link without a domain or a proxy. Off
	// by default (links v2).
	FederationTLSAddr string
	// FederationTLSPublic: the name or address, and port, at which that
	// HTTPS is reached from the Internet (a port open in the box). Optional:
	// the global IPv6 addresses of the machine are given anyway.
	FederationTLSPublic string
	// AdminAddr enables the admin listener (/metrics, /debug/pprof) when
	// set. Empty by default. Never expose it through the public proxy.
	AdminAddr string
	// InternalAddr opens the internal API for remote workers (host:port, ADR
	// 0020), in TLS with the installation key. Empty by default: no worker.
	// Never behind the public proxy.
	InternalAddr string
	// RemoteJobs are the jobs this server leaves to its remote workers
	// (offline.convert, media.analyze, media.previews, media.markers,
	// music.loudness): its own worker role skips them.
	// Empty by default: it does everything itself as well.
	RemoteJobs []string
	// OTLPEndpoint enables trace export (OTLP/HTTP) when set. Empty by
	// default: no telemetry leaves the machine without consent.
	OTLPEndpoint string
	// ErrorReportsURL is where the admin's error reports may be sent: the
	// project's reception by default, sent to only once the admin switched
	// sending on in the server's settings; "off" (empty) removes the choice
	// (ADR 0053): https only. Nothing is ever sent without the admin's yes.
	ErrorReportsURL string
	// LocalNetworks classify client addresses as home (local) or remote:
	// remote access rights and quick codes depend on it.
	LocalNetworks []netip.Prefix
	// LocalNetworksSet: PROTOFLIX_LOCAL_NETWORKS was given. In a container, the
	// gateway is then counted as the administrator says (audit V1, 10.3).
	LocalNetworksSet bool
	// AllowedOrigins are extra browser origins allowed to call the API with
	// cookies (e.g. http://localhost:5173 for the web dev server). The
	// server's own origin is always allowed.
	AllowedOrigins []string
	// WebDir is the folder of the built web interface, served by the server
	// itself; empty: API only.
	WebDir string
	// ClientsDir holds the native clients handed out to devices (the Android
	// TV app). Defaults to "clients" next to WebDir, where the package puts it.
	ClientsDir string
	// PrivateMaxBytes caps all private spaces together, 0 for none.
	PrivateMaxBytes int64
	// MediaService is the socket of the media service, which starts the
	// engines under its own account (ADR 0028); "" for none.
	MediaService string
	// IsolateMedia confines FFmpeg and ffprobe (ADR 0028).
	IsolateMedia bool
	// SelfUpdate: the units that install updates are here (ADR 0027). Set by the
	// service's unit, not meant to be set by hand.
	SelfUpdate bool
	// UpdateCheckOnly (PROTOFLIX_SELF_UPDATE=check): no unit installs updates
	// here, but the server looks and announces them; its administrator installs.
	UpdateCheckOnly bool
	// Container: the server runs in ProtoFlix's image, through its launcher;
	// with SelfUpdate, the updater container installs the updates (ADR 0027).
	Container bool
	// FFmpegPath is the absolute path of the ffmpeg binary (live TV). By
	// default ProtoFlix's own (ownFFmpeg) when installed, else the ffmpeg
	// found on PATH; empty means live TV is unavailable
	// (the server still starts).
	FFmpegPath string
	// DiscoveryOff stops announcing the server on the local network (PROTOFLIX_DISCOVERY=off).
	DiscoveryOff bool
	// FFprobePath is the absolute path of the ffprobe binary (media
	// analysis). By default the ffprobe next to FFmpegPath, else the one on
	// PATH; empty means files are indexed but not analysed.
	FFprobePath string
	// PlaybackExperimental lets playback rules not yet measured by the
	// compatibility bench decide (compatibility-matrix.md). On by default
	// while the bench does not exist: otherwise nothing would play.
	PlaybackExperimental bool
	// TranscodeHybrid: once the card (Nvidia, VAAPI, QSV) holds all the
	// conversions it can, further ones are decoded on the processor and
	// encoded by the card (PROTOFLIX_TRANSCODE_HYBRID, off by default). The
	// administrator's choice, once made in the management pages, replaces it.
	TranscodeHybrid bool
	// ReadAheadMiB bounds what is read ahead of every playback on slow disks
	// together (ADR 0029, PROTOFLIX_READAHEAD_MIB, 256 by default); 0 turns
	// reading ahead off.
	ReadAheadMiB int
	// ModulesDevDir loads external modules from a folder, without any signature
	// (ADR 0024): for developing a module, and marked as such in the
	// administration. Empty by default, and not settable from the interface.
	ModulesDevDir string
	// GuardianRateMiB caps how fast the library guardian reads files to
	// compute their checksums, in MiB/s (ADR 0032); 0 stops the checksums.
	GuardianRateMiB int
	// GuardianVerifyDays: each file is read again after this many days.
	GuardianVerifyDays int
	// SmartDir holds the smartctl --json reports dropped by the optional
	// root timer of deploy/smart; the server never runs smartctl.
	SmartDir string
	// PushRelay is the push relay's address (ADR 0034), https://push.example;
	// empty: no push, the apps check the server now and then.
	PushRelay string
}

// DefaultLocalNetworks: loopback, RFC 1918, link-local, IPv6 ULA and
// link-local. CGNAT (100.64.0.0/10) is deliberately excluded: it is not a
// home network.
var DefaultLocalNetworks = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// DefaultErrorReportsURL is the ProtoFlix project's reception of error
// reports (ADR 0053), used only once the admin switches sending on.
const DefaultErrorReportsURL = "https://protoflix.club/api/error-reports"

// DatabaseFile is the name of the SQLite database inside DataDir.
const DatabaseFile = "protoflix.db"

// DatabasePath returns the path of the SQLite database. It must live on a
// local disk: SQLite locking is unreliable on network filesystems.
func (c Config) DatabasePath() string { return filepath.Join(c.DataDir, DatabaseFile) }

// BackupDir is where automatic and manual backups are written by default.
func (c Config) BackupDir() string { return filepath.Join(c.DataDir, "backups") }

// HasRole reports whether r is enabled.
func (c Config) HasRole(r Role) bool { return slices.Contains(c.Roles, r) }

// Lookup returns the value of an environment variable and whether it is set.
// os.LookupEnv satisfies it; tests pass a map-backed function.
type Lookup func(key string) (string, bool)

// Load reads the configuration through lookup and validates it.
// All problems are reported at once, joined.
func Load(lookup Lookup) (Config, error) {
	get := func(name string) (string, bool) {
		v, ok := lookup(Prefix + name)
		return strings.TrimSpace(v), ok && strings.TrimSpace(v) != ""
	}

	cfg := Config{
		HTTPAddr:        DefaultHTTPAddr,
		DataDir:         DefaultDataDir,
		LogLevel:        slog.LevelInfo,
		ErrorReportsURL: DefaultErrorReportsURL,
		Roles:           slices.Clone(AllRoles),
		ShutdownTimeout: DefaultShutdownTimeout,
		LocalNetworks:   slices.Clone(DefaultLocalNetworks),
	}
	var errs []error

	if v, ok := get("HTTP_ADDR"); ok {
		if _, port, err := net.SplitHostPort(v); err != nil || port == "" {
			errs = append(errs, fmt.Errorf("%sHTTP_ADDR %q: expected host:port", Prefix, v))
		} else {
			cfg.HTTPAddr = v
		}
	}

	if v, ok := get("DNS"); ok {
		servers, err := dns.Parse(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sDNS: %w", Prefix, err))
		}
		cfg.DNS = servers
	}
	if v, ok := get("DATA_DIR"); ok {
		cfg.DataDir = v
	}
	cfg.DataDir = filepath.Clean(cfg.DataDir)
	cfg.CacheDir = filepath.Join(cfg.DataDir, "cache")
	if v, ok := get("CACHE_DIR"); ok {
		cfg.CacheDir = filepath.Clean(v)
	}
	cfg.TranscodeDir = filepath.Join(cfg.CacheDir, "transcode")
	if v, ok := get("TRANSCODE_DIR"); ok {
		cfg.TranscodeDir = filepath.Clean(v)
		// Its content is temporary: it must not hold the database or the key.
		if holds(cfg.TranscodeDir, cfg.DataDir) || holds(cfg.TranscodeDir, cfg.CacheDir) {
			errs = append(errs, fmt.Errorf("%sTRANSCODE_DIR %q: must not be or contain the data or cache folder", Prefix, v))
		}
	}

	cfg.PrivateDir = filepath.Join(cfg.DataDir, "private")
	if v, ok := get("PRIVATE_DIR"); ok {
		cfg.PrivateDir = filepath.Clean(v)
	}
	cfg.LogDir, cfg.LogMaxMiB, cfg.LogKeepDays = filepath.Join(cfg.DataDir, "logs"), 200, 14
	if v, ok := get("LOG_DIR"); ok && v != "" {
		if v == "off" {
			cfg.LogDir = ""
		} else {
			cfg.LogDir = filepath.Clean(v)
		}
	}
	if v, ok := get("LOG_MAX_MIB"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 20 || n > 1<<20 {
			errs = append(errs, fmt.Errorf("%sLOG_MAX_MIB: a number of MiB between 20 and 1048576 is expected", Prefix))
		}
		cfg.LogMaxMiB = n
	}
	if v, ok := get("LOG_KEEP_DAYS"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			errs = append(errs, fmt.Errorf("%sLOG_KEEP_DAYS: a number of days between 1 and 3650 is expected", Prefix))
		}
		cfg.LogKeepDays = n
	}
	cfg.GuardianRateMiB, cfg.GuardianVerifyDays = 25, 90
	if v, ok := get("GUARDIAN_RATE_MIB"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 4096 {
			errs = append(errs, fmt.Errorf("%sGUARDIAN_RATE_MIB: a number of MiB/s between 0 and 4096 is expected", Prefix))
		}
		cfg.GuardianRateMiB = n
	}
	if v, ok := get("GUARDIAN_VERIFY_DAYS"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			errs = append(errs, fmt.Errorf("%sGUARDIAN_VERIFY_DAYS: a number of days between 1 and 3650 is expected", Prefix))
		}
		cfg.GuardianVerifyDays = n
	}
	cfg.SmartDir = filepath.Join(cfg.DataDir, "smart")
	if v, ok := get("SMART_DIR"); ok {
		cfg.SmartDir = filepath.Clean(v)
	}
	if v, ok := get("PUSH_RELAY"); ok {
		u, err := url.Parse(v)
		if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackHost(u.Hostname()))) {
			errs = append(errs, fmt.Errorf("%sPUSH_RELAY: an https:// address is expected (http:// only on this machine)", Prefix))
		}
		cfg.PushRelay = strings.TrimRight(v, "/")
	}

	if v, ok := get("PRIVATE_MAX_GIB"); ok {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("%sPRIVATE_MAX_GIB: a number of GiB is expected", Prefix))
		}
		cfg.PrivateMaxBytes = n << 30
	}

	if v, ok := get("SETUP_TOKEN"); ok {
		cfg.SetupToken = v
		// A fixed code stays valid until the setup is done: one that can be guessed opens the server
		// to whoever the server takes for home (audit V1, 10.4).
		if len(v) < 16 {
			errs = append(errs, fmt.Errorf("%sSETUP_TOKEN: 16 characters at least (or leave it empty: the server makes one at each start)", Prefix))
		}
	}

	cfg.IsolateMedia = true
	if v, ok := get("MEDIA_SERVICE"); ok {
		cfg.MediaService = filepath.Clean(v)
	}
	if v, ok := get("ISOLATE_MEDIA"); ok {
		cfg.IsolateMedia = v != "0" && v != "false"
	}
	if v, ok := get("SELF_UPDATE"); ok {
		cfg.SelfUpdate = v == "1" || v == "true"
		cfg.UpdateCheckOnly = v == "check"
	}
	if v, ok := get("CONTAINER"); ok {
		cfg.Container = v == "1" || v == "true"
	}
	if v, ok := get("WEB_DIR"); ok {
		cfg.WebDir = v
	}
	if v, ok := get("CLIENTS_DIR"); ok {
		cfg.ClientsDir = v
	} else if cfg.WebDir != "" {
		cfg.ClientsDir = filepath.Join(filepath.Dir(filepath.Clean(cfg.WebDir)), "clients")
	}
	if v, ok := get("MODULES_DEV_DIR"); ok {
		if !filepath.IsAbs(v) {
			errs = append(errs, fmt.Errorf("%sMODULES_DEV_DIR %q: an absolute path is expected", Prefix, v))
		} else {
			cfg.ModulesDevDir = filepath.Clean(v)
		}
	}
	if v, ok := get("DISCOVERY"); ok && strings.EqualFold(v, "off") {
		cfg.DiscoveryOff = true
	}
	if v, ok := get("FFMPEG_PATH"); ok {
		if !filepath.IsAbs(v) {
			errs = append(errs, fmt.Errorf("%sFFMPEG_PATH %q: an absolute path is expected", Prefix, v))
		} else if info, err := os.Stat(v); err != nil || info.IsDir() {
			errs = append(errs, fmt.Errorf("%sFFMPEG_PATH %q: no such file", Prefix, v))
		} else {
			cfg.FFmpegPath = filepath.Clean(v)
		}
	} else if p := ownFFmpeg(); p != "" {
		// ProtoFlix's own FFmpeg (ADR 0041), shipped with the server.
		cfg.FFmpegPath = p
	} else if p, err := exec.LookPath("ffmpeg"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			cfg.FFmpegPath = abs
		}
	}

	if v, ok := get("FFPROBE_PATH"); ok {
		if !filepath.IsAbs(v) {
			errs = append(errs, fmt.Errorf("%sFFPROBE_PATH %q: an absolute path is expected", Prefix, v))
		} else if info, err := os.Stat(v); err != nil || info.IsDir() {
			errs = append(errs, fmt.Errorf("%sFFPROBE_PATH %q: no such file", Prefix, v))
		} else {
			cfg.FFprobePath = filepath.Clean(v)
		}
	} else {
		cfg.FFprobePath = findFFprobe(cfg.FFmpegPath)
	}

	cfg.ReadAheadMiB = 256
	if v, ok := get("READAHEAD_MIB"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 4096 || (n > 0 && n < 32) {
			errs = append(errs, fmt.Errorf("%sREADAHEAD_MIB: 0 (off) or a number of MiB between 32 and 4096 is expected", Prefix))
		}
		cfg.ReadAheadMiB = n
	}

	cfg.PlaybackExperimental = true
	if v, ok := get("PLAYBACK_EXPERIMENTAL"); ok {
		switch strings.ToLower(v) {
		case "true", "1", "yes":
		case "false", "0", "no":
			cfg.PlaybackExperimental = false
		default:
			errs = append(errs, fmt.Errorf("%sPLAYBACK_EXPERIMENTAL %q: true or false expected", Prefix, v))
		}
	}

	if v, ok := get("LOG_FORMAT"); ok && v != "" {
		if v != "json" && v != "text" {
			errs = append(errs, fmt.Errorf("%sLOG_FORMAT %q: expected json or text", Prefix, v))
		} else {
			cfg.LogFormat = v
		}
	}
	if v, ok := get("LOG_LEVEL"); ok {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("%sLOG_LEVEL %q: expected debug, info, warn or error", Prefix, v))
		}
	}

	if v, ok := get("ROLES"); ok {
		roles, err := ParseRoles(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sROLES: %w", Prefix, err))
		} else {
			cfg.Roles = roles
		}
	}

	if v, ok := get("TRUSTED_PROXIES"); ok {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			p, err := parsePrefix(part)
			if err != nil {
				errs = append(errs, fmt.Errorf("%sTRUSTED_PROXIES %q: expected an IP or CIDR", Prefix, part))
				continue
			}
			cfg.TrustedProxies = append(cfg.TrustedProxies, p)
		}
	}

	if v, ok := get("SHUTDOWN_TIMEOUT"); ok {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 || d > 5*time.Minute {
			errs = append(errs, fmt.Errorf("%sSHUTDOWN_TIMEOUT %q: expected a duration between 0 and 5m", Prefix, v))
		} else {
			cfg.ShutdownTimeout = d
		}
	}

	if v, ok := get("ADMIN_ADDR"); ok {
		if _, port, err := net.SplitHostPort(v); err != nil || port == "" {
			errs = append(errs, fmt.Errorf("%sADMIN_ADDR %q: expected host:port", Prefix, v))
		} else {
			cfg.AdminAddr = v
		}
	}
	if v, ok := get("INTERNAL_ADDR"); ok {
		if _, port, err := net.SplitHostPort(v); err != nil || port == "" {
			errs = append(errs, fmt.Errorf("%sINTERNAL_ADDR %q: expected host:port", Prefix, v))
		} else {
			cfg.InternalAddr = v
		}
	}
	if v, ok := get("REMOTE_JOBS"); ok {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			switch part {
			case "":
			case "offline.convert", "media.analyze", "media.previews", "media.markers", "music.loudness":
				if !slices.Contains(cfg.RemoteJobs, part) {
					cfg.RemoteJobs = append(cfg.RemoteJobs, part)
				}
			default:
				errs = append(errs, fmt.Errorf("%sREMOTE_JOBS: %q is not a job remote workers take (offline.convert, media.analyze, media.previews, media.markers, music.loudness)", Prefix, part))
			}
		}
		if len(cfg.RemoteJobs) > 0 && cfg.InternalAddr == "" {
			errs = append(errs, fmt.Errorf("%sREMOTE_JOBS needs %sINTERNAL_ADDR: without it no worker can take them", Prefix, Prefix))
		}
	}

	if v, ok := get("OTLP_ENDPOINT"); ok {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("%sOTLP_ENDPOINT %q: expected http(s)://host:port", Prefix, v))
		} else {
			cfg.OTLPEndpoint = v
		}
	}
	if v, ok := get("ERROR_REPORTS_URL"); ok && (v == "off" || v == "none") {
		cfg.ErrorReportsURL = ""
	} else if ok && v != "" {
		u, err := url.Parse(v)
		// https, or http to this machine only (a pfclub run for development).
		local := u != nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
		if err != nil || !(u.Scheme == "https" || u.Scheme == "http" && local) || u.Host == "" || u.User != nil || u.RawQuery != "" {
			errs = append(errs, fmt.Errorf("%sERROR_REPORTS_URL %q: expected https://host/path", Prefix, v))
		} else {
			cfg.ErrorReportsURL = v
		}
	}

	if v, ok := get("LOCAL_NETWORKS"); ok {
		var nets []netip.Prefix
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			p, err := parsePrefix(part)
			if err != nil {
				errs = append(errs, fmt.Errorf("%sLOCAL_NETWORKS %q: expected an IP or CIDR", Prefix, part))
				continue
			}
			nets = append(nets, p)
		}
		cfg.LocalNetworks = nets
		cfg.LocalNetworksSet = true
	}

	if v, ok := get("ALLOWED_ORIGINS"); ok {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			u, err := url.Parse(part)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
				errs = append(errs, fmt.Errorf("%sALLOWED_ORIGINS %q: expected scheme://host[:port]", Prefix, part))
				continue
			}
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, u.Scheme+"://"+u.Host)
		}
	}

	if v, ok := get("FEDERATION_LOOPBACK"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sFEDERATION_LOOPBACK %q: expected true or false", Prefix, v))
		} else {
			cfg.FederationLoopback = b
		}
	}
	if v, ok := get("FEDERATION_CONVERT_HERE"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sFEDERATION_CONVERT_HERE %q: expected true or false", Prefix, v))
		} else {
			cfg.FederationNoConvertHere = !b
		}
	}
	if v, ok := get("FEDERATION_TLS_ADDR"); ok && v != "" {
		if _, port, err := net.SplitHostPort(v); err != nil || port == "" {
			errs = append(errs, fmt.Errorf("%sFEDERATION_TLS_ADDR %q: expected host:port", Prefix, v))
		} else {
			cfg.FederationTLSAddr = v
		}
	}
	if v, ok := get("FEDERATION_TLS_PUBLIC"); ok {
		cfg.FederationTLSPublic = strings.TrimSpace(v)
	}
	if v, ok := get("TRANSCODE_HYBRID"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sTRANSCODE_HYBRID %q: expected true or false", Prefix, v))
		} else {
			cfg.TranscodeHybrid = b
		}
	}
	if v, ok := get("AUTO_MIGRATE"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sAUTO_MIGRATE %q: expected true or false", Prefix, v))
		} else {
			cfg.AutoMigrate = b
		}
	}
	if v, ok := get("PLAIN_PASSWORD_FROM_OUTSIDE"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sPLAIN_PASSWORD_FROM_OUTSIDE %q: expected true or false", Prefix, v))
		} else {
			cfg.PlainPasswordFromOutside = b
		}
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ParseRoles parses a comma-separated role list. Duplicates are removed,
// order follows AllRoles, and an empty list is an error.
func ParseRoles(s string) ([]Role, error) {
	seen := map[Role]bool{}
	for _, part := range strings.Split(s, ",") {
		r := Role(strings.ToLower(strings.TrimSpace(part)))
		if r == "" {
			continue
		}
		if !slices.Contains(AllRoles, r) {
			return nil, fmt.Errorf("unknown role %q (known: api, worker, scanner)", r)
		}
		seen[r] = true
	}
	var out []Role
	for _, r := range AllRoles {
		if seen[r] {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("at least one role is required")
	}
	return out, nil
}

func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// Redacted returns a display-safe view of the configuration. There is no
// secret today; any future secret must be masked here.
func (c Config) Redacted() map[string]string {
	roles := make([]string, len(c.Roles))
	for i, r := range c.Roles {
		roles[i] = string(r)
	}
	proxies := joinPrefixes(c.TrustedProxies)
	return map[string]string{
		"http_addr":                   c.HTTPAddr,
		"database_path":               c.DatabasePath(),
		"auto_migrate":                strconv.FormatBool(c.AutoMigrate),
		"plain_password_from_outside": strconv.FormatBool(c.PlainPasswordFromOutside),
		"local_networks":              joinPrefixes(c.LocalNetworks),
		"allowed_origins":             strings.Join(c.AllowedOrigins, ","),
		"admin_addr":                  orUnset(c.AdminAddr),
		"internal_addr":               orUnset(c.InternalAddr),
		"remote_jobs":                 orUnset(strings.Join(c.RemoteJobs, ",")),
		"otlp_endpoint":               orUnset(redactURL(c.OTLPEndpoint)),
		"error_reports_url":           orUnset(c.ErrorReportsURL),
		"data_dir":                    c.DataDir,
		"dns":                         orUnset(strings.Trim(fmt.Sprint(c.DNS), "[]")),
		"cache_dir":                   c.CacheDir,
		"transcode_dir":               c.TranscodeDir,
		"playback_experimental":       strconv.FormatBool(c.PlaybackExperimental),
		"transcode_hybrid":            strconv.FormatBool(c.TranscodeHybrid),
		"readahead_mib":               strconv.Itoa(c.ReadAheadMiB),
		"log_level":                   c.LogLevel.String(),
		"log_format":                  orUnset(c.LogFormat),
		"roles":                       strings.Join(roles, ","),
		"trusted_proxies":             proxies,
		"shutdown_timeout":            c.ShutdownTimeout.String(),
		"ffmpeg_path":                 orUnset(c.FFmpegPath),
		"ffprobe_path":                orUnset(c.FFprobePath),
		"modules_dev_dir":             orUnset(c.ModulesDevDir),
	}
}

func orUnset(s string) string {
	if s == "" {
		return "(disabled)"
	}
	return s
}

// redactURL drops credentials and the query string, which may carry tokens.
func redactURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "(invalid)"
	}
	u.User = nil
	if u.RawQuery != "" {
		u.RawQuery = "xxxxx"
	}
	return u.String()
}

func joinPrefixes(ps []netip.Prefix) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.String()
	}
	return strings.Join(out, ",")
}

// ProtoFlixFFmpeg is where the protoflix-ffmpeg package of 2026-11-09 put
// ProtoFlix's own FFmpeg, and where the .deb now does (ADR 0041).
const ProtoFlixFFmpeg = "/usr/lib/protoflix/ffmpeg/bin/ffmpeg"

// ffmpegName: the program's file name here; ffmpeg.exe on Windows, as
// engine/ffmpeg/build-windows.sh makes it (engine/ffmpeg/README.md,
// 2026-12-06).
var ffmpegName = func() string {
	if runtime.GOOS == "windows" {
		return "ffmpeg.exe"
	}
	return "ffmpeg"
}()

// executable is os.Executable, replaced by tests.
var executable = os.Executable

// ownFFmpeg is the FFmpeg shipped with this server (ADR 0041), "" when none:
// beside the binary in a release folder (the Docker app volume), under
// ../lib/protoflix for the .deb (/usr/bin) and the archive (/usr/local/bin),
// then where the former package put it. ffprobe is found beside it.
func ownFFmpeg() string {
	var places []string
	if exe, err := executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		dir := filepath.Dir(exe)
		places = append(places, filepath.Join(dir, "ffmpeg", "bin", ffmpegName),
			filepath.Join(dir, "..", "lib", "protoflix", "ffmpeg", "bin", ffmpegName))
	}
	for _, p := range append(places, ProtoFlixFFmpeg) {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return filepath.Clean(p)
		}
	}
	return ""
}

// findFFprobe prefers the ffprobe shipped with the configured ffmpeg (same
// build), then the one on PATH.
func findFFprobe(ffmpeg string) string {
	if ffmpeg != "" {
		name := "ffprobe"
		if strings.EqualFold(filepath.Ext(ffmpeg), ".exe") {
			name += ".exe"
		}
		p := filepath.Join(filepath.Dir(ffmpeg), name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("ffprobe"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
	}
	return ""
}

// holds reports whether folder is dir or one of its parents.
func holds(folder, dir string) bool {
	a, err1 := filepath.Abs(folder)
	b, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(a, b)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// isLoopbackHost: a relay on this very machine (tests, a trial) may go without TLS.
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
