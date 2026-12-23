package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
)

/*
 * A way back in after a forgotten password (ADR 0056). There is no email: a code stands for it.
 *
 *   - An administrator asks one for a member, or another administrator, and gives it to them as they like;
 *     the owner's account takes one from the owner only. Kept in the database (its hash), one per account,
 *     for a day: a restart does not lose it (V2, ADR 0056).
 *   - An administrator who forgot their own runs `protoflix account reset-password <email>` on the server:
 *     writing to its data folder proves access to the machine, like the setup code. The command writes the
 *     code's hash to a file there; the server reads it when the code is given. Half an hour.
 *
 * Both codes are redeemed the same way: the new password, then a session. Every other session of the account
 * is closed and its quick codes go, as on a password change.
 */

const (
	// AdminResetTTL is how long a member has to use the code an administrator gave them.
	AdminResetTTL = 24 * time.Hour
	// LocalResetTTL is how long the code of the command lasts: whoever ran it is at the server.
	LocalResetTTL = 30 * time.Minute
	// LocalResetFile is the file, in the data folder, that holds the command's request.
	LocalResetFile = "password-reset"
	// ResetPagePath is the web page a code opens. The code goes after "#": a browser never sends it, so
	// no log keeps it.
	ResetPagePath   = "/mot-de-passe"
	resetCodeGroups = 3
)

// ErrPasswordResetInvalid covers an unknown, used or expired code alike: guessing learns nothing.
var ErrPasswordResetInvalid = &Error{Code: "password_reset_invalid", Message: "this code is no longer valid: ask for a new one"}

// PasswordReset is a code just made. Code is the secret; it is never stored.
type PasswordReset struct {
	Code      string
	ExpiresAt time.Time
}

// PasswordResetInfo is what the page shows before the new password is typed.
type PasswordResetInfo struct {
	Email       string
	DisplayName string
	Color       string
	ExpiresAt   time.Time
}

// localReset is the file the command writes. Only the code's hash is in it: it may be read by the
// server's group.
type localReset struct {
	Email     string    `json:"email"`
	CodeHash  string    `json:"code_sha256"`
	ExpiresAt time.Time `json:"expires_at"`
}

// NewResetCode returns a code easy to copy by hand: 12 characters of the setup code's alphabet, about
// 59 bits, guesses being limited by address.
func NewResetCode() string {
	const alphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"
	var b strings.Builder
	for i := range resetCodeGroups * 4 {
		if i > 0 && i%4 == 0 {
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

// resetHash is how a code is looked up, whatever dashes, spaces or case it was typed with.
func resetHash(code string) string {
	return hex.EncodeToString(hashSecret(normalizeSetupToken(code)))
}

// WriteLocalReset is the command's side: it writes a code for email into the data folder, in place of
// any earlier one, and returns it. The server need not be stopped. The email is checked by the server,
// when the code is used: the command does not open the database.
func WriteLocalReset(dataDir, email string, now time.Time) (PasswordReset, error) {
	norm, ok := normalizeEmail(email)
	if !ok {
		return PasswordReset{}, errors.New("not an email address")
	}
	code := NewResetCode()
	r := localReset{Email: norm, CodeHash: resetHash(code), ExpiresAt: now.UTC().Add(LocalResetTTL).Truncate(time.Second)}
	b, err := json.Marshal(r)
	if err != nil {
		return PasswordReset{}, err
	}
	// Written aside then renamed: the server never reads half a file. 0644: the command may run as root
	// for a server that runs as its own user, and the file holds no secret.
	path := filepath.Join(dataDir, LocalResetFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return PasswordReset{}, err
	}
	_ = os.Chmod(tmp, 0o644) // past the umask
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return PasswordReset{}, err
	}
	return PasswordReset{Code: code, ExpiresAt: r.ExpiresAt}, nil
}

// ownerResetsOwner: any administrator gives a code to another administrator who forgot their password,
// but the owner's account, the one who created the server, takes a code from the owner alone: through the
// command on the machine otherwise (decided by the owner, 2026-12-10, loosening ownerOnlyForAdmins for codes).
func ownerResetsOwner(ctx context.Context, st Store, p Principal, target Account) error {
	if target.ID == p.AccountID || target.Role != RoleAdmin {
		return nil
	}
	owner, err := st.OwnerAccount(ctx)
	if err != nil {
		return err
	}
	if target.ID == owner {
		return ErrOwnerResetOnly
	}
	return nil
}

// CreatePasswordReset gives an administrator a code for a member who forgot their password. A new code
// replaces the account's last one. The account must be active: a disabled one is enabled first. For an
// administrator's account, their own included, it asks for the caller's password: the code opens the server's
// administration, and a session left open must not be enough (audit 2026-12).
func (s *Service) CreatePasswordReset(ctx context.Context, p Principal, target id.ID, password string) (PasswordReset, error) {
	if err := requireAdmin(p); err != nil {
		return PasswordReset{}, err
	}
	acc, err := s.store.GetAccount(ctx, target)
	if err != nil {
		return PasswordReset{}, err
	}
	if acc.State != StateActive {
		return PasswordReset{}, &Error{Code: ErrForbidden.Code, Message: "this account is disabled: enable it first"}
	}
	if err := ownerResetsOwner(ctx, s.store, p, acc); err != nil {
		return PasswordReset{}, err
	}
	if acc.Role == RoleAdmin {
		if err := s.confirmOwnPassword(ctx, p, password); err != nil {
			return PasswordReset{}, err
		}
	}
	now := s.clock()
	code := NewResetCode()
	expires := now.Add(AdminResetTTL)
	err = s.store.Atomic(ctx, func(st Store) error {
		if err := st.PutPasswordReset(ctx, target, resetHash(code), expires, now); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "account.password_reset_issued", TargetType: "account", TargetID: &target})
	})
	if err != nil {
		return PasswordReset{}, err
	}
	return PasswordReset{Code: code, ExpiresAt: expires}, nil
}

