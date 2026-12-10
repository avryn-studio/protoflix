package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/installkey"
	"protoflix/server/internal/sqlitedb"
)

// keyCmd: protoflix key rotate [-forget-old] (ADR 0066). The installation
// key gets a successor, signed by it: linked servers, the TV, the phone and
// the push relay follow, when they are up to date.
func keyCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "rotate" {
		fmt.Fprintln(stderr, "usage: protoflix key rotate [-forget-old]")
		return exitUsage
	}
	fs := flag.NewFlagSet("key rotate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	forget := fs.Bool("forget-old", false, "do not keep the old key")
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
		fmt.Fprintf(stderr, "key rotate: stop the server first: %v\n", err)
		return exitUsage
	}
	defer lock.Release()

	rep, err := installkey.Rotate(cfg.DataDir, !*forget, time.Now(), func() ([]byte, error) {
		seed := make([]byte, 32)
		_, err := rand.Read(seed)
		return seed, err
	})
	if err != nil {
		fmt.Fprintf(stderr, "key rotate: %v\n", err)
		return exitError
	}
	// The invitations not used yet carry the old key's hash: they would fail.
	dropped := 0
	if _, err := os.Stat(cfg.DatabasePath()); err == nil {
		if db, err := sqlitedb.Open(ctx, cfg.DatabasePath(), sqlitedb.Options{}); err == nil {
			if res, err := db.Writer().ExecContext(ctx, `DELETE FROM federation_invites WHERE used_at IS NULL`); err == nil {
				n, _ := res.RowsAffected()
				dropped = int(n)
			}
			db.Close()
		}
	}
	if rep.Finished {
		fmt.Fprintln(stdout, "the interrupted rotation is finished")
	}
	fmt.Fprintf(stdout, "installation key: %s -> %s\n", federation.Fingerprint(rep.Old), federation.Fingerprint(rep.New))
	if dropped > 0 {
		fmt.Fprintf(stdout, "%d invitations not used yet were withdrawn: make new ones\n", dropped)
	}
	if rep.Retired != "" {
		fmt.Fprintf(stdout, "old key kept in %s: delete it once the new one works everywhere\n", rep.Retired)
	}
	fmt.Fprintln(stdout, "linked servers, the TV, the phone and the push relay follow the new key when they are up to date;")
	fmt.Fprintln(stdout, "the others say \"this is no longer the same server\", as before")
	fmt.Fprintln(stdout, "if the old key was stolen, it can sign a false succession too: then install anew and redo links and devices by hand")
	return exitOK
}
