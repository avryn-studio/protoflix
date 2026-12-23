package identity

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/platform/totp"
)

/*
 * Double authentication (ADR 0060): a TOTP code from an authenticator app, never compulsory. A password
 * sign-in of an account that has it turned on opens no session: it gives a challenge, which a right code
 * (or a recovery code) then trades for the session. Unlocking an account remembered on a device does not
 * ask for it, nor do sign-in links and pairings: the device, or the session vouching for it, passed both
 * steps already.
 */

const (
	challengeTTL      = 5 * time.Minute
	challengeTries    = 5
	maxChallenges     = 1024
	recoveryCodeCount = 10
)

var (
	ErrSecondFactorRequired = &Error{Code: "second_factor_required", Message: "this account asks for the code of its authenticator app"}
	ErrSecondFactorInvalid  = &Error{Code: "second_factor_invalid", Message: "this code is wrong or already used"}
	ErrSecondFactorExpired  = &Error{Code: "second_factor_expired", Message: "too long or too many tries: sign in with the password again"}
	ErrSecondFactorOn       = &Error{Code: "second_factor_enabled", Message: "double authentication is already on: turn it off first"}
	ErrSecondFactorOwn      = &Error{Code: "forbidden", Message: "turn your own double authentication off from your account page, with your password"}
	ErrSecondFactorOff      = &Error{Code: "second_factor_not_enabled", Message: "double authentication is not on for this account"}
)

// SecondFactorChallenge is what a password sign-in gives instead of a session when the account asks for
// a code. It is returned as an error: no session is open yet.
type SecondFactorChallenge struct {
	Token     string
	ExpiresAt time.Time
}

func (c *SecondFactorChallenge) Error() string { return ErrSecondFactorRequired.Message }

// Unwrap lets errors.Is(err, ErrSecondFactorRequired) say what it is.
func (c *SecondFactorChallenge) Unwrap() error { return ErrSecondFactorRequired }

// SecondFactorEnrollment is the secret to give an authenticator app: typed, or read from a QR code.
type SecondFactorEnrollment struct {
	Secret string
	URI    string
}

type challenge struct {
	account id.ID
	changed time.Time // the password it was given for: a new one voids it
	device  DeviceInfo
	expires time.Time
	tries   int
}

type challengeBook struct {
	mu     sync.Mutex
	byHash map[string]*challenge
}

func (b *challengeBook) prune(now time.Time) {
	for h, c := range b.byHash {
		if now.After(c.expires) {
			delete(b.byHash, h)
		}
	}
}

// secondFactorOn says whether the account asks for a code.
func (s *Service) secondFactorOn(ctx context.Context, account id.ID) (bool, error) {
	f, err := s.store.GetSecondFactor(ctx, account)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if errors.Is(err, secretbox.ErrUnreadable) {
		return false, ErrSecondFactorUnreadable
	}
	return err == nil && f.Enabled, err
}

// newChallenge holds a sign-in that passed the password, for the code to finish.
func (s *Service) newChallenge(acc Account, dev DeviceInfo, now time.Time) error {
	b := &s.challenges
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.byHash == nil {
		b.byHash = map[string]*challenge{}
	}
	b.prune(now)
	if len(b.byHash) >= maxChallenges {
		return rateLimited(time.Minute)
	}
	token, hash := newSecret(32)
	c := &challenge{account: acc.ID, changed: acc.PasswordChangedAt, device: dev, expires: now.Add(challengeTTL)}
	b.byHash[string(hash)] = c
	return &SecondFactorChallenge{Token: token, ExpiresAt: c.expires}
}

