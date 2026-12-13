package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"protoflix/server/internal/app"
	"protoflix/server/internal/modules/store"
	"protoflix/server/internal/sqlitedb"
)

// moduleCmd installs a module from a file, with the server stopped: the same
// checks as from the interface, for a server with no way to reach a repository.
func moduleCmd(args []string, stdout, stderr io.Writer) int {
	const help = "usage: protoflix module install [-accept digest] [-accept-risk] <file>\n       protoflix module update [id...]"
	if len(args) > 0 && args[0] == "update" {
		return moduleUpdate(args[1:], stdout, stderr)
	}
	if len(args) < 2 || args[0] != "install" {
		fmt.Fprintln(stderr, help)
		return exitUsage
	}
	fs := flag.NewFlagSet("module install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	accept := fs.String("accept", "", "the digest printed for what this module may do, once you have read it")
	risk := fs.Bool("accept-risk", false, "install a module that is not from the official repository")
	if err := fs.Parse(args[1:]); err != nil {
		return exitUsage
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, help)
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
		fmt.Fprintf(stderr, "module install: %v\n", err)
		return exitUsage
	}
	defer lock.Release()
	return installFile(ctx, cfg.DataDir, fs.Arg(0), *accept, *risk, stdout, stderr)
}

// moduleUpdate asks the running server to update its official modules now, as an
// administrator does in the interface. Only root may ask.
func moduleUpdate(ids []string, stdout, stderr io.Writer) int {
	for _, id := range ids {
		if strings.HasPrefix(id, "-") {
			fmt.Fprintln(stderr, "usage: protoflix module update [id...]")
			return exitUsage
		}
	}
	cfg, ok := loadConfig(stderr)
	if !ok {
		return exitUsage
	}
	ctx, stop := signalContext()
	defer stop()
	done, err := app.AskModuleUpdate(ctx, cfg.DataDir, ids)
	if err != nil {
		fmt.Fprintf(stderr, "module update: %v\n", err)
		return exitError
	}
	if len(done) == 0 {
		fmt.Fprintln(stdout, "Every official module is up to date.")
		return exitOK
	}
	code := exitOK
	for _, u := range done {
		fmt.Fprintf(stdout, "%s %s -> %s: ", u.ID, u.From, u.Version)
		switch u.Outcome {
		case store.LocalUpdated:
			fmt.Fprintln(stdout, "updated")
		case store.LocalNeedsClick:
			fmt.Fprintln(stdout, "not installed: it asks for something new, read it in the administration")
		case store.LocalLeft:
			fmt.Fprintf(stdout, "not installed: this version was left or failed before. To try again: protoflix module update %s\n", u.ID)
		case store.LocalWentBack:
			code = exitError
			fmt.Fprintf(stdout, "failed its check, the previous version is back: %s\n", u.Reason)
		default:
			code = exitError
			fmt.Fprintf(stdout, "failed, nothing changed: %s\n", u.Reason)
		}
	}
	return code
}

func installFile(ctx context.Context, dataDir, path, accept string, risk bool, stdout, stderr io.Writer) int {
	url, key := store.Official()
	st, err := store.New(store.Options{DataDir: dataDir, OfficialURL: url, OfficialKey: key})
	if err != nil {
		fmt.Fprintf(stderr, "module install: %v\n", err)
		return exitError
	}
	st.Load(nil)
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintf(stderr, "module install: %v\n", err)
		return exitError
	}
	defer f.Close()
	o, err := st.StageFile(f)
	if err != nil {
		fmt.Fprintf(stderr, "module install: %v\n", err)
		return exitError
	}
	fmt.Fprintf(stdout, "%s (%s), version %s\nsource: %s\n", o.Name, o.ID, o.Version, o.SourceName)
	for _, u := range o.Network {
		if u.Raw {
			fmt.Fprintf(stdout, "direct network access, unchecked, local network and this server included: %s\n", u.Why)
		} else {
			fmt.Fprintf(stdout, "contacts %s: %s\n", u.Host, u.Why)
		}
	}
	if len(o.Added) > 0 {
		fmt.Fprintf(stdout, "new since the installed version: %v\n", o.Added)
	}
	if c := st.Overview().Confinement; !c.Files {
		fmt.Fprintf(stdout, "\nWARNING: this server cannot confine modules (%s). A module can read and change the database, the secrets and the account's files.\n", c.Reason)
	}
	if !o.Official {
		fmt.Fprintln(stdout, "\nWARNING: this module is not from the official repository and was not reviewed. It may contain errors or malicious code. You are responsible for what you install and how it is used.")
	}
	if accept != o.CapabilitiesDigest || (!o.Official && !risk) {
		fmt.Fprintf(stdout, "\nNothing was installed. To install it:\n  protoflix module install -accept %s", o.CapabilitiesDigest)
		if !o.Official {
			fmt.Fprint(stdout, " -accept-risk")
		}
		fmt.Fprintf(stdout, " %s\n", path)
		return exitUsage
	}
	if _, err := st.InstallFile(ctx, o.Token, o.CapabilitiesDigest, risk); err != nil {
		fmt.Fprintf(stderr, "module install: %v\n", err)
		return exitError
	}
	fmt.Fprintln(stdout, "\nInstalled, disabled. Start the server and enable it in the administration. To update an installed module, use the administration or `protoflix module update`: the running server checks it and can go back.")
	return exitOK
}
