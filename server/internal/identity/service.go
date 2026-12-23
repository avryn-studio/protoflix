package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

// Config holds the identity rules that an operator may tune.
type Config struct {
	SessionIdle          time.Duration // sliding expiry; default 30 days
	SessionAbsolute      time.Duration // hard expiry; default 180 days
	InvitationTTL        time.Duration // default 7 days
	MaxQuickCodeFailures int           // default 5
	// TouchEvery limits how often a session's last use is written: every
	// authenticated request must not cost a write on the single writer.
	TouchEvery time.Duration // default 1 minute
}

func (c *Config) defaults() {
	if c.SessionIdle <= 0 {
		c.SessionIdle = 30 * 24 * time.Hour
	}
	if c.SessionAbsolute <= 0 {
		c.SessionAbsolute = 180 * 24 * time.Hour
	}
	if c.InvitationTTL <= 0 {
		c.InvitationTTL = 7 * 24 * time.Hour
	}
	if c.MaxQuickCodeFailures <= 0 {
		c.MaxQuickCodeFailures = 5
	}
	if c.TouchEvery <= 0 {
		c.TouchEvery = time.Minute
	}
}

// Options builds a Service. Zero values select defaults.
type Options struct {
	Config
	Hasher        *Hasher
	Throttle      *Throttle
	Now           func() time.Time
	Logger        *slog.Logger
	MeterProvider metric.MeterProvider
	// SetupToken is required to create the first administrator. Empty: none
	// asked (tests); the server always sets one.
	SetupToken string
	// OnSetup runs once the first administrator exists (the setup code is
	// then of no use: its file goes). Nil: nothing.
	OnSetup func()
	// LibrariesExist validates the library IDs of a policy (they live in
	// another domain). Nil: any library ID is refused.
	LibrariesExist func(ctx context.Context, ids []id.ID) (bool, error)
	// Tickets seals the file tickets. Nil: none is given.
	Tickets *secretbox.Box
}

// Service implements the identity use cases.
type Service struct {
	// cleanup removes what else goes with an account.
	cleanup func(ctx context.Context, accountID id.ID) error
	// policyChanged hears an account's new rights (audit V1, 11.1).
	policyChanged func(ctx context.Context, accountID id.ID)
	// serverRenamed hears the server's new name, given at setup or in the settings (V2, administration).
	serverRenamed func(name string)
	// defaultName is the name of a server nobody named (SetDefaultServerName).
	defaultName func() string
	setupToken  string
	onSetup     func()
	store       Store
	hasher      *Hasher
	throttle    *Throttle
	now         func() time.Time
	cfg         Config
	log         *slog.Logger
	failures    metric.Int64Counter
	libsOK      func(ctx context.Context, ids []id.ID) (bool, error)
	pairings    pairingBook
	signInLinks signInLinkBook
	// challenges: password sign-ins waiting for their second factor (ADR 0060).
	challenges challengeBook
	// localResetFile: where the command writes its code (ADR 0056); an administrator's codes are in the
	// database.
	localResetFile string
	tickets        *secretbox.Box
}

// NewService returns the identity service.
func NewService(store Store, o Options) (*Service, error) {
	o.Config.defaults()
	if o.Hasher == nil {
		o.Hasher = NewHasher(DefaultArgon2, 4)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Throttle == nil {
		o.Throttle = NewThrottle(o.Now)
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.MeterProvider == nil {
		o.MeterProvider = otel.GetMeterProvider()
	}
	failures, err := o.MeterProvider.Meter("protoflix/identity").Int64Counter("protoflix.auth.failures",
		metric.WithDescription("Failed authentication attempts by kind: password, quick_code, invitation, token."))
	if err != nil {
		return nil, err
	}
	return &Service{setupToken: normalizeSetupToken(o.SetupToken), store: store, hasher: o.Hasher, throttle: o.Throttle, now: o.Now, cfg: o.Config,
		log: o.Logger, failures: failures, libsOK: o.LibrariesExist, onSetup: o.OnSetup, tickets: o.Tickets}, nil
}

// clock returns the current time at the millisecond precision of storage.
func (s *Service) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

func (s *Service) fail(ctx context.Context, kind string, keys ...string) {
	s.throttle.Fail(keys...)
	s.failures.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", kind)))
}

// ipKey groups an IPv6 client by its /64: one customer holds all of it.
func ipKey(m RequestMeta) string {
	a := m.ClientIP.Unmap()
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return "ip:" + p.String()
		}
	}
	return "ip:" + a.String()
}