// SetLocalResetFile says where the command writes its code: the data folder's LocalResetFile. Empty:
// the command's codes are not accepted (tests).
func (s *Service) SetLocalResetFile(path string) { s.localResetFile = path }

// findReset resolves a code to its account, in the database first, then in the command's file. local
// tells which: a used local code removes its file.
func (s *Service) findReset(ctx context.Context, code string, now time.Time) (acc Account, expires time.Time, local bool, err error) {
	if code == "" || len(code) > maxSecretLen {
		return Account{}, time.Time{}, false, ErrPasswordResetInvalid
	}
	h := resetHash(code)
	target, expires, err := s.store.GetPasswordReset(ctx, h, now)
	if err == nil {
		acc, err = s.store.GetAccount(ctx, target)
		if errors.Is(err, ErrNotFound) {
			err = ErrPasswordResetInvalid // deleted since
		}
		return acc, expires, false, err
	}
	if !errors.Is(err, ErrNotFound) {
		return Account{}, time.Time{}, false, err
	}
	if s.localResetFile == "" {
		return Account{}, time.Time{}, false, ErrPasswordResetInvalid
	}
	data, err := os.ReadFile(s.localResetFile)
	if err != nil {
		return Account{}, time.Time{}, false, ErrPasswordResetInvalid
	}
	var lr localReset
	if json.Unmarshal(data, &lr) != nil || subtle.ConstantTimeCompare([]byte(lr.CodeHash), []byte(h)) != 1 {
		return Account{}, time.Time{}, false, ErrPasswordResetInvalid
	}
	if !now.Before(lr.ExpiresAt) {
		_ = os.Remove(s.localResetFile)
		return Account{}, time.Time{}, false, ErrPasswordResetInvalid
	}
	acc, _, err = s.store.GetAccountByEmail(ctx, lr.Email)
	if errors.Is(err, ErrNotFound) {
		return Account{}, time.Time{}, false, &Error{Code: ErrPasswordResetInvalid.Code, Message: "no account uses the email given to the command: run it again with the right one"}
	}
	return acc, lr.ExpiresAt, true, err
}