// CompleteSecondFactor trades a challenge and a code (from the app, or a recovery code) for the session.
// Five wrong codes end the challenge; wrong codes also count against the address and the account.
func (s *Service) CompleteSecondFactor(ctx context.Context, token, code, deviceSecret string, meta RequestMeta) (SessionGrant, error) {
	now := s.clock()
	b := &s.challenges
	b.mu.Lock()
	b.prune(now)
	var c *challenge
	hash := ""
	if len(token) <= maxSecretLen {
		hash = string(hashSecret(token))
		c = b.byHash[hash]
	}
	if c == nil {
		b.mu.Unlock()
		// Forged challenges are guesses too.
		if wait := s.throttle.Allow(ipKey(meta)); wait > 0 {
			return SessionGrant{}, rateLimited(wait)
		}
		s.fail(ctx, "second_factor", ipKey(meta))
		return SessionGrant{}, ErrSecondFactorExpired
	}
	account, changed, dev := c.account, c.changed, c.device
	b.mu.Unlock()

	place, _, err := s.placeKey(ctx, deviceSecret, account, meta)
	if err != nil {
		return SessionGrant{}, err
	}
	keys := []string{place, "2fa:" + account.String()}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return SessionGrant{}, rateLimited(wait)
	}
	defer release()

	acc, err := s.store.GetAccount(ctx, account)
	if err != nil {
		return SessionGrant{}, err
	}
	if acc.State != StateActive || !acc.PasswordChangedAt.Equal(changed) {
		s.dropChallenge(hash)
		return SessionGrant{}, ErrSecondFactorExpired
	}
	pol, err := s.store.GetPolicy(ctx, acc.ID)
	if err != nil {
		return SessionGrant{}, err
	}
	if meta.Network == NetworkRemote && !pol.RemoteAccess {
		return SessionGrant{}, ErrRemoteAccessDenied
	}

	var grant SessionGrant
	usedRecovery := false
	err = s.store.Atomic(ctx, func(st Store) error {
		f, err := st.GetSecondFactor(ctx, acc.ID)
		if errors.Is(err, ErrNotFound) || (err == nil && !f.Enabled) {
			return ErrSecondFactorExpired // turned off meanwhile: the password alone signs in now
		}
		if err != nil {
			return err
		}
		cleaned := totp.Clean(code)
		if step := totp.Match(f.Secret, cleaned, now, f.LastStep); step != 0 {
			f.LastStep = step
		} else if r := totp.NormalizeRecovery(cleaned); r != "" && slices.Contains(f.Recovery, r) {
			f.Recovery = slices.DeleteFunc(f.Recovery, func(x string) bool { return x == r })
			usedRecovery = true
		} else {
			return ErrSecondFactorInvalid
		}
		if err := st.PutSecondFactor(ctx, acc.ID, f, now); err != nil {
			return err
		}
		if usedRecovery {
			if err := st.Audit(ctx, AuditEvent{At: now, Actor: &acc.ID, Action: "account.recovery_code_used", TargetType: "account", TargetID: &acc.ID,
				Details: map[string]any{"left": len(f.Recovery)}}); err != nil {
				return err
			}
		}
		grant, err = s.openSession(ctx, st, acc, pol, dev, deviceSecret, meta, now, true)
		return err
	})
	switch {
	case errors.Is(err, ErrSecondFactorInvalid):
		s.fail(ctx, "second_factor", keys...)
		b.mu.Lock()
		if c := b.byHash[hash]; c != nil {
			if c.tries++; c.tries >= challengeTries {
				delete(b.byHash, hash)
				b.mu.Unlock()
				return SessionGrant{}, ErrSecondFactorExpired
			}
		}
		b.mu.Unlock()
		return SessionGrant{}, err
	case err != nil:
		if errors.Is(err, ErrSecondFactorExpired) {
			s.dropChallenge(hash)
		}
		return SessionGrant{}, err
	}
	s.dropChallenge(hash)
	s.throttle.Succeed(keys[1:]...) // the address keeps its failures, as on a sign-in
	return grant, nil
}

func (s *Service) dropChallenge(hash string) {
	s.challenges.mu.Lock()
	delete(s.challenges.byHash, hash)
	s.challenges.mu.Unlock()
}

// confirmOwnPassword is checkOwnPassword for a request older clients send without a password: they are told so.
func (s *Service) confirmOwnPassword(ctx context.Context, p Principal, password string) error {
	if password == "" && !p.QuickUnlocked {
		return ErrPasswordAgain
	}
	return s.checkOwnPassword(ctx, p, password)
}

// checkOwnPassword is the password asked before changing one's double authentication.
func (s *Service) checkOwnPassword(ctx context.Context, p Principal, password string) error {
	if p.QuickUnlocked {
		return ErrPasswordFirst
	}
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
	return nil
}

// StartSecondFactor draws a new secret for the caller, not yet on: a first right code turns it on.
func (s *Service) StartSecondFactor(ctx context.Context, p Principal, password string) (SecondFactorEnrollment, error) {
	if err := s.checkOwnPassword(ctx, p, password); err != nil {
		return SecondFactorEnrollment{}, err
	}
	acc, err := s.store.GetAccount(ctx, p.AccountID)
	if err != nil {
		return SecondFactorEnrollment{}, err
	}
	secret := totp.NewSecret()
	err = s.store.Atomic(ctx, func(st Store) error {
		f, err := st.GetSecondFactor(ctx, p.AccountID)
		switch {
		case err == nil && f.Enabled:
			return ErrSecondFactorOn
		case err != nil && !errors.Is(err, ErrNotFound):
			return err
		}
		// A secret left from an earlier start is replaced: only the last QR code shown works.
		if err := st.DeleteSecondFactor(ctx, p.AccountID); err != nil {
			return err
		}
		return st.PutSecondFactor(ctx, p.AccountID, SecondFactor{Secret: secret}, s.clock())
	})
	if err != nil {
		return SecondFactorEnrollment{}, err
	}
	return SecondFactorEnrollment{Secret: totp.Encode(secret), URI: totp.URI(acc.Email, secret)}, nil
}