// placeKey is where attempts on an account count. A device where it is still remembered counts for itself:
// somebody mistyping in the next room, or behind the same shared address, does not hold it back. It gains
// nothing to guess with: the key is of this account alone, and only a sign-in to it makes a device known.
// known says whether it is such a device.
func (s *Service) placeKey(ctx context.Context, deviceSecret string, account id.ID, meta RequestMeta) (key string, known bool, err error) {
	dev, err := s.deviceBySecret(ctx, deviceSecret)
	if err == nil {
		_, err = s.store.GetLiveSession(ctx, account, dev.ID)
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrDeviceUnknown) {
		return ipKey(meta), false, nil
	}
	if err != nil {
		return "", false, err
	}
	return deviceKey(account, dev.ID), true, nil
}

func deviceKey(account, device id.ID) string {
	return "device:" + device.String() + "|" + account.String()
}

// ---------- setup, sign-in, sessions ----------

// SetupRequired reports whether no account exists yet.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.store.CountAccounts(ctx)
	return n == 0, err
}

// Setup creates the first administrator. It only works while no account
// exists, and only from the local network: a fresh server reachable from
// the Internet must not be claimable by a stranger. Through the gateway of
// a container, the setup code is enough: the browser of the machine that runs
// Docker comes that way (http://localhost, Docker Desktop), and the code is
// only in the server's data folder and its logs. Without a setup code, the
// gateway stays remote.
func (s *Service) Setup(ctx context.Context, in NewAccount, dev DeviceInfo, deviceSecret string, meta RequestMeta) (SessionGrant, error) {
	if meta.Network != NetworkLocal && !(meta.ContainerGateway && s.setupToken != "") {
		return SessionGrant{}, &Error{Code: ErrRemoteAccessDenied.Code, Message: "the first administrator must be created from the home network"}
	}
	if err := s.checkSetupToken(ctx, in.SetupToken, meta); err != nil {
		return SessionGrant{}, err
	}
	in, err := s.withDefaultLocale(ctx, in)
	if err != nil {
		return SessionGrant{}, err
	}
	serverName := ""
	if in.ServerName != "" {
		if serverName, err = cleanServerName(in.ServerName); err != nil {
			return SessionGrant{}, err
		}
	}
	acc, err := s.validateNewAccount(in, &dev)
	if err != nil {
		return SessionGrant{}, err
	}
	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return SessionGrant{}, err
	}
	acc.Role = RoleAdmin
	var grant SessionGrant
	err = s.store.Atomic(ctx, func(st Store) error {
		n, err := st.CountAccounts(ctx)
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrSetupDone
		}
		now := s.clock()
		if err := st.CreateAccount(ctx, acc, hash, now); err != nil {
			return err
		}
		pol := DefaultPolicy(RoleAdmin)
		if err := st.PutPolicy(ctx, acc.ID, pol, now); err != nil {
			return err
		}
		if err := st.Audit(ctx, AuditEvent{At: now, Actor: &acc.ID, Action: "server.setup", TargetType: "account", TargetID: &acc.ID}); err != nil {
			return err
		}
		if serverName != "" {
			if err := st.PutServerName(ctx, serverName, acc.ID, now); err != nil {
				return err
			}
		}
		acc.CreatedAt, acc.PasswordChangedAt, acc.State = now, now, StateActive
		grant, err = s.openSession(ctx, st, acc, pol, dev, deviceSecret, meta, now, true)
		return err
	})
	if err == nil && s.onSetup != nil {
		s.onSetup()
	}
	if err == nil && serverName != "" && s.serverRenamed != nil {
		s.serverRenamed(serverName)
	}
	return grant, err
}

// checkSetupToken asks for the code shown in the server's logs. It stops what
// the network check cannot: a proxy that hides the client, or a site in the
// visitor's browser reaching a new server of the home.
func (s *Service) checkSetupToken(ctx context.Context, token string, meta RequestMeta) error {
	if s.setupToken == "" {
		return nil
	}
	need, err := s.SetupRequired(ctx)
	if err != nil {
		return err
	}
	if !need {
		return ErrSetupDone
	}
	keys := []string{ipKey(meta)}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return rateLimited(wait)
	}
	defer release()
	if subtle.ConstantTimeCompare([]byte(normalizeSetupToken(token)), []byte(s.setupToken)) != 1 {
		s.fail(ctx, "setup", keys...)
		return ErrSetupToken
	}
	return nil
}

