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

const backupUsage = "usage: protoflix backup create [-o file] | verify [-key-file file] <file> | restore [-key-file file] <file> | fetch -s3 url [name|latest]"

// backupCmd: protoflix backup create | verify | restore | fetch. An encrypted
// backup (.pfbackup, ADR 0070) is known by its first bytes.
func backupCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, backupUsage)
		return exitUsage
	}
	ctx, stop := signalContext()
	defer stop()
	if args[0] == "fetch" { // needs no server here
		return fetchCmd(ctx, args[1:], stdout, stderr)
	}
	var file, keyFile, keyID string
	var isSealed bool
	if args[0] == "verify" || args[0] == "restore" {
		fs := flag.NewFlagSet("backup "+args[0], flag.ContinueOnError)
		fs.SetOutput(stderr)
		fs.StringVar(&keyFile, "key-file", "", "file that holds the recovery key of an encrypted backup (default: asked for)")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage
		}
		if fs.NArg() != 1 {
			fmt.Fprintf(stderr, "usage: protoflix backup %s [-key-file file] <file>\n", args[0])
			return exitUsage
		}
		file = fs.Arg(0)
		var err error
		if keyID, isSealed, err = sealed(file); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", file, err)
			return exitError
		}
		if isSealed && args[0] == "verify" {
			return verifySealed(ctx, file, keyID, keyFile, stdout, stderr)
		}
	}
	cfg, ok := loadConfig(stderr)
	if !ok {
		return exitUsage
	}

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
		if err := sqlitedb.Verify(ctx, file); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", file, err)
			return exitError
		}
		fmt.Fprintf(stdout, "%s: ok\n", file)
		return exitOK

	case "restore":
		if isSealed {
			return restoreSealed(ctx, cfg, file, keyID, keyFile, stdout, stderr)
		}
		lock, err := sqlitedb.AcquireInstanceLock(ctx, cfg.DataDir)
		if err != nil {
			fmt.Fprintf(stderr, "restore: %v\n", err)
			return exitUsage
		}
		defer lock.Release()
		kept, err := sqlitedb.Restore(ctx, file, cfg.DatabasePath())
		for _, k := range kept {
			fmt.Fprintf(stdout, "previous file kept: %s\n", k)
		}
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return exitError
		}
		fmt.Fprintf(stdout, "database restored from %s; start the server to apply any pending migrations\n", file)
		return exitOK
	}
	fmt.Fprintf(stderr, "unknown backup command %q\n", args[0])
	return exitUsage
}
