package identity

import (
	"context"
	"errors"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

/*
 * Signing in a phone by a QR code. Someone signed in on the web asks for a link; the web draws it, with
 * the server's address, as a QR code; the phone scans it and trades the token for its own session. The
 * reverse of pairing: the secret is shown by the signed-in side, so whoever reads it takes the account.
 * Hence a short life, one use, and a few links per account. Kept in memory, like pairings; a spent or
 * expired link is remembered a while longer so both sides can say why it no longer works.
 */

const (
	signInLinkTTL = 2 * time.Minute
	// How long a spent or expired link is still told apart from a token that never existed.
	signInLinkMemory    = time.Hour
	maxSignInLinks      = 1024
	maxSignInLinksOwned = 4
)

// Errors of a link that no longer works.
var (
	ErrSignInLinkExpired = &Error{Code: "sign_in_link_expired", Message: "this QR code has expired, show a new one"}
	// ErrVouchEnded: the session that gave the code or the link is signed out, or the password changed.
	ErrVouchEnded     = &Error{Code: "sign_in_link_expired", Message: "this account was signed out since: start again"}
	ErrSignInLinkUsed = &Error{Code: "sign_in_link_used", Message: "this QR code has already been used, show a new one"}
)

// SignInLink is what the web shows. Token is the secret drawn in the QR code; ID only names it.
type SignInLink struct {
	ID        id.ID
	Token     string
	ExpiresAt time.Time
}

// SignInLinkState is what the web asks while it shows a link.
type SignInLinkState struct {
	State      string // pending, used, expired
	DeviceName string // the device that used it
	ExpiresAt  time.Time
}

type signInLink struct {
	id       id.ID
	hash     string
	account  id.ID
	created  time.Time
	expires  time.Time
	usedBy   string
	used     bool
	forgetAt time.Time
	by       voucher
}

// voucher is the session that hands the account over to another device. What it handed over ends with
// it: signed out, its device removed, the password changed since, it opens nothing more. Otherwise a
// stolen session would leave a way back behind it (audit 2026-12).
type voucher struct {
	session id.ID
	changed time.Time // the account's password then
	// quick: opened by quick code, which passes on no more than it holds.
	quick bool
}

func (s *Service) vouch(ctx context.Context, p Principal) (voucher, error) {
	acc, err := s.store.GetAccount(ctx, p.AccountID)
	return voucher{session: p.SessionID, changed: acc.PasswordChangedAt, quick: p.QuickUnlocked}, err
}

type signInLinkBook struct {
	mu     sync.Mutex
	byHash map[string]*signInLink
	byID   map[id.ID]*signInLink
}

func (b *signInLinkBook) prune(now time.Time) {
	for h, l := range b.byHash {
		if now.After(l.forgetAt) {
			delete(b.byHash, h)
			delete(b.byID, l.id)
		}
	}
}

// CreateSignInLink gives the signed-in account a link for a phone. The oldest of its links still
// waiting is withdrawn past a few: two tabs open may each show one, not a hundred.
func (s *Service) CreateSignInLink(ctx context.Context, p Principal) (SignInLink, error) {
	by, err := s.vouch(ctx, p)
	if err != nil {
		return SignInLink{}, err
	}
	now := s.clock()
	b := &s.signInLinks
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.byHash == nil {
		b.byHash, b.byID = map[string]*signInLink{}, map[id.ID]*signInLink{}
	}
	b.prune(now)
	var waiting []*signInLink
	for _, l := range b.byHash {
		if l.account == p.AccountID && !l.used && now.Before(l.expires) {
			waiting = append(waiting, l)
		}
	}
	for len(waiting) >= maxSignInLinksOwned {
		oldest := 0
		for i, l := range waiting {
			if l.created.Before(waiting[oldest].created) {
				oldest = i
			}
		}
		l := waiting[oldest]
		delete(b.byHash, l.hash)
		delete(b.byID, l.id)
		waiting = append(waiting[:oldest], waiting[oldest+1:]...)
	}
	if len(b.byHash) >= maxSignInLinks {
		return SignInLink{}, rateLimited(time.Minute)
	}
	token, hash := newSecret(32)
	l := &signInLink{id: id.New(), hash: string(hash), account: p.AccountID, created: now, expires: now.Add(signInLinkTTL), by: by}
	l.forgetAt = l.expires.Add(signInLinkMemory)
	b.byHash[l.hash], b.byID[l.id] = l, l
	return SignInLink{ID: l.id, Token: token, ExpiresAt: l.expires}, nil
}

// SignInLinkState says whether the account's link is still waiting, or which device used it.
func (s *Service) SignInLinkState(ctx context.Context, p Principal, linkID id.ID) (SignInLinkState, error) {
	now := s.clock()
	b := &s.signInLinks
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune(now)
	l := b.byID[linkID]
	if l == nil || l.account != p.AccountID {
		return SignInLinkState{}, ErrNotFound
	}
	st := SignInLinkState{State: "pending", ExpiresAt: l.expires}
	switch {
	case l.used:
		st.State, st.DeviceName = "used", l.usedBy
	case !now.Before(l.expires):
		st.State = "expired"
	}
	return st, nil
}

// RedeemSignInLink trades a scanned token for a session on the phone that scanned it. Unknown
// tokens count against the address, like wrong passwords.
func (s *Service) RedeemSignInLink(ctx context.Context, token string, dev DeviceInfo, deviceSecret string, meta RequestMeta) (SessionGrant, error) {
	if err := validateDevice(&dev); err != nil {
		return SessionGrant{}, err
	}
	keys := []string{ipKey(meta)}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return SessionGrant{}, rateLimited(wait)
	}
	defer release()
	now := s.clock()
	b := &s.signInLinks
	b.mu.Lock()
	b.prune(now)
	var found *signInLink
	if len(token) <= maxSecretLen {
		found = b.byHash[string(hashSecret(token))]
	}
	switch {
	case found == nil:
		b.mu.Unlock()
		s.fail(ctx, "sign_in_link", keys...)
		return SessionGrant{}, ErrSignInLinkExpired // forgotten long ago, or never given: the same advice
	case found.used:
		b.mu.Unlock()
		return SessionGrant{}, ErrSignInLinkUsed
	case !now.Before(found.expires):
		b.mu.Unlock()
		return SessionGrant{}, ErrSignInLinkExpired
	}
	// Spent before the session opens: a second scan racing this one must not get one too.
	found.used, found.usedBy = true, dev.Name
	account, by := found.account, found.by
	b.mu.Unlock()

	grant, err := s.deviceSession(ctx, account, by, dev, deviceSecret, meta, now)
	if err != nil {
		// Refused (account disabled, outside the home network…): the link is not given back, as it was
		// shown to someone; the web shows a new one.
		return SessionGrant{}, err
	}
	return grant, nil
}