// normalizeSetupToken forgives what copying a code by hand changes.
func normalizeSetupToken(t string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(t))
}

// NewSetupToken returns a code easy to copy by hand: about 39 bits, guesses
// being limited by address.
func NewSetupToken() string {
	const alphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"
	var b strings.Builder
	for i := range 8 {
		if i == 4 {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err) // crypto/rand does not fail on supported systems
		}
		b.WriteByte(alphabet[n.Int64()])
	}
	return b.String()
}

// Login opens a session with an email and a password.
func (s *Service) Login(ctx context.Context, email, password string, dev DeviceInfo, deviceSecret string, meta RequestMeta) (SessionGrant, error) {
	norm, okEmail := normalizeEmail(email)
	// Per address and account, so that guessing from one address blocks that
	// address and not the owner; and a much higher ceiling per account alone,
	// against guessing from many addresses.
	account := []string{"email:" + norm + "|" + meta.ClientIP.String(), "account:" + norm}
	place := ipKey(meta)
	if okEmail && deviceSecret != "" {
		acc, _, err := s.store.GetAccountByEmail(ctx, norm)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return SessionGrant{}, err
		}
		if err == nil {
			key, known, err := s.placeKey(ctx, deviceSecret, acc.ID, meta)
			if err != nil {
				return SessionGrant{}, err
			}
			if known {
				place, account = key, []string{key, "account:" + norm}
			}
		}
	}
	keys := append([]string{place}, account...)
	if place == account[0] {
		keys = account
	}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return SessionGrant{}, rateLimited(wait)
	}
	defer release()
	if err := validateDevice(&dev); err != nil {
		return SessionGrant{}, err
	}
	if !okEmail || len(password) > 1024 {
		if err := s.hasher.burn(ctx); err != nil {
			return SessionGrant{}, err
		}
		s.fail(ctx, "password", keys...)
		return SessionGrant{}, ErrInvalidCredentials
	}
	acc, hash, err := s.store.GetAccountByEmail(ctx, norm)
	if errors.Is(err, ErrNotFound) {
		// same cost as a real check: no account oracle by timing
		if err := s.hasher.burn(ctx); err != nil {
			return SessionGrant{}, err
		}
		s.fail(ctx, "password", keys...)
		return SessionGrant{}, ErrInvalidCredentials
	}
	if err != nil {
		return SessionGrant{}, err
	}
	ok, rehash, err := s.hasher.Verify(ctx, password, hash)
	if err != nil {
		return SessionGrant{}, err
	}
	if !ok {
		s.fail(ctx, "password", keys...)
		return SessionGrant{}, ErrInvalidCredentials
	}
	// The address keeps its failures: signing in to one's own account must
	// not clear the way for guessing other people's passwords.
	s.throttle.Succeed(account...)
	if acc.State != StateActive {
		return SessionGrant{}, &Error{Code: ErrForbidden.Code, Message: "this account is disabled"}
	}
	pol, err := s.store.GetPolicy(ctx, acc.ID)
	if err != nil {
		return SessionGrant{}, err
	}
	if meta.Network == NetworkRemote && !pol.RemoteAccess {
		return SessionGrant{}, ErrRemoteAccessDenied
	}
	// Double authentication (ADR 0060): the password alone opens no session, a challenge waits for the code.
	if on, err := s.secondFactorOn(ctx, acc.ID); err != nil {
		return SessionGrant{}, err
	} else if on {
		return SessionGrant{}, s.newChallenge(acc, dev, s.clock())
	}
	var newHash string
	if rehash {
		if newHash, err = s.hasher.Hash(ctx, password); err != nil {
			return SessionGrant{}, err
		}
	}
	var grant SessionGrant
	err = s.store.Atomic(ctx, func(st Store) error {
		// The password was checked outside this transaction, slowly.
		cur, err := st.GetAccount(ctx, acc.ID)
		if err != nil {
			return err
		}
		if cur.State != StateActive || !cur.PasswordChangedAt.Equal(acc.PasswordChangedAt) {
			return ErrInvalidCredentials
		}
		if newHash != "" {
			if err := st.RehashPassword(ctx, acc.ID, newHash); err != nil {
				return err
			}
		}
		grant, err = s.openSession(ctx, st, acc, pol, dev, deviceSecret, meta, s.clock(), true)
		return err
	})
	return grant, err
}

