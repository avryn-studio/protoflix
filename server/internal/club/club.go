// Package club is the service of the protoflix.club site (ADR 0045): accounts by
// address and password, with a link by mail as a fallback and TOTP, the members'
// follows, ratings and reports, and the team's roles over permissions fixed in
// this code. The submissions of the community catalogue (package submissions)
// rest on its accounts.
//
// Its state is one SQLite file, with its migrations embedded, and the folder of
// files received. It holds no signing key.
package club

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/sqlitedb"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Lifetimes and limits (ADR 0045).
const (
	sessionLife      = 30 * 24 * time.Hour
	sessionIdle      = 7 * 24 * time.Hour
	staffSessionLife = 12 * time.Hour
	confirmLife      = 10 * time.Minute
	linkLife         = 15 * time.Minute
	verifyLife       = 24 * time.Hour
	challengeLife    = 5 * time.Minute
	unverifiedLife   = 24 * time.Hour
	auditLife        = 365 * 24 * time.Hour
	maxTokenDays     = 365

	maxSignupsPerIPDay    = 20
	maxLinksPerHour       = 5
	maxFailuresPerAccount = 10
	// maxFailuresAllNets: an account's failures from every network together. Far above what its
	// owner makes: a stranger can no longer lock it with 10 tries, only with many networks (audit V1, 9.1).
	maxFailuresAllNets     = 100
	maxFailuresPerIP       = 30
	failureWindow          = 15 * time.Minute
	maxReportsPerDay       = 10
	maxRatingsPerDay       = 30
	maxChallengeAttempts   = 5
	minPassword            = 8
	maxPassword            = 256
	maxRatingText          = 1000
	maxReportText          = 4000
	maxReportMessages      = 100
	recoveryCodes          = 10
	accountsPerPage        = 50
	auditPerPage           = 100
	DB                     = "club.db"
	FilesDir               = "files"
	defaultHashConcurrency = 2
)

// Mailer sends a plain-text message.
type Mailer interface {
	Send(to, subject, body string) error
}

// Options of the service.
type Options struct {
	Dir     string // its data: club.db and files/
	SiteURL string // the site's address, the base of the links in the mails
	Mailer  Mailer
	Log     *slog.Logger
	Now     func() time.Time
	// Key seals the TOTP secrets and keys the MACs of the service: 32 bytes,
	// read from a file.
	Key []byte
	// Hasher hashes the passwords; nil for identity.DefaultArgon2.
	Hasher *identity.Hasher
	// SignupClosed keeps the sign-up shut: the service is for the team only, its
	// accounts made on the server (pfclub account), until the legal texts are
	// reviewed (ADR 0045).
	SignupClosed bool
	// AuthorsOpen lets any checked account become an author. Off, only the
	// team (and the authors already made) may: third-party modules open with
	// ProtoFlix 2.0, and the site only offers it to the team until then.
	AuthorsOpen bool
	// CountsLogs are Caddy's logs without addresses that the download and
	// install counters read (counts.go); none turns the counters off.
	CountsLogs []string
	// CountsFiles maps the address of the counted files to the folder that
	// holds them ("/stable/" → "/srv/protoflix-updates/stable/"): a download
	// counts only when every byte of the file left. None: not checked.
	CountsFiles map[string]string
	// CountsImage is the registry's folder of index manifests, one file per
	// tag ("/srv/protoflix-updates/v2/protoflix/manifests/index"), the
	// machines' manifests beside it in ../image: an image download counts
	// under its version and architecture, a first installation by its base
	// layer. None: images are not counted.
	CountsImage string
}