// deviceSession opens a session for a device that proved itself another way than a password: a
// pairing code, a sign-in link. The account must still be active and allowed from where it asks.
// by.quick: the session that vouched for the device was opened by quick code; the new one is marked
// the same, or four digits seen over a shoulder would give full administration elsewhere.
func (s *Service) deviceSession(ctx context.Context, accountID id.ID, by voucher, dev DeviceInfo, deviceSecret string, meta RequestMeta, now time.Time) (SessionGrant, error) {
	acc, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return SessionGrant{}, err
	}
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
	var grant SessionGrant
	err = s.store.Atomic(ctx, func(st Store) error {
		// Read again here: a change of password racing this one must win. A locked session still vouches,
		// its account being only closed on that screen.
		cur, e := st.GetAccount(ctx, acc.ID)
		if e != nil {
			return e
		}
		state, e := st.SessionStateOf(ctx, by.session)
		if e != nil && !errors.Is(e, ErrNotFound) {
			return e
		}
		if e != nil || state == SessionRevoked || !cur.PasswordChangedAt.Equal(by.changed) {
			return ErrVouchEnded
		}
		if grant, e = s.openSession(ctx, st, acc, pol, dev, deviceSecret, meta, now, false); e != nil || !by.quick {
			return e
		}
		grant.QuickUnlocked = true
		return st.SetSessionQuickUnlocked(ctx, grant.sessionID, true)
	})
	if errors.Is(err, ErrNotFound) {
		return SessionGrant{}, err
	}
	return grant, err
}