// checkReset throttles by address, like a sign-in: an unknown code counts as a wrong password.
func (s *Service) checkReset(ctx context.Context, code string, meta RequestMeta) (acc Account, expires time.Time, local bool, release func(), err error) {
	keys := []string{ipKey(meta)}
	wait, rel := s.throttle.Begin(keys...)
	if wait > 0 {
		return Account{}, time.Time{}, false, nil, rateLimited(wait)
	}
	acc, expires, local, err = s.findReset(ctx, code, s.clock())
	if errors.Is(err, ErrPasswordResetInvalid) {
		s.fail(ctx, "password_reset", keys...)
	}
	if err != nil {
		rel()
		return Account{}, time.Time{}, false, nil, err
	}
	return acc, expires, local, rel, nil
}

// LookupPasswordReset says whose account a code opens, for the page to name it.
func (s *Service) LookupPasswordReset(ctx context.Context, code string, meta RequestMeta) (PasswordResetInfo, error) {
	acc, expires, _, release, err := s.checkReset(ctx, code, meta)
	if err != nil {
		return PasswordResetInfo{}, err
	}
	release()
	return PasswordResetInfo{Email: acc.Email, DisplayName: acc.DisplayName, Color: acc.Color, ExpiresAt: expires}, nil
}

// RedeemPasswordReset sets the new password and opens a session on the device that used the code. Every
// other session of the account closes and its quick codes go, as on a password change. The code serves
// once.
func (s *Service) RedeemPasswordReset(ctx context.Context, code, password string, dev DeviceInfo, deviceSecret string, meta RequestMeta) (SessionGrant, error) {
	if err := validateDevice(&dev); err != nil {
		return SessionGrant{}, err
	}
	acc, _, local, release, err := s.checkReset(ctx, code, meta)
	if err != nil {
		return SessionGrant{}, err
	}
	defer release()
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
	v := validation{}
	checkPassword(v, "password", password, acc.Email)
	if err := v.err(); err != nil {
		return SessionGrant{}, err // the code stays: the person tries another password
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return SessionGrant{}, err
	}
	// An administrator's code changes the password, not the second factor: the code is then asked as on
	// a sign-in. The command's code is the way back for whoever lost their phone too: it removes the
	// double authentication, the machine proving who asks (ADR 0060).
	askCode := false
	if !local {
		if askCode, err = s.secondFactorOn(ctx, acc.ID); err != nil {
			return SessionGrant{}, err
		}
	}
	// Spent before the password changes: a second use racing this one must fail. The command's file is
	// renamed away; an administrator's code goes in the same transaction as the new password.
	if local && !s.spendLocalReset() {
		return SessionGrant{}, ErrPasswordResetInvalid
	}
	var grant SessionGrant
	err = s.store.Atomic(ctx, func(st Store) error {
		now := s.clock()
		if !local {
			if spent, err := st.SpendPasswordReset(ctx, resetHash(code), now); err != nil {
				return err
			} else if !spent {
				return ErrPasswordResetInvalid
			}
		}
		if err := st.UpdatePassword(ctx, acc.ID, hash, now); err != nil {
			return err
		}
		if err := st.RevokeAccountSessions(ctx, acc.ID, nil); err != nil {
			return err
		}
		if err := st.DeleteAccountQuickCodes(ctx, acc.ID); err != nil {
			return err
		}
		if local {
			if err := st.DeleteSecondFactor(ctx, acc.ID); err != nil {
				return err
			}
		}
		how := "administrator"
		if local {
			how = "server_command"
		}
		if err := st.Audit(ctx, AuditEvent{At: now, Actor: &acc.ID, Action: "account.password_reset", TargetType: "account", TargetID: &acc.ID,
			Details: map[string]any{"by": how}}); err != nil {
			return err
		}
		acc.PasswordChangedAt = now
		if askCode {
			return nil
		}
		grant, err = s.openSession(ctx, st, acc, pol, dev, deviceSecret, meta, now, true)
		return err
	})
	if err != nil {
		return SessionGrant{}, err
	}
	if askCode {
		return SessionGrant{}, s.newChallenge(acc, dev, acc.PasswordChangedAt)
	}
	// The address keeps its failures, as on a sign-in.
	return grant, nil
}

// spendLocalReset removes the command's code; false if another use removed it first.
func (s *Service) spendLocalReset() bool {
	// Renamed first: of two uses at once, only one finds the file.
	taken := s.localResetFile + ".used"
	if os.Rename(s.localResetFile, taken) != nil {
		return false
	}
	_ = os.Remove(taken)
	return true
}