// Service is safe for concurrent use.
type Service struct {
	o      Options
	db     *sqlitedb.DB
	lock   *sqlitedb.InstanceLock
	hasher *identity.Hasher
	aead   cipher.AEAD
	macKey []byte
	dummy  string // a hash to verify against when there is no account
	lim    *limiter
	mailWG sync.WaitGroup

	mu       sync.Mutex
	onDelete []func(ctx context.Context, accountID string)
	// manifestWarned: when the owners last heard of the release manifest (poll.go)
	manifestWarned time.Time
	// catalog: the official module index, verified by Watch (catalog.go)
	catalog atomic.Pointer[Catalog]
	// counts: how the last reading of the counting logs went (counts.go)
	counts countsState
	images struct {
		mu sync.Mutex
		m  images // what the registry's files say (imageMap)
	}
}

// Error is a refusal the site shows: a code for the page, a message in French.
type Error struct {
	Status int
	Code   string
	Text   string
}

func (e *Error) Error() string { return e.Text }

// Refuse makes an Error.
func Refuse(status int, code, format string, a ...any) *Error {
	return &Error{Status: status, Code: code, Text: fmt.Sprintf(format, a...)}
}

var (
	errSignedOut   = Refuse(401, "signed_out", "Connectez-vous d'abord.")
	errCredentials = Refuse(401, "credentials", "Adresse ou mot de passe incorrect.")
	errLink        = Refuse(400, "link", "Ce lien n'est plus valable : demandez-en un autre.")
	errRateLimited = Refuse(429, "rate_limited", "Trop de demandes : réessayez plus tard.")
	errNotFound    = Refuse(404, "not_found", "Introuvable.")
)

// ReadKey reads the service's key from a file: 32 bytes, raw, in hex or in base64.
func ReadKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) == 32 {
		return b, nil
	}
	s := strings.TrimSpace(string(b))
	if k, err := hex.DecodeString(s); err == nil && len(k) == 32 {
		return k, nil
	}
	if k, err := base64.StdEncoding.DecodeString(s); err == nil && len(k) == 32 {
		return k, nil
	}
	return nil, fmt.Errorf("club: %s does not hold a key of 32 bytes (openssl rand -hex 32)", path)
}

// New opens the service's database, migrating it, and starts its housekeeping.
// Close stops it.
func New(ctx context.Context, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if len(o.Key) != 32 {
		return nil, errors.New("club: the key has 32 bytes")
	}
	if o.Mailer == nil {
		return nil, errors.New("club: a mailer is needed")
	}
	if err := os.MkdirAll(filepath.Join(o.Dir, FilesDir), 0o700); err != nil {
		return nil, err
	}
	lock, err := sqlitedb.AcquireInstanceLock(ctx, o.Dir)
	if err != nil {
		return nil, err
	}
	s := &Service{o: o, lock: lock, hasher: o.Hasher, lim: newLimiter()}
	if s.hasher == nil {
		s.hasher = identity.NewHasher(identity.DefaultArgon2, defaultHashConcurrency)
	}
	block, _ := aes.NewCipher(o.Key)
	s.aead, _ = cipher.NewGCM(block)
	s.macKey = o.Key
	if err := s.open(ctx); err != nil {
		_ = lock.Release()
		return nil, err
	}
	if s.dummy, err = s.hasher.Hash(ctx, randomToken()); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Service) open(ctx context.Context) error {
	path := filepath.Join(s.o.Dir, DB)
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	m, err := sqlitedb.NewMigrator(path, sub, nil)
	if err != nil {
		return err
	}
	_, err = m.Up(ctx)
	_ = m.Close()
	if err != nil {
		return fmt.Errorf("club: migrations: %w", err)
	}
	s.db, err = sqlitedb.Open(ctx, path, sqlitedb.Options{Readers: 4})
	return err
}

// Close waits for the mails being sent and closes the database.
func (s *Service) Close() {
	s.mailWG.Wait()
	if s.db != nil {
		_ = s.db.Close()
	}
	_ = s.lock.Release()
}

// Backup writes a consistent copy of the database of a data folder to dest, which
// must not exist. The files folder is copied apart.
func Backup(ctx context.Context, dir, dest string) error {
	return sqlitedb.Backup(ctx, filepath.Join(dir, DB), dest)
}

