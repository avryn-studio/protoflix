package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"protoflix/server/internal/app"
	"protoflix/server/internal/backup"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/sqlitedb"
)

// The encrypted backups (ADR 0070), on the command line: restoring on a new
// machine, checking a file, fetching one from an S3-compatible storage.

// stdin answers the questions; tests replace it. No secret is taken as an
// argument: the list of processes would show it.
var stdin io.Reader = os.Stdin

func ask(in *bufio.Reader, stderr io.Writer, question string) (string, error) {
	fmt.Fprint(stderr, question)
	line, err := in.ReadString('\n')
	if line = strings.TrimSpace(line); line == "" {
		if err == nil || errors.Is(err, io.EOF) {
			err = errors.New("no answer")
		}
		return "", err
	}
	return line, nil
}

// recoveryKey reads the key from a file, or asks for it.
func recoveryKey(file string, stderr io.Writer) (string, error) {
	if file == "" {
		return ask(bufio.NewReader(stdin), stderr, "Recovery key (PFR1-…): ")
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return "", err
	}
	// The file the interface saves says what the key is for: take its line.
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(strings.ToUpper(line), "PFR1") {
			return line, nil
		}
	}
	return strings.TrimSpace(string(b)), nil
}

// sealed says whether a file is an encrypted backup, and for which key.
func sealed(file string) (keyID string, ok bool, err error) {
	f, err := os.Open(file)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	h, err := backup.ReadHeader(f)
	if errors.Is(err, backup.ErrNotBackup) {
		return "", false, nil // a database, checked as such
	}
	return h.KeyID, err == nil, err
}

func printBackup(w io.Writer, m backup.Manifest, files int) {
	fmt.Fprintf(w, "made on %s by ProtoFlix %s, %d files\n", m.CreatedAt.Local().Format("2006-01-02 15:04"), m.ServerVersion, files)
}

func verifySealed(ctx context.Context, file, keyID, keyFile string, stdout, stderr io.Writer) int {
	fmt.Fprintf(stderr, "encrypted backup, for the recovery key %s\n", keyID)
	key, err := recoveryKey(keyFile, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "recovery key: %v\n", err)
		return exitUsage
	}
	k, err := backup.ParseRecoveryKey(key)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitError
	}
	f, err := os.Open(file)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitError
	}
	defer f.Close()
	m, n, err := backup.ReadArchive(ctx, f, k, "")
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", file, err)
		return exitError
	}
	fmt.Fprintf(stdout, "%s: ok\n", file)
	printBackup(stdout, m, n)
	return exitOK
}

func restoreSealed(ctx context.Context, cfg config.Config, file, keyID, keyFile string, stdout, stderr io.Writer) int {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "restore: %v\n", err)
		return exitError
	}
	if owner, other := otherOwner(cfg.DataDir); other {
		fmt.Fprintf(stderr, "restore: %s belongs to %s: run this command as that account (sudo -u %s …), or the server could not read its files\n", cfg.DataDir, owner, owner)
		return exitUsage
	}
	lock, err := sqlitedb.AcquireInstanceLock(ctx, cfg.DataDir)
	if err != nil {
		fmt.Fprintf(stderr, "restore: %v\n", err)
		return exitUsage
	}
	defer lock.Release()
	fmt.Fprintf(stderr, "encrypted backup, for the recovery key %s\n", keyID)
	key, err := recoveryKey(keyFile, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "recovery key: %v\n", err)
		return exitUsage
	}
	f, err := os.Open(file)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitError
	}
	defer f.Close()
	r, err := app.RestoreBackup(ctx, cfg, f, key)
	if err != nil {
		fmt.Fprintf(stderr, "restore: %v\nnothing was changed in %s\n", err, cfg.DataDir)
		return exitError
	}
	fmt.Fprintf(stdout, "restored into %s\n", cfg.DataDir)
	printBackup(stdout, r.Manifest, r.Files)
	if r.Before != "" {
		fmt.Fprintf(stdout, "what was there is kept in %s\n", r.Before)
	}
	fmt.Fprintln(stdout, "media files are not in backups: put them back at the same paths")
	fmt.Fprintln(stdout, "do not run the old server and this one together: they have the same identity")
	return exitOK
}

