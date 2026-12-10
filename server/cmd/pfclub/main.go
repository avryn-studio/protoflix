// Command pfclub is the service of the protoflix.club site (ADR 0045): the
// accounts, the members' follows, ratings and reports, the team's roles, and the
// submissions of the community catalogue (ADR 0039). Caddy sends /api/* to it and
// serves the static pages. It holds no signing key.
//
// Usage:
//
//	pfclub [-dev] [-seed]               serve
//	pfclub [-dev] owner -email address  give the owner's role to a verified account
//	pfclub [-dev] backup -o file        write a consistent copy of the database
//
// owner runs while the service is stopped: it takes the data folder. backup
// runs at any time.
//
// Configuration, by environment:
//
//	PFCLUB_ADDR                where it listens (127.0.0.1:8130), behind Caddy
//	PFCLUB_DATA                its folder: club.db and the files received
//	PFCLUB_SITE_URL            the site's address (https://protoflix.club): the
//	                           Origin checked, and the base of the links in the mails
//	PFCLUB_TOTP_KEY_FILE       the key that seals the TOTP secrets (32 bytes, openssl rand -hex 32)
//	PFCLUB_SMTP_ADDR           the mail server, host:port with STARTTLS
//	PFCLUB_SMTP_USER           its account
//	PFCLUB_SMTP_PASSWORD_FILE  its password, read from a file
//	PFCLUB_FROM                the sender's address
//	PFCLUB_BEHIND_PROXY        "true" to read the client's address from Caddy
//	PFCLUB_REPO_INDEX_URL      the module repository whose signed index is read
//	                           every hour for the release mails; empty for none
//	PFCLUB_REPO_KEY            its root key (the official one by default)
//	PFCLUB_RELEASE_URL         ProtoFlix's signed release manifest; empty for none
//	PFCLUB_RELEASE_KEYS        its keys, comma-separated base64
//	PFCLUB_SIGNUP              "closed" to keep the sign-up shut (the team only, accounts made
//	                           with « pfclub account »); open by default
//	PFCLUB_WATCH_RELAY         the push relay, checked for the status page
//	PFCLUB_WATCH_FFMPEG        the FFmpeg watch's state file, shown on the status page
//	PFCLUB_COUNTS_LOG          Caddy's logs without addresses, comma-separated, that the
//	                           anonymous download and install counters read; empty for none
//	PFCLUB_COUNTS_FILES        where the counted files are, comma-separated "<address>=<folder>"
//	PFCLUB_COUNTS_IMAGE        the registry's folder of index manifests, one file per tag
//	                           (/stable/=/srv/protoflix-updates/stable/): a download counts only
//	                           when the whole file left; empty: not checked
//	PFCLUB_DEV                 "true" for the dev mode, as -dev
//
// The dev mode (-dev) needs none of these: its data go to ./pfclub-dev, its key
// is made there, the mails are written to the standard error, the cookie works
// on http://localhost, the Vite server's origins are allowed
// (http://localhost:4300, http://[::1]:4300), and nothing is polled. -seed fills
// it with demo accounts, whose addresses and password it prints.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"protoflix/server/internal/blueprint/review"
	"protoflix/server/internal/club"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/submissions"
	"protoflix/server/internal/updates"
)

// officialRepoKey is the root key of the official module repository
// (https://modules.protoflix.club), the same as internal/modules/store holds.
const officialRepoKey = "ed25519:wvyTmItUhuDYmnCLJfFGQMQZdJUuKgyRJN9AG/KDjRk="

func main() {
	// A review's trial runs in a child of this program, capped (review.Isolate).
	if code, ok := review.Child(os.Args); ok {
		os.Exit(code)
	}
	review.Isolate = true
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(os.Args[1:], os.Stderr, log); err != nil {
		fmt.Fprintln(os.Stderr, "pfclub:", err)
		os.Exit(1)
	}
}