// DB is the service's database, which the submissions share.
func (s *Service) DB() *sqlitedb.DB { return s.db }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.o.Now() }

// Dir is the service's data folder.
func (s *Service) Dir() string { return s.o.Dir }

// Link builds an address of the site.
func (s *Service) Link(pathAndQuery string) string {
	return strings.TrimRight(s.o.SiteURL, "/") + pathAndQuery
}

// OnAccountDelete adds a step to the deletion of an account, run before its rows
// go: the submissions remove their files.
func (s *Service) OnAccountDelete(fn func(ctx context.Context, accountID string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onDelete = append(s.onDelete, fn)
}

// Mail sends a message in the background: a request never waits for the mail
// server, and never takes longer because an address exists.
func (s *Service) Mail(to, subject, body string) {
	s.mailWG.Add(1)
	go func() {
		defer s.mailWG.Done()
		if err := s.o.Mailer.Send(to, subject, body); err != nil {
			s.o.Log.Error("club: mail", slog.String("subject", subject), slog.Any("error", err))
		}
	}()
}

// WaitMail waits for the mails being sent. For tests and the end.
func (s *Service) WaitMail() { s.mailWG.Wait() }

const signature = "\n-- \nProtoFlix — protoflix.club\n"

// Run does the housekeeping until ctx ends: expired links, sessions and
// challenges, addresses never verified, and the journal older than a year.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		if err := s.Housekeep(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.ErrorContext(ctx, "club: housekeeping", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Housekeep forgets what has expired.
func (s *Service) Housekeep(ctx context.Context) error {
	now := s.o.Now()
	n := ms(now)
	s.lim.prune(now)
	// Accounts never verified go with their rows; their deletion hooks run too.
	ids, err := s.strings(ctx, `SELECT id FROM accounts WHERE email_verified = 0 AND created_at < ?`, ms(now.Add(-unverifiedLife)))
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.deleteAccount(ctx, id); err != nil {
			return err
		}
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`DELETE FROM links WHERE expires_at < ?`, []any{n}},
			{`DELETE FROM challenges WHERE expires_at < ?`, []any{n}},
			{`DELETE FROM sessions WHERE created_at < ? OR last_seen < ?`, []any{ms(now.Add(-sessionLife)), ms(now.Add(-sessionIdle))}},
			// An expired token stays listed a month, so its owner sees why it fails.
			{`DELETE FROM api_tokens WHERE expires_at < ?`, []any{ms(now.Add(-30 * 24 * time.Hour))}},
			{`DELETE FROM audit WHERE at < ?`, []any{ms(now.Add(-auditLife))}},
			{`DELETE FROM service_events WHERE at < ?`, []any{ms(now.Add(-90 * 24 * time.Hour))}},
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return s.forgetErrorReports(ctx, tx, now)
	})
}

// ----- small helpers -----

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func timePtr(v int64) *time.Time {
	if v == 0 {
		return nil
	}
	t := fromMS(v)
	return &t
}

func newID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// randomToken is 32 random bytes, for a cookie, a link or a challenge.
func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// mac keys a value with a key derived from the service's key for one use.
func (s *Service) mac(use, v string) []byte {
	k := hmac.New(sha256.New, s.macKey)
	k.Write([]byte(use))
	m := hmac.New(sha256.New, k.Sum(nil))
	m.Write([]byte(v))
	return m.Sum(nil)
}

func (s *Service) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) count(ctx context.Context, q string, args ...any) (int, error) {
	var n int
	err := s.db.Reader().QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

// Get and set small values of the service.
func (s *Service) getKV(ctx context.Context, key string) string {
	var v string
	_ = s.db.Reader().QueryRowContext(ctx, `SELECT value FROM kv WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Service) setKV(ctx context.Context, key, value string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
		return err
	})
}
