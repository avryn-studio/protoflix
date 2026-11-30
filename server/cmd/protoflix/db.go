package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"text/tabwriter"
	"time"

	"protoflix/server/internal/app"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/sqlitedb"
)

// loadConfig: the environment, then the package's settings file for what it
// lacks (as account does), so that "sudo -u protoflix protoflix backup
// create" finds the service's data folder.
func loadConfig(stderr io.Writer) (config.Config, bool) {
	cfg, err := config.Load(envWithFile(os.LookupEnv, packageEnvFile))
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return cfg, false
	}
	return cfg, true
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// migrateCmd: protoflix migrate up|status
func migrateCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "up" && args[0] != "status") {
		fmt.Fprintln(stderr, "usage: protoflix migrate up|status")
		return exitUsage
	}
	cfg, ok := loadConfig(stderr)
	if !ok {
		return exitUsage
	}
	ctx, stop := signalContext()
	defer stop()

	if args[0] == "status" {
		st, err := app.MigrationStatus(ctx, cfg)
		if err != nil {
			fmt.Fprintf(stderr, "migrate status: %v\n", err)
			return exitError
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "VERSION\tSTATE\tAPPLIED AT\tFILE")
		for _, s := range st {
			state, at := "pending", "-"
			if s.Applied {
				state, at = "applied", s.AppliedAt.UTC().Format(time.RFC3339)
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", s.Version, state, at, filepath.Base(s.Name))
		}
		tw.Flush()
		return exitOK
	}

	log := logging.NewWith(stderr, logging.Options{Format: cfg.LogFormat, Level: logging.NewLevel(cfg.LogLevel)})
	rep, err := app.MigrateUp(ctx, cfg, log)
	if err != nil {
		fmt.Fprintf(stderr, "migrate up: %v\n", err)
		if errors.Is(err, sqlitedb.ErrInstanceLocked) {
			return exitUsage
		}
		return exitError
	}
	if rep.From == rep.To {
		fmt.Fprintf(stdout, "schema already up to date (version %d)\n", rep.To)
		return exitOK
	}
	fmt.Fprintf(stdout, "schema migrated from version %d to %d\n", rep.From, rep.To)
	if rep.Backup != "" {
		fmt.Fprintf(stdout, "backup of the previous state: %s\n", rep.Backup)
	}
	return exitOK
}

// backupCmd: protoflix backup create [-o file] | verify <file> | restore <file>
func backupCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: protoflix backup create [-o file] | verify <file> | restore <file>")
		return exitUsage
	}
	cfg, ok := loadConfig(stderr)
	if !ok {
		return exitUsage
	}
	ctx, stop := signalContext()
	defer stop()

	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("backup create", flag.ContinueOnError)
		fs.SetOutput(stderr)
		out := fs.String("o", "", "output file (default: <data dir>/backups/protoflix-<time>.db)")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage
		}
		dest := *out
		if dest == "" {
			dest = filepath.Join(cfg.BackupDir(), "protoflix-"+time.Now().UTC().Format("20060102T150405Z")+".db")
		}
		if _, err := os.Stat(cfg.DatabasePath()); err != nil {
			fmt.Fprintf(stderr, "backup: no database at %s\n", cfg.DatabasePath())
			return exitError
		}
		// Works while the server is running: WAL readers do not block it.
		if err := sqlitedb.Backup(ctx, cfg.DatabasePath(), dest); err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return exitError
		}
		fmt.Fprintf(stdout, "backup written and verified: %s\n", dest)
		fmt.Fprintln(stdout, "it contains the database only: media files, artwork cache and configuration are backed up separately (docs/operations/backup-restore-upgrade.md)")
		return exitOK

	case "verify":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: protoflix backup verify <file>")
			return exitUsage
		}
		if err := sqlitedb.Verify(ctx, args[1]); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", args[1], err)
			return exitError
		}
		fmt.Fprintf(stdout, "%s: ok\n", args[1])
		return exitOK

	case "restore":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: protoflix backup restore <file>")
			return exitUsage
		}
		lock, err := sqlitedb.AcquireInstanceLock(ctx, cfg.DataDir)
		if err != nil {
			fmt.Fprintf(stderr, "restore: %v\n", err)
			return exitUsage
		}
		defer lock.Release()
		kept, err := sqlitedb.Restore(ctx, args[1], cfg.DatabasePath())
		for _, k := range kept {
			fmt.Fprintf(stdout, "previous file kept: %s\n", k)
		}
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return exitError
		}
		fmt.Fprintf(stdout, "database restored from %s; start the server to apply any pending migrations\n", args[1])
		return exitOK
	}
	fmt.Fprintf(stderr, "unknown backup command %q\n", args[0])
	return exitUsage
}