// openSession registers or reuses the device, creates or re-activates the
// (account, device) session with a fresh token, and locks the other
// accounts active on that device. It must run inside Atomic.
// password: the person typed the account's password on this device (sign-in, setup, invitation, new
// password); a device vouched for by another one (a link, a pairing) did not.
func (s *Service) openSession(ctx context.Context, st Store, acc Account, pol Policy, info DeviceInfo, deviceSecret string, meta RequestMeta, now time.Time, password bool) (SessionGrant, error) {
	grant := SessionGrant{Account: acc, Policy: pol}
	var dev Device
	var err error
	if deviceSecret != "" && len(deviceSecret) <= maxSecretLen {
		dev, err = st.GetDeviceBySecretHash(ctx, hashSecret(deviceSecret))
		if err != nil && !errors.Is(err, ErrNotFound) {
			return grant, err
		}
	}
	if dev.ID == id.Nil {
		secret, secretHash := newSecret(32)
		dev = Device{ID: id.New(), Name: info.Name, Client: info.Client, LastSeenAt: now, LastNetwork: meta.Network}
		if err := st.CreateDevice(ctx, dev, info, secretHash, now); err != nil {
			return grant, err
		}
		grant.DeviceSecret = secret
	} else if err := st.TouchDevice(ctx, dev.ID, info, meta.Network, now); err != nil {
		return grant, err
	}

	token, tokenHash := newSecret(32)
	idle := now.Add(s.cfg.SessionIdle)
	sess, err := st.GetLiveSession(ctx, acc.ID, dev.ID)
	switch {
	case errors.Is(err, ErrNotFound):
		sess = SessionRecord{ID: id.New(), AccountID: acc.ID, DeviceID: dev.ID, State: SessionActive,
			CreatedAt: now, LastUsedAt: now, IdleExpiresAt: idle, AbsoluteExpires: now.Add(s.cfg.SessionAbsolute)}
		if err := st.CreateSession(ctx, sess, tokenHash); err != nil {
			return grant, err
		}
	case err != nil:
		return grant, err
	default:
		if idle.After(sess.AbsoluteExpires) {
			// A password sign-in restarts the absolute lifetime: replace the
			// old session rather than extending it.
			if err := st.SetSessionState(ctx, sess.ID, SessionRevoked); err != nil {
				return grant, err
			}
			sess = SessionRecord{ID: id.New(), AccountID: acc.ID, DeviceID: dev.ID, State: SessionActive,
				CreatedAt: now, LastUsedAt: now, IdleExpiresAt: idle, AbsoluteExpires: now.Add(s.cfg.SessionAbsolute)}
			if err := st.CreateSession(ctx, sess, tokenHash); err != nil {
				return grant, err
			}
		} else if err := st.ActivateSession(ctx, sess.ID, tokenHash, now, idle); err != nil {
			return grant, err
		}
	}
	if err := st.LockOtherSessionsOnDevice(ctx, dev.ID, sess.ID); err != nil {
		return grant, err
	}
	if password {
		if err := st.PasswordProved(ctx, acc.ID, dev.ID, now); err != nil {
			return grant, err
		}
	}
	_, _, qerr := st.GetQuickCode(ctx, acc.ID, dev.ID)
	if qerr != nil && !errors.Is(qerr, ErrNotFound) {
		return grant, qerr
	}
	grant.HasQuickCode = qerr == nil
	grant.Token = token
	grant.ExpiresAt = minTime(idle, sess.AbsoluteExpires)
	grant.sessionID = sess.ID
	return grant, nil
}

// Authenticate resolves a session token into a Principal.
func (s *Service) Authenticate(ctx context.Context, token string, meta RequestMeta) (Principal, error) {
	if token == "" || len(token) > maxSecretLen {
		return Principal{}, ErrUnauthenticated
	}
	return s.authenticateHash(ctx, hashSecret(token), meta)
}

