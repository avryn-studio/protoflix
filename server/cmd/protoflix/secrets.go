package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"protoflix/server/internal/app"
	"protoflix/server/internal/sqlitedb"
)

// secretsCmd: protoflix secrets rotate [-forget-old] (audit V1, 7.2).
func secretsCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "rotate" {
		fmt.Fprintln(stderr, "usage: protoflix secrets rotate [-forget-old]")
		return exitUsage
	}
	fs := flag.NewFlagSet("secrets rotate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	forget := fs.Bool("forget-old", false, "do not keep the old key (backups made before can no longer open their secrets)")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		return exitUsage
	}
	cfg, ok := loadConfig(stderr)
	if !ok {
		return exitUsage
	}
	ctx, stop := signalContext()
	defer stop()

	lock, err := sqlitedb.AcquireInstanceLock(ctx, cfg.DataDir)
	if err != nil {
		fmt.Fprintf(stderr, "secrets rotate: stop the server first: %v\n", err)
		return exitUsage
	}
	defer lock.Release()
	if _, err := os.Stat(cfg.DatabasePath()); err != nil {
		fmt.Fprintf(stderr, "secrets rotate: no database at %s\n", cfg.DatabasePath())
		return exitError
	}

	// A copy first, in case of trouble. It opens with the old key only.
	now := time.Now()
	backup := filepath.Join(cfg.BackupDir(), "pre-rotate-"+now.UTC().Format("20060102T150405Z")+".db")
	if err := sqlitedb.Backup(ctx, cfg.DatabasePath(), backup); err != nil {
		fmt.Fprintf(stderr, "secrets rotate: backup: %v\n", err)
		return exitError
	}
	db, err := sqlitedb.Open(ctx, cfg.DatabasePath(), sqlitedb.Options{})
	if err != nil {
		fmt.Fprintf(stderr, "secrets rotate: %v\n", err)
		return exitError
	}
	rep, err := app.RotateSecretsKey(ctx, cfg.DataDir, db, !*forget, now)
	db.Close()
	if err != nil {
		fmt.Fprintf(stderr, "secrets rotate: %v\nnothing was lost: the database copy made before is %s\n", err, backup)
		return exitError
	}
	if rep.Finished {
		fmt.Fprintln(stdout, "the interrupted rotation is finished: the new key is in place")
	} else {
		fmt.Fprintf(stdout, "%d secrets sealed again with a new key\n", rep.Resealed)
	}
	if rep.Unreadable > 0 {
		fmt.Fprintf(stdout, "%d secrets could not be opened with the old key either: they must be entered again, as before\n", rep.Unreadable)
	}
	if *forget {
		_ = os.Remove(backup)
		fmt.Fprintln(stdout, "the old key is not kept: backups made before this rotation keep their data, but not their secrets")
	} else {
		fmt.Fprintf(stdout, "old key kept in %s, for the backups made before (%s among them)\n", rep.Retired, backup)
		fmt.Fprintln(stdout, "delete it, with those backups, once you no longer need them")
	}
	fmt.Fprintln(stdout, "modules that keep a secret of their own (a signed-in account) must be signed in again")
	fmt.Fprintln(stdout, "save the new key with your backups: without it, the secrets in the database cannot be read")
	return exitOK
}
