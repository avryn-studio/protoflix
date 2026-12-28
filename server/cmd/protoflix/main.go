// Command protoflix is the ProtoFlix media server.
//
// Usage:
//
//	protoflix serve [-roles api,worker,scanner]
//	protoflix migrate up|status
//	protoflix backup create [-o file] | verify <file> | restore <file> | fetch -s3 url [name|latest]
//	protoflix module install [-accept digest] [-accept-risk] <file>
//	protoflix account reset-password <email>
//	protoflix share add|list|remove [address]   (Windows)
//	protoflix config check
//	protoflix version
//
// Configuration is read from PROTOFLIX_* environment variables; flags
// override them.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"protoflix/server/internal/blueprint/review"
	"slices"
	"syscall"
	"time"

	"protoflix/server/internal/app"
	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/logging"
)

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	// exitUsage: bad arguments or configuration, or a precondition the
	// operator must fix (e.g. the server is running during a restore).
	exitUsage = 2
)

func main() {
	// A review's trial runs in a child of this program, capped (review.Isolate).
	if code, ok := review.Child(os.Args); ok {
		os.Exit(code)
	}
	review.Isolate = true
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	switch args[0] {
	case "serve":
		return serve(args[1:], stderr)
	case "migrate":
		return migrateCmd(args[1:], stdout, stderr)
	case "backup":
		return backupCmd(args[1:], stdout, stderr)
	case "secrets":
		return secretsCmd(args[1:], stdout, stderr)
	case "key":
		return keyCmd(args[1:], stdout, stderr)
	case "config":
		if len(args) == 2 && args[1] == "check" {
			return configCheck(stdout, stderr)
		}
		usage(stderr)
		return exitUsage
	case "module":
		return moduleCmd(args[1:], stdout, stderr)
	case "account":
		return accountCmd(args[1:], stdout, stderr)
	case "worker":
		// A remote worker of another server (ADR 0020).
		return workerCmd(args[1:], stderr)
	case "media-service":
		// The engines' own account (ADR 0028), for kernels without Landlock.
		return mediaService(args[1:], stderr)
	case "media-run":
		// Internal: how the server starts an engine through the media service.
		return mediaRun(args[1:], stderr)
	case "update-apply":
		// Internal: run as root by protoflix-update.service (ADR 0027).
		return updateApply(stderr, false)
	case "update-recover":
		// Internal: at boot, by protoflix-update-recover.service: finishes an
		// update cut short (audit V1, 8.1).
		return updateApply(stderr, true)
	case "update-service":
		// Internal: Windows' ProtoFlixUpdate service, as SYSTEM (ADR 0075).
		return updateService(stderr)
	case "share":
		// The network shares the Windows service opens (ADR 0075).
		return shareCmd(args[1:], stdout, stderr)
	case "launch":
		// The server container's entry point (ADR 0027, Docker).
		return launch(args[1:], stderr)
	case "update-agent":
		// The updater container's: root, beside the server's (ADR 0027).
		return updateAgent(stderr)
	case "module-exec":
		// Internal: how the server starts an external module (ADR 0024).
		return sandbox.Main(args[1:], stderr)
	case "health":
		// The container's health check: does the running server answer?
		return health(stderr)
	case "version":
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(buildinfo.Get())
		return exitOK
	case "-h", "--help", "help":
		usage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		usage(stderr)
		return exitUsage
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `Usage: protoflix <command>

Commands:
  serve [-roles api,worker,scanner]  run the server (all roles by default)
  migrate up|status                  apply pending migrations (backup first) or list them
  backup create [-o file]            consistent copy of the database, safe while running
  backup verify <file>               integrity check of a backup
  backup restore <file>              replace the database, or everything from an encrypted
                                     backup .pfbackup (server stopped; old files kept)
  backup fetch -s3 <url> [name]      list or download the encrypted backups of a storage
  secrets rotate [-forget-old]       new secrets key, every sealed value sealed again (server stopped)
  key rotate [-forget-old]           new installation key, signed by the old one (server stopped)
  module install <file>              install a module from a file (server stopped)
  module update [id...]              update the official modules now (server running, as root)
  account reset-password <email>     one-time code for a new password (on the server itself)
  worker                             run jobs for another server (remote worker, ADR 0020)
  share add|list|remove [address]    network shares the server opens itself (Windows)
  config check                       validate configuration and print it, secrets masked
  health                             exit 0 if the running server answers (container health check)
  version                            print build information

Configuration: the environment, then /etc/protoflix/protoflix.env (under Windows,
%ProgramData%\ProtoFlix\protoflix.env) for what it lacks (not for serve).
  PROTOFLIX_HTTP_ADDR, PROTOFLIX_DATA_DIR (holds the SQLite database;
local disk only), PROTOFLIX_AUTO_MIGRATE, PROTOFLIX_LOG_LEVEL, PROTOFLIX_ROLES, PROTOFLIX_TRUSTED_PROXIES, PROTOFLIX_SHUTDOWN_TIMEOUT.
`)
}

func serve(args []string, stderr io.Writer) int {
	if code, ok := asService(args, stderr); ok {
		return code
	}
	return serveUntil(context.Background(), args, stderr)
}

// serveUntil runs the server until parent ends, or a signal: Ctrl+C, and under Windows Ctrl+Break or
// the console closed.
func serveUntil(parent context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rolesFlag := fs.String("roles", "", "comma-separated roles to run (default: all, or PROTOFLIX_ROLES)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return exitUsage
	}
	if *rolesFlag != "" {
		roles, err := config.ParseRoles(*rolesFlag)
		if err != nil {
			fmt.Fprintf(stderr, "-roles: %v\n", err)
			return exitUsage
		}
		cfg.Roles = roles
	}

	// The latest warnings and errors stay in memory too, for the admin page.
	// The same lines go to files too, for the diagnostic bundle (ADR 0053).
	lopts := logging.Options{Format: cfg.LogFormat, Level: logging.NewLevel(cfg.LogLevel), Recent: logging.NewRecent(0, 0)}
	var filesErr error
	if cfg.LogDir != "" {
		files, err := logging.OpenFiles(logging.FileOptions{Dir: cfg.LogDir, MaxTotal: int64(cfg.LogMaxMiB) << 20,
			Keep: time.Duration(cfg.LogKeepDays) * 24 * time.Hour})
		if err != nil {
			filesErr = err
		} else {
			defer files.Close()
			lopts.Files = files
		}
	}
	log := logging.NewWith(stderr, lopts)
	if filesErr != nil {
		log.WarnContext(parent, "log files not written: the journal keeps the lines", slog.String("dir", cfg.LogDir), slog.Any("error", filesErr))
	}
	endWithServer(log)
	confineMedia(cfg, log)
	// A crash in any goroutine leaves its stack here; the next start logs it as an error (ADR 0053).
	if c, err := logging.WatchCrashes(filepath.Join(cfg.DataDir, "crash.log"), log); err != nil {
		log.WarnContext(parent, "crashes will not be kept", slog.Any("error", err))
	} else {
		defer c.Close()
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx, cfg, log, app.Options{}); err != nil {
		log.ErrorContext(ctx, "protoflix exited with error", "error", err)
		return exitError
	}
	return exitOK
}

func configCheck(stdout, stderr io.Writer) int {
	cfg, err := config.Load(envWithFile(os.LookupEnv, packageEnvFile))
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return exitUsage
	}
	red := cfg.Redacted()
	keys := make([]string, 0, len(red))
	for k := range red {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Fprintf(stdout, "%-17s %s\n", k, red[k])
	}
	return exitOK
}