type config struct {
	dev          bool
	addr         string
	data         string
	site         string
	key          []byte
	mailer       club.Mailer
	behindProxy  bool
	indexURL     string
	indexKey     ed25519.PublicKey
	releaseURL   string
	releaseKeys  []ed25519.PublicKey
	resolveHosts bool
	signupClosed bool
	authorsOpen  bool
	countsLogs   []string
	countsFiles  map[string]string
	countsImage  string
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func secret(name string) (string, error) {
	b, err := os.ReadFile(os.Getenv(name))
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func load(dev bool, stderr io.Writer) (*config, error) {
	c := &config{dev: dev, addr: env("PFCLUB_ADDR", "127.0.0.1:8130"), behindProxy: os.Getenv("PFCLUB_BEHIND_PROXY") == "true"}
	for _, p := range strings.Split(os.Getenv("PFCLUB_COUNTS_LOG"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			if !filepath.IsAbs(p) {
				return nil, fmt.Errorf("PFCLUB_COUNTS_LOG: %q is not an absolute path", p)
			}
			c.countsLogs = append(c.countsLogs, p)
		}
	}
	for _, kv := range strings.Split(os.Getenv("PFCLUB_COUNTS_FILES"), ",") {
		if kv = strings.TrimSpace(kv); kv == "" {
			continue
		}
		at, dir, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(at, "/") || !strings.HasSuffix(at, "/") || !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("PFCLUB_COUNTS_FILES: %q is not « /address/=/absolute/folder »", kv)
		}
		if c.countsFiles == nil {
			c.countsFiles = map[string]string{}
		}
		c.countsFiles[at] = dir
	}
	if c.countsImage = strings.TrimSpace(os.Getenv("PFCLUB_COUNTS_IMAGE")); c.countsImage != "" && !filepath.IsAbs(c.countsImage) {
		return nil, fmt.Errorf("PFCLUB_COUNTS_IMAGE: %q is not an absolute path", c.countsImage)
	}
	switch v := os.Getenv("PFCLUB_SIGNUP"); v {
	case "", "open":
	case "closed":
		c.signupClosed = true
	default:
		return nil, fmt.Errorf("PFCLUB_SIGNUP: %q is neither open nor closed", v)
	}
	// Becoming an author: the team only until third-party modules open (2.0).
	switch v := os.Getenv("PFCLUB_AUTHORS"); v {
	case "", "team":
	case "open":
		c.authorsOpen = true
	default:
		return nil, fmt.Errorf("PFCLUB_AUTHORS: %q is neither team nor open", v)
	}
	if dev {
		// the demo data has an author outside the team
		c.authorsOpen = c.authorsOpen || os.Getenv("PFCLUB_AUTHORS") == ""
		c.data = env("PFCLUB_DATA", "pfclub-dev")
		c.site = env("PFCLUB_SITE_URL", "http://localhost:4300")
		c.mailer = &club.Console{W: stderr}
		if err := os.MkdirAll(c.data, 0o700); err != nil {
			return nil, err
		}
		// The dev key is made once in the data folder, so a restart keeps TOTP working.
		keyFile := env("PFCLUB_TOTP_KEY_FILE", filepath.Join(c.data, "dev-totp.key"))
		if _, err := os.Stat(keyFile); errors.Is(err, os.ErrNotExist) {
			k := make([]byte, 32)
			_, _ = rand.Read(k)
			if err := os.WriteFile(keyFile, []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
				return nil, err
			}
		}
		var err error
		if c.key, err = club.ReadKey(keyFile); err != nil {
			return nil, err
		}
		// En développement, le dépôt de modules n'est lu que si on le demande.
		if c.indexURL = os.Getenv("PFCLUB_REPO_INDEX_URL"); c.indexURL != "" {
			if c.indexKey, err = repo.ParseKey(env("PFCLUB_REPO_KEY", officialRepoKey)); err != nil {
				return nil, fmt.Errorf("PFCLUB_REPO_KEY: %w", err)
			}
		}
		return c, nil
	}
	need := func(name string) (string, error) {
		v := os.Getenv(name)
		if v == "" {
			return "", fmt.Errorf("%s is required (or -dev)", name)
		}
		return v, nil
	}
	var err error
	if c.data, err = need("PFCLUB_DATA"); err != nil {
		return nil, err
	}
	if c.site, err = need("PFCLUB_SITE_URL"); err != nil {
		return nil, err
	}
	keyFile, err := need("PFCLUB_TOTP_KEY_FILE")
	if err != nil {
		return nil, err
	}
	if c.key, err = club.ReadKey(keyFile); err != nil {
		return nil, err
	}
	smtpAddr, err := need("PFCLUB_SMTP_ADDR")
	if err != nil {
		return nil, err
	}
	from, err := need("PFCLUB_FROM")
	if err != nil {
		return nil, err
	}
	password := ""
	if os.Getenv("PFCLUB_SMTP_PASSWORD_FILE") != "" {
		if password, err = secret("PFCLUB_SMTP_PASSWORD_FILE"); err != nil {
			return nil, err
		}
	}
	c.mailer = club.SMTP{Addr: smtpAddr, User: os.Getenv("PFCLUB_SMTP_USER"), Password: password, From: from}
	c.resolveHosts = true
	c.indexURL = os.Getenv("PFCLUB_REPO_INDEX_URL")
	if c.indexKey, err = repo.ParseKey(env("PFCLUB_REPO_KEY", officialRepoKey)); err != nil {
		return nil, fmt.Errorf("PFCLUB_REPO_KEY: %w", err)
	}
	c.releaseURL = os.Getenv("PFCLUB_RELEASE_URL")
	if c.releaseKeys, err = updates.ParseKeys(os.Getenv("PFCLUB_RELEASE_KEYS")); err != nil {
		return nil, fmt.Errorf("PFCLUB_RELEASE_KEYS: %w", err)
	}
	return c, nil
}

// origins are the site's own, and in the dev mode those of the Vite server.
func (c *config) origins() ([]string, error) {
	u, err := url.Parse(c.site)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("PFCLUB_SITE_URL: %q is not an address", c.site)
	}
	out := []string{u.Scheme + "://" + u.Host}
	if c.dev {
		for _, o := range []string{"http://localhost:4300", "http://[::1]:4300", "http://127.0.0.1:4300"} {
			if !slices.Contains(out, o) {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

func run(args []string, stderr io.Writer, log *slog.Logger) error {
	fs := flag.NewFlagSet("pfclub", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dev := fs.Bool("dev", os.Getenv("PFCLUB_DEV") == "true", "the dev mode: local data, mails on the standard error, http cookies")
	seed := fs.Bool("seed", false, "with -dev: make demo accounts and data")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *seed && !*dev {
		return errors.New("-seed goes with -dev only")
	}
	c, err := load(*dev, stderr)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if fs.NArg() > 0 {
		switch fs.Arg(0) {
		case "owner":
			return owner(ctx, c, fs.Args()[1:], stderr, log)
		case "backup":
			return backup(ctx, c, fs.Args()[1:], stderr)
		case "account":
			return account(ctx, c, fs.Args()[1:], stderr, log)
		}
		return fmt.Errorf("unknown command %q (owner, account, backup)", fs.Arg(0))
	}
	return serve(ctx, c, *seed, stderr, log)
}

func open(ctx context.Context, c *config, log *slog.Logger) (*club.Service, error) {
	return club.New(ctx, club.Options{Dir: c.data, SiteURL: c.site, Mailer: c.mailer, Log: log, Key: c.key, SignupClosed: c.signupClosed, AuthorsOpen: c.authorsOpen,
		CountsLogs: c.countsLogs, CountsFiles: c.countsFiles, CountsImage: c.countsImage})
}

func owner(ctx context.Context, c *config, args []string, stderr io.Writer, log *slog.Logger) error {
	fs := flag.NewFlagSet("owner", flag.ContinueOnError)
	fs.SetOutput(stderr)
	email := fs.String("email", "", "the address of a verified account")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" {
		return errors.New("owner: -email is needed")
	}
	s, err := open(ctx, c, log)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.GrantOwner(ctx, *email); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%s is an owner. Its next visit to the management asks it to turn TOTP on.\n", *email)
	return nil
}

// account makes a verified account on the server, for the team while the
// sign-up is closed. Its holder then sets a password with « Mot de passe oublié ».
func account(ctx context.Context, c *config, args []string, stderr io.Writer, log *slog.Logger) error {
	fs := flag.NewFlagSet("account", flag.ContinueOnError)
	fs.SetOutput(stderr)
	email := fs.String("email", "", "the account's address, which the operator vouches for")
	name := fs.String("name", "", "its displayed name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" || *name == "" {
		return errors.New("account: -email and -name are needed")
	}
	s, err := open(ctx, c, log)
	if err != nil {
		return err
	}
	defer s.Close()
	created, err := s.MakeAccount(ctx, *email, *name)
	if err != nil {
		return err
	}
	if !created {
		fmt.Fprintf(stderr, "%s has an account already; nothing changed.\n", *email)
		return nil
	}
	fmt.Fprintf(stderr, "account made for %s. Its holder sets a password on the site with « Mot de passe oublié ».\n", *email)
	return nil
}

func backup(ctx context.Context, c *config, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "the copy to write; it must not exist")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("backup: -o is needed")
	}
	if err := club.Backup(ctx, c.data, *out); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "database copied to %s; copy the folder %s as well\n", *out, filepath.Join(c.data, club.FilesDir))
	return nil
}

func serve(ctx context.Context, c *config, seedIt bool, stderr io.Writer, log *slog.Logger) error {
	origins, err := c.origins()
	if err != nil {
		return err
	}
	s, err := open(ctx, c, log)
	if err != nil {
		return err
	}
	defer s.Close()
	subs := submissions.New(s, submissions.Options{Review: review.Options{ResolveHosts: c.resolveHosts}})
	if seedIt {
		if err := seed(ctx, s, subs, stderr); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}
	h := &club.Handler{S: s, Log: log, Origins: origins, TrustProxy: c.behindProxy, Insecure: c.dev}
	handler := h.Routes()
	subs.Routes(h)
	go s.Run(ctx)
	go s.RunCounts(ctx)
	if c.indexURL != "" || c.releaseURL != "" {
		p := &club.Poller{S: s, IndexURL: c.indexURL, Key: c.indexKey, ReleaseURL: c.releaseURL, ReleaseKeys: c.releaseKeys}
		go p.Run(ctx)
	}
	// l'état des services, pour la page /etat/ du site
	wt := &club.Watch{S: s, IndexURL: c.indexURL, Key: c.indexKey, RelayURL: os.Getenv("PFCLUB_WATCH_RELAY"),
		FFmpegWatch: os.Getenv("PFCLUB_WATCH_FFMPEG")}
	go wt.Run(ctx)
	srv := &http.Server{Addr: c.addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute,
		WriteTimeout: 2 * time.Minute, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	log.InfoContext(ctx, "pfclub listening", slog.String("addr", c.addr), slog.String("site", c.site), slog.Bool("dev", c.dev))
	if c.dev {
		fmt.Fprintf(stderr, "pfclub (dev) on http://%s — data in %s, mails below, origins %s\n", c.addr, c.data, strings.Join(origins, " "))
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