func (s *Service) authenticateHash(ctx context.Context, tokenHash []byte, meta RequestMeta) (Principal, error) {
	sess, acc, err := s.store.GetSessionByTokenHash(ctx, tokenHash)
	if errors.Is(err, ErrNotFound) {
		s.failures.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", "token")))
		return Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return Principal{}, err
	}
	now := s.clock()
	switch {
	case sess.State == SessionRevoked || acc.State != StateActive:
		return Principal{}, ErrUnauthenticated
	case now.After(sess.IdleExpiresAt) || now.After(sess.AbsoluteExpires):
		return Principal{}, ErrSessionExpired
	case sess.State == SessionLocked:
		return Principal{}, ErrSessionLocked
	}
	pol, err := s.store.GetPolicy(ctx, acc.ID)
	if err != nil {
		return Principal{}, err
	}
	if meta.Network == NetworkRemote && !pol.RemoteAccess {
		return Principal{}, ErrRemoteAccessDenied
	}
	if now.Sub(sess.LastUsedAt) >= s.cfg.TouchEvery {
		idle := minTime(now.Add(s.cfg.SessionIdle), sess.AbsoluteExpires)
		if err := s.store.Atomic(ctx, func(st Store) error {
			if err := st.TouchSession(ctx, sess.ID, now, idle); err != nil {
				return err
			}
			return st.SeenDevice(ctx, sess.DeviceID, meta.Network, now)
		}); err != nil {
			// Losing a touch only shortens the sliding window: log, serve.
			s.log.WarnContext(ctx, "session touch failed", slog.Any("error", err))
		}
	}
	return Principal{AccountID: acc.ID, SessionID: sess.ID, DeviceID: sess.DeviceID, Role: acc.Role,
		DisplayName: acc.DisplayName, Policy: pol, Network: meta.Network, QuickUnlocked: sess.QuickUnlocked}, nil
}

// RememberedAccounts lists the accounts remembered on the device holding
// deviceSecret (the shared sign-in screen).
func (s *Service) RememberedAccounts(ctx context.Context, deviceSecret string, meta RequestMeta) ([]RememberedAccount, error) {
	dev, err := s.deviceBySecret(ctx, deviceSecret)
	if err != nil {
		return nil, err
	}
	recs, err := s.store.ListRememberedOnDevice(ctx, dev.ID)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	out := make([]RememberedAccount, 0, len(recs))
	for _, r := range recs {
		if r.AccountState != StateActive || now.After(r.AbsoluteExpires) {
			continue
		}
		methods := []string{"password"}
		if r.HasQuickCode && r.QuickCodeAllowed && (meta.Network == NetworkLocal || r.QuickCodeRemote) {
			if expired, err := s.quickCodeExpired(ctx, r.AccountID, dev.ID, now); err != nil {
				return nil, err
			} else if !expired {
				methods = append(methods, "quick_code")
			}
		}
		out = append(out, RememberedAccount{AccountID: r.AccountID, DisplayName: r.DisplayName, Color: r.Color,
			Role: r.Role, Locked: r.State != SessionActive || now.After(r.IdleExpiresAt), UnlockMethods: methods})
	}
	return out, nil
}

func (s *Service) deviceBySecret(ctx context.Context, secret string) (Device, error) {
	if secret == "" || len(secret) > maxSecretLen {
		return Device{}, ErrDeviceUnknown
	}
	dev, err := s.store.GetDeviceBySecretHash(ctx, hashSecret(secret))
	if errors.Is(err, ErrNotFound) {
		return Device{}, ErrDeviceUnknown
	}
	return dev, err
}