func newRecoveryCodes() (shown, kept []string) {
	for range recoveryCodeCount {
		c := totp.NewRecoveryCode()
		shown, kept = append(shown, c), append(kept, totp.NormalizeRecovery(c))
	}
	return shown, kept
}

// ConfirmSecondFactor turns the double authentication on with a first right code, and gives the
// recovery codes, shown this once.
func (s *Service) ConfirmSecondFactor(ctx context.Context, p Principal, code string) ([]string, error) {
	if p.QuickUnlocked {
		return nil, ErrPasswordFirst
	}
	keys := []string{"2fa:" + p.AccountID.String()}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return nil, rateLimited(wait)
	}
	defer release()
	now := s.clock()
	shown, kept := newRecoveryCodes()
	err := s.store.Atomic(ctx, func(st Store) error {
		f, err := st.GetSecondFactor(ctx, p.AccountID)
		if errors.Is(err, ErrNotFound) {
			return ErrSecondFactorOff
		}
		if err != nil {
			return err
		}
		if f.Enabled {
			return ErrSecondFactorOn
		}
		step := totp.Match(f.Secret, totp.Clean(code), now, 0)
		if step == 0 {
			return ErrSecondFactorInvalid
		}
		f.LastStep, f.Enabled, f.Recovery = step, true, kept
		if err := st.PutSecondFactor(ctx, p.AccountID, f, now); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.second_factor_enabled", TargetType: "account", TargetID: &p.AccountID})
	})
	if errors.Is(err, ErrSecondFactorInvalid) {
		s.fail(ctx, "second_factor", keys...)
	}
	if err != nil {
		return nil, err
	}
	s.throttle.Succeed(keys...)
	return shown, nil
}

// NewRecoveryCodes replaces the caller's recovery codes, the old ones void.
func (s *Service) NewRecoveryCodes(ctx context.Context, p Principal, password string) ([]string, error) {
	if err := s.checkOwnPassword(ctx, p, password); err != nil {
		return nil, err
	}
	shown, kept := newRecoveryCodes()
	now := s.clock()
	err := s.store.Atomic(ctx, func(st Store) error {
		f, err := st.GetSecondFactor(ctx, p.AccountID)
		if errors.Is(err, ErrNotFound) || (err == nil && !f.Enabled) {
			return ErrSecondFactorOff
		}
		if err != nil {
			return err
		}
		f.Recovery = kept
		if err := st.PutSecondFactor(ctx, p.AccountID, f, now); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.recovery_codes_renewed", TargetType: "account", TargetID: &p.AccountID})
	})
	if err != nil {
		return nil, err
	}
	return shown, nil
}

// DisableSecondFactor turns the caller's double authentication off, with the password.
func (s *Service) DisableSecondFactor(ctx context.Context, p Principal, password string) error {
	if err := s.checkOwnPassword(ctx, p, password); err != nil {
		return err
	}
	return s.removeSecondFactor(ctx, p, p.AccountID)
}

// DisableSecondFactorOf is for a member who lost their phone and their recovery codes: an
// administrator turns it off; on another administrator, only the owner may (audit V1, 1.1).
func (s *Service) DisableSecondFactorOf(ctx context.Context, p Principal, target id.ID) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	if target == p.AccountID {
		// Their own asks for the password, or a stolen session would do without it.
		return ErrSecondFactorOwn
	}
	acc, err := s.store.GetAccount(ctx, target)
	if err != nil {
		return err
	}
	if err := ownerOnlyForAdmins(ctx, s.store, p, acc); err != nil {
		return err
	}
	return s.removeSecondFactor(ctx, p, target)
}

func (s *Service) removeSecondFactor(ctx context.Context, p Principal, target id.ID) error {
	now := s.clock()
	return s.store.Atomic(ctx, func(st Store) error {
		f, err := st.GetSecondFactor(ctx, target)
		if errors.Is(err, ErrNotFound) || (err == nil && !f.Enabled) {
			return ErrSecondFactorOff
		}
		if err != nil && !errors.Is(err, secretbox.ErrUnreadable) { // unreadable: all the more to remove
			return err
		}
		if err := st.DeleteSecondFactor(ctx, target); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.second_factor_disabled", TargetType: "account", TargetID: &target})
	})
}

// HasSecondFactor says whether an account asks for a code (for /me and the accounts list). One that
// cannot be read counts: it holds the sign-in back, and the page that can turn it off must open.
func (s *Service) HasSecondFactor(ctx context.Context, account id.ID) (bool, error) {
	on, err := s.secondFactorOn(ctx, account)
	if errors.Is(err, ErrSecondFactorUnreadable) {
		return true, nil
	}
	return on, err
}