// fetchCmd: protoflix backup fetch -s3 URL [-region R] [-o folder] [name|latest]
func fetchCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("backup fetch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	where := fs.String("s3", "", "https://storage-address/bucket[/folder]")
	region := fs.String("region", "", "region of the storage (default us-east-1)")
	out := fs.String("o", ".", "folder that receives the file")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	u, err := url.Parse(*where)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") == "" || fs.NArg() > 1 {
		fmt.Fprintln(stderr, "usage: protoflix backup fetch -s3 https://storage-address/bucket[/folder] [-region R] [-o folder] [name|latest]\nwithout a name, lists the backups; keys come from AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, or are asked for")
		return exitUsage
	}
	cfg := backup.S3Config{Endpoint: u.Scheme + "://" + u.Host, Region: *region}
	cfg.Bucket, cfg.Prefix, _ = strings.Cut(strings.Trim(u.Path, "/"), "/")
	in := bufio.NewReader(stdin)
	secret := os.Getenv("AWS_SECRET_ACCESS_KEY")
	if cfg.AccessKey = os.Getenv("AWS_ACCESS_KEY_ID"); cfg.AccessKey == "" {
		if cfg.AccessKey, err = ask(in, stderr, "Access key: "); err == nil {
			secret, err = ask(in, stderr, "Secret key: ")
		}
	} else if secret == "" {
		secret, err = ask(in, stderr, "Secret key: ")
	}
	if err != nil {
		fmt.Fprintf(stderr, "keys of the storage: %v\n", err)
		return exitUsage
	}
	t, err := backup.NewS3(cfg, secret)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitUsage
	}
	list, err := t.List(ctx, "protoflix-")
	if err != nil {
		fmt.Fprintf(stderr, "fetch: %v\n", err)
		return exitError
	}
	if len(list) == 0 {
		fmt.Fprintln(stderr, "no backup there")
		return exitError
	}
	name := fs.Arg(0)
	if name == "" {
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tMIB")
		for _, c := range list {
			fmt.Fprintf(tw, "%s\t%d\n", c.Name, (c.Size+1<<20-1)>>20)
		}
		tw.Flush()
		return exitOK
	}
	// The name becomes a local file: only one of the list is taken.
	pick := list[len(list)-1]
	if name != "latest" {
		i := 0
		for i < len(list) && list[i].Name != name {
			i++
		}
		if i == len(list) {
			fmt.Fprintf(stderr, "fetch: no backup named %q there\n", name)
			return exitError
		}
		pick = list[i]
	} else if anotherServer(list) {
		fmt.Fprintln(stderr, "fetch: several servers keep their backups there: give the name of the one to fetch")
		return exitUsage
	}
	dest := filepath.Join(*out, pick.Name)
	if err := download(ctx, t, pick, dest); err != nil {
		fmt.Fprintf(stderr, "fetch: %v\n", err)
		return exitError
	}
	fmt.Fprintf(stdout, "%s\n", dest)
	return exitOK
}

func anotherServer(list []backup.Copy) bool {
	server := func(c backup.Copy) string { return c.Name[:strings.LastIndexByte(c.Name, '-')] }
	for _, c := range list {
		if server(c) != server(list[0]) {
			return true
		}
	}
	return false
}

func download(ctx context.Context, t backup.Target, c backup.Copy, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s is already there", dest)
	}
	r, err := t.Get(ctx, c.Name)
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := dest + ".partial"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	n, err := io.Copy(f, r)
	if err == nil && n != c.Size {
		err = fmt.Errorf("%d bytes received of %d", n, c.Size)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}