// Unlock re-activates an account remembered on this device, with its
// password or its quick code, and issues a new token.
func (s *Service) Unlock(ctx context.Context, deviceSecret string, accountID id.ID, method, secret string, meta RequestMeta) (SessionGrant, error) {
	dev, err := s.deviceBySecret(ctx, deviceSecret)
	if err != nil {
		return SessionGrant{}, err
	}
	sess, err := s.store.GetLiveSession(ctx, accountID, dev.ID)
	if err != nil {
		return SessionGrant{}, err // ErrNotFound: not remembered here, sign in instead
	}
	acc, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return SessionGrant{}, err
	}
	if acc.State != StateActive {
		return SessionGrant{}, ErrNotFound
	}
	now := s.clock()
	if now.After(sess.AbsoluteExpires) {
		return SessionGrant{}, ErrSessionExpired
	}
	pol, err := s.store.GetPolicy(ctx, accountID)
	if err != nil {
		return SessionGrant{}, err
	}
	keys := []string{deviceKey(accountID, dev.ID)} // remembered here: see placeKey
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return SessionGrant{}, rateLimited(wait)
	}
	defer release()

	switch method {
	case "password":
		hash, err := s.store.PasswordHash(ctx, accountID)
		if err != nil {
			return SessionGrant{}, err
		}
		ok := len(secret) <= 1024
		if ok {
			if ok, _, err = s.hasher.Verify(ctx, secret, hash); err != nil {
				return SessionGrant{}, err
			}
		}
		if !ok {
			s.fail(ctx, "password", keys...)
			return SessionGrant{}, ErrInvalidCredentials
		}
	case "quick_code":
		if !pol.QuickCodeAllowed || (meta.Network != NetworkLocal && !pol.QuickCodeRemote) {
			return SessionGrant{}, ErrQuickCodeNotAllowed
		}
		hash, _, err := s.store.GetQuickCode(ctx, accountID, dev.ID)
		if errors.Is(err, ErrNotFound) {
			return SessionGrant{}, ErrQuickCodeNotAllowed
		}
		if err != nil {
			return SessionGrant{}, err
		}
		if expired, err := s.quickCodeExpired(ctx, accountID, dev.ID, now); err != nil {
			return SessionGrant{}, err
		} else if expired {
			// Long without the password here: the code goes, the password opens the account again.
			if err := s.store.DeleteQuickCode(ctx, accountID, dev.ID); err != nil {
				return SessionGrant{}, err
			}
			return SessionGrant{}, ErrQuickCodeExpired
		}
		// The attempt is counted before the check, durably and atomically: a
		// burst sent at once gets no more tries than a patient guesser.
		tries, err := s.store.FailQuickCode(ctx, accountID, dev.ID, now)
		if errors.Is(err, ErrNotFound) {
			return SessionGrant{}, ErrQuickCodeNotAllowed
		}
		if err != nil {
			return SessionGrant{}, err
		}
		if tries > s.cfg.MaxQuickCodeFailures {
			_ = s.store.DeleteQuickCode(ctx, accountID, dev.ID)
			return SessionGrant{}, ErrQuickCodeLocked
		}
		ok := validQuickCode(secret)
		if ok {
			if ok, _, err = s.hasher.Verify(ctx, secret, hash); err != nil {
				return SessionGrant{}, err
			}
		}
		if !ok {
			s.fail(ctx, "quick_code", keys...)
			if tries >= s.cfg.MaxQuickCodeFailures {
				// The durable counter survives restarts; the code is gone
				// and only the password unlocks this account now.
				if err := s.store.DeleteQuickCode(ctx, accountID, dev.ID); err != nil {
					return SessionGrant{}, err
				}
				return SessionGrant{}, ErrQuickCodeLocked
			}
			return SessionGrant{}, ErrInvalidCredentials
		}
	default:
		return SessionGrant{}, validation{"method": "expected password or quick_code"}.err()
	}

	s.throttle.Succeed(keys...)
	if meta.Network == NetworkRemote && !pol.RemoteAccess {
		return SessionGrant{}, ErrRemoteAccessDenied
	}
	token, tokenHash := newSecret(32)
	idle := minTime(now.Add(s.cfg.SessionIdle), sess.AbsoluteExpires)
	err = s.store.Atomic(ctx, func(st Store) error {
		// The session or account may have been revoked during the slow check.
		cur, err := st.GetAccount(ctx, accountID)
		if err != nil {
			return err
		}
		if cur.State != StateActive {
			return ErrNotFound
		}
		if method == "quick_code" {
			if err := st.ResetQuickCodeFailures(ctx, accountID, dev.ID, now); err != nil {
				return err
			}
		}
		if err := st.ActivateSession(ctx, sess.ID, tokenHash, now, idle); err != nil {
			return err
		}
		if method == "quick_code" {
			if err := st.SetSessionQuickUnlocked(ctx, sess.ID, true); err != nil {
				return err
			}
		} else if err := st.PasswordProved(ctx, accountID, dev.ID, now); err != nil {
			return err
		}
		if err := st.LockOtherSessionsOnDevice(ctx, dev.ID, sess.ID); err != nil {
			return err
		}
		return st.SeenDevice(ctx, dev.ID, meta.Network, now)
	})
	if err != nil {
		return SessionGrant{}, err
	}
	_, _, qerr := s.store.GetQuickCode(ctx, accountID, dev.ID)
	return SessionGrant{Account: acc, Policy: pol, HasQuickCode: qerr == nil, Token: token, ExpiresAt: idle, QuickUnlocked: method == "quick_code"}, nil
}

// Logout locks the current session (the account stays remembered on the
// device) or, with forget, revokes it.
func (s *Service) Logout(ctx context.Context, p Principal, forget bool) error {
	if !forget {
		return s.store.SetSessionState(ctx, p.SessionID, SessionLocked)
	}
	return s.store.Atomic(ctx, func(st Store) error {
		if err := st.SetSessionState(ctx, p.SessionID, SessionRevoked); err != nil {
			return err
		}
		return st.DeleteQuickCode(ctx, p.AccountID, p.DeviceID)
	})
}

// Forget removes an account from the device's remembered list. Anyone
// holding the device may do it (it is their screen); it revokes nothing else.
func (s *Service) Forget(ctx context.Context, deviceSecret string, accountID id.ID) error {
	dev, err := s.deviceBySecret(ctx, deviceSecret)
	if err != nil {
		return err
	}
	return s.store.Atomic(ctx, func(st Store) error {
		ok, err := st.RevokeAccountDeviceSession(ctx, accountID, dev.ID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		return st.DeleteQuickCode(ctx, accountID, dev.ID)
	})
}

// ---------- the caller's own account ----------

// Me returns the caller's account, rights and quick code state on this device.
func (s *Service) Me(ctx context.Context, p Principal) (Account, Policy, bool, error) {
	acc, err := s.store.GetAccount(ctx, p.AccountID)
	if err != nil {
		return Account{}, Policy{}, false, err
	}
	_, _, qerr := s.store.GetQuickCode(ctx, p.AccountID, p.DeviceID)
	if qerr != nil && !errors.Is(qerr, ErrNotFound) {
		return Account{}, Policy{}, false, qerr
	}
	return acc, p.Policy, qerr == nil, nil
}

// ProfileChange holds optional profile fields.
type ProfileChange struct {
	DisplayName, Color, Locale *string
}

// UpdateProfile changes the caller's display name, colour or language.
func (s *Service) UpdateProfile(ctx context.Context, p Principal, ch ProfileChange) (Account, error) {
	acc, err := s.store.GetAccount(ctx, p.AccountID)
	if err != nil {
		return Account{}, err
	}
	v := validation{}
	if ch.DisplayName != nil {
		acc.DisplayName = cleanName(*ch.DisplayName)
		checkDisplayName(v, acc.DisplayName)
	}
	if ch.Color != nil {
		acc.Color = *ch.Color
		checkColor(v, acc.Color)
	}
	if ch.Locale != nil {
		acc.Locale = *ch.Locale
		checkLocale(v, acc.Locale)
	}
	if err := v.err(); err != nil {
		return Account{}, err
	}
	return acc, s.store.UpdateProfile(ctx, acc.ID, acc.DisplayName, acc.Color, acc.Locale, s.clock())
}

// ChangePassword changes the caller's password and signs out every other
// session of the account.
func (s *Service) ChangePassword(ctx context.Context, p Principal, current, next string) error {
	keys := []string{"pw:" + p.AccountID.String()}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return rateLimited(wait)
	}
	defer release()
	hash, err := s.store.PasswordHash(ctx, p.AccountID)
	if err != nil {
		return err
	}
	ok, _, err := s.hasher.Verify(ctx, current, hash)
	if err != nil {
		return err
	}
	if !ok {
		s.fail(ctx, "password", keys...)
		return &Error{Code: ErrInvalidCredentials.Code, Message: "the current password is wrong"}
	}
	acc, err := s.store.GetAccount(ctx, p.AccountID)
	if err != nil {
		return err
	}
	v := validation{}
	checkPassword(v, "new_password", next, acc.Email)
	if err := v.err(); err != nil {
		return err
	}
	newHash, err := s.hasher.Hash(ctx, next)
	if err != nil {
		return err
	}
	s.throttle.Succeed(keys...)
	return s.store.Atomic(ctx, func(st Store) error {
		now := s.clock()
		if err := st.UpdatePassword(ctx, p.AccountID, newHash, now); err != nil {
			return err
		}
		if err := st.RevokeAccountSessions(ctx, p.AccountID, &p.SessionID); err != nil {
			return err
		}
		// Whoever knew a quick code must not keep it.
		if err := st.DeleteAccountQuickCodes(ctx, p.AccountID); err != nil {
			return err
		}
		// Nor a code to choose another password, given before this one.
		if err := st.DeletePasswordResets(ctx, p.AccountID); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.password_changed", TargetType: "account", TargetID: &p.AccountID})
	})
}

// ConfirmPassword gives a session opened by quick code back the rights its
// account has, once the password is entered.
func (s *Service) ConfirmPassword(ctx context.Context, p Principal, password string) error {
	keys := []string{"pw:" + p.AccountID.String()}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return rateLimited(wait)
	}
	defer release()
	hash, err := s.store.PasswordHash(ctx, p.AccountID)
	if err != nil {
		return err
	}
	ok := len(password) <= 1024
	if ok {
		if ok, _, err = s.hasher.Verify(ctx, password, hash); err != nil {
			return err
		}
	}
	if !ok {
		s.fail(ctx, "password", keys...)
		return &Error{Code: ErrInvalidCredentials.Code, Message: "the password is wrong"}
	}
	s.throttle.Succeed(keys...)
	return s.store.Atomic(ctx, func(st Store) error {
		if err := st.SetSessionQuickUnlocked(ctx, p.SessionID, false); err != nil {
			return err
		}
		if err := st.PasswordProved(ctx, p.AccountID, p.DeviceID, s.clock()); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: s.clock(), Actor: &p.AccountID, Action: "account.password_confirmed", TargetType: "account", TargetID: &p.AccountID})
	})
}

// SetQuickCode sets the caller's quick code for the current device.
//
// A session opened by the code itself must give the password first: setting a new code counts as a
// proof by password, and would otherwise make the code last for ever (audit V1, 1.5).
func (s *Service) SetQuickCode(ctx context.Context, p Principal, code string) error {
	if !p.Policy.QuickCodeAllowed {
		return ErrQuickCodeNotAllowed
	}
	if p.QuickUnlocked {
		return ErrPasswordFirst
	}
	if !validQuickCode(code) {
		return validation{"code": "expected 4 digits"}.err()
	}
	hash, err := s.hasher.Hash(ctx, code)
	if err != nil {
		return err
	}
	now := s.clock()
	return s.store.Atomic(ctx, func(st Store) error {
		if err := st.PutQuickCode(ctx, p.AccountID, p.DeviceID, hash, now); err != nil {
			return err
		}
		return st.PasswordProved(ctx, p.AccountID, p.DeviceID, now)
	})
}

// QuickCodeMaxAge: a quick code works only this long after the account last entered its password on
// the device (authn-authz § 3.3).
const QuickCodeMaxAge = 90 * 24 * time.Hour

func (s *Service) quickCodeExpired(ctx context.Context, accountID, deviceID id.ID, now time.Time) (bool, error) {
	at, err := s.store.PasswordProvedAt(ctx, accountID, deviceID)
	if err != nil {
		return false, err
	}
	return at.IsZero() || now.Sub(at) > QuickCodeMaxAge, nil
}

// ClearQuickCode removes the caller's quick code on the current device.
func (s *Service) ClearQuickCode(ctx context.Context, p Principal) error {
	return s.store.DeleteQuickCode(ctx, p.AccountID, p.DeviceID)
}

// MyDevices lists the devices where the caller's account is signed in.
func (s *Service) MyDevices(ctx context.Context, p Principal) ([]Device, error) {
	return s.store.ListDevicesForAccount(ctx, p.AccountID)
}

// RevokeMyDevice signs the caller's account out of one of its devices.
// A device of another account is reported as not found.
func (s *Service) RevokeMyDevice(ctx context.Context, p Principal, deviceID id.ID) error {
	return s.store.Atomic(ctx, func(st Store) error {
		ok, err := st.RevokeAccountDeviceSession(ctx, p.AccountID, deviceID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		return st.DeleteQuickCode(ctx, p.AccountID, deviceID)
	})
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
