package identity

import (
	"context"
	"time"

	"protoflix/server/internal/platform/id"
)

// Store persists identity data. Implementations return ErrNotFound when a
// single lookup finds nothing. Atomic runs fn in one write transaction with
// a Store bound to it; reads outside Atomic may use a read-only pool.
type Store interface {
	Atomic(ctx context.Context, fn func(s Store) error) error
	// DeleteAccount removes an account and all that hangs from it, and the
	// invitations it sent. false: there was none.
	DeleteAccount(ctx context.Context, accountID id.ID) (bool, error)

	CountAccounts(ctx context.Context) (int, error)
	CountActiveAdmins(ctx context.Context) (int, error)
	// OwnerAccount is the server's owner: the administrator who created it, or, once that account is no
	// longer an active administrator, the oldest one that is. id.Nil without any.
	OwnerAccount(ctx context.Context) (id.ID, error)
	CreateAccount(ctx context.Context, a Account, passwordHash string, at time.Time) error
	GetAccount(ctx context.Context, accountID id.ID) (Account, error)
	GetAccountByEmail(ctx context.Context, emailNormalized string) (Account, string, error) // account, password hash
	ListAccounts(ctx context.Context) ([]Account, error)
	AccountActivity(ctx context.Context, accountID id.ID) (lastActive *time.Time, lastDevice string, devices int, err error)
	UpdateProfile(ctx context.Context, accountID id.ID, displayName, color, locale string, at time.Time) error
	UpdateRoleState(ctx context.Context, accountID id.ID, r Role, s AccountState, at time.Time) error
	UpdatePassword(ctx context.Context, accountID id.ID, hash string, at time.Time) error
	RehashPassword(ctx context.Context, accountID id.ID, hash string) error
	PasswordHash(ctx context.Context, accountID id.ID) (string, error)

	GetPreferences(ctx context.Context, accountID id.ID) ([]byte, error)
	PutPreferences(ctx context.Context, accountID id.ID, value []byte, at time.Time) error
	GetDefaultLocale(ctx context.Context) (string, error)
	PutDefaultLocale(ctx context.Context, locale string, by id.ID, at time.Time) error
	GetServerName(ctx context.Context) (string, error)
	PutServerName(ctx context.Context, name string, by id.ID, at time.Time) error

	GetPolicy(ctx context.Context, accountID id.ID) (Policy, error)
	PutPolicy(ctx context.Context, accountID id.ID, p Policy, at time.Time) error

	CreateInvitation(ctx context.Context, inv Invitation, codeHash []byte, createdBy id.ID) error
	GetInvitationByCodeHash(ctx context.Context, codeHash []byte) (inv Invitation, revoked bool, err error)
	ListOpenInvitations(ctx context.Context, now time.Time) ([]Invitation, error)
	AcceptInvitation(ctx context.Context, invitationID, accountID id.ID, now time.Time) (bool, error)
	RevokeInvitation(ctx context.Context, invitationID id.ID, now time.Time) (bool, error)

	CreateDevice(ctx context.Context, d Device, info DeviceInfo, secretHash []byte, at time.Time) error
	GetDeviceBySecretHash(ctx context.Context, secretHash []byte) (Device, error)
	TouchDevice(ctx context.Context, deviceID id.ID, info DeviceInfo, n Network, at time.Time) error
	SeenDevice(ctx context.Context, deviceID id.ID, n Network, at time.Time) error
	ListDevicesForAccount(ctx context.Context, accountID id.ID) ([]Device, error)

	GetLiveSession(ctx context.Context, accountID, deviceID id.ID) (SessionRecord, error)
	CreateSession(ctx context.Context, s SessionRecord, tokenHash []byte) error
	ActivateSession(ctx context.Context, sessionID id.ID, tokenHash []byte, at, idleExpires time.Time) error
	GetSessionByTokenHash(ctx context.Context, tokenHash []byte) (SessionRecord, Account, error)
	TouchSession(ctx context.Context, sessionID id.ID, at, idleExpires time.Time) error
	// SessionStateOf gives ErrNotFound for a session that is gone.
	SessionStateOf(ctx context.Context, sessionID id.ID) (SessionState, error)
	SetSessionState(ctx context.Context, sessionID id.ID, state SessionState) error
	LockOtherSessionsOnDevice(ctx context.Context, deviceID, keepSessionID id.ID) error
	RevokeAccountSessions(ctx context.Context, accountID id.ID, except *id.ID) error
	RevokeAccountDeviceSession(ctx context.Context, accountID, deviceID id.ID) (bool, error)
	ListRememberedOnDevice(ctx context.Context, deviceID id.ID) ([]RememberedRecord, error)

	GetQuickCode(ctx context.Context, accountID, deviceID id.ID) (hash string, failures int, err error)
	PutQuickCode(ctx context.Context, accountID, deviceID id.ID, hash string, at time.Time) error
	// PasswordProved notes that the account entered its password on the device; PasswordProvedAt
	// says when it last did, the zero time if never.
	PasswordProved(ctx context.Context, accountID, deviceID id.ID, at time.Time) error
	PasswordProvedAt(ctx context.Context, accountID, deviceID id.ID) (time.Time, error)
	// The account's double authentication (ADR 0060); ErrNotFound without one. The adapter seals the
	// secret and the recovery codes.
	GetSecondFactor(ctx context.Context, accountID id.ID) (SecondFactor, error)
	PutSecondFactor(ctx context.Context, accountID id.ID, f SecondFactor, now time.Time) error
	DeleteSecondFactor(ctx context.Context, accountID id.ID) error
	// The codes an administrator gave (ADR 0056), by the SHA-256 of the code: one per account, the new
	// one in place of the last; expired ones are removed along the way. GetPasswordReset gives
	// ErrNotFound for an unknown or expired code; SpendPasswordReset says whether this call removed it.
	PutPasswordReset(ctx context.Context, accountID id.ID, codeHash string, expires, now time.Time) error
	GetPasswordReset(ctx context.Context, codeHash string, now time.Time) (accountID id.ID, expires time.Time, err error)
	SpendPasswordReset(ctx context.Context, codeHash string, now time.Time) (bool, error)
	// DeletePasswordResets removes the code waiting for an account; DeletePasswordResetsBy those an
	// administrator gave, RevokeInvitationsBy the invitations still open they sent.
	DeletePasswordResets(ctx context.Context, accountID id.ID) error
	DeletePasswordResetsBy(ctx context.Context, admin id.ID) error
	RevokeInvitationsBy(ctx context.Context, admin id.ID, now time.Time) error
	FailQuickCode(ctx context.Context, accountID, deviceID id.ID, at time.Time) (int, error)
	ResetQuickCodeFailures(ctx context.Context, accountID, deviceID id.ID, at time.Time) error
	DeleteAccountQuickCodes(ctx context.Context, accountID id.ID) error
	SetSessionQuickUnlocked(ctx context.Context, sessionID id.ID, unlocked bool) error
	DeleteQuickCode(ctx context.Context, accountID, deviceID id.ID) error

	Audit(ctx context.Context, e AuditEvent) error
}

// SessionState of an account session.
type SessionState string

// Session states.
const (
	SessionActive  SessionState = "active"
	SessionLocked  SessionState = "locked"
	SessionRevoked SessionState = "revoked"
)

// SessionRecord is a stored session (the token itself is never stored).
type SessionRecord struct {
	ID              id.ID
	AccountID       id.ID
	DeviceID        id.ID
	State           SessionState
	CreatedAt       time.Time
	LastUsedAt      time.Time
	IdleExpiresAt   time.Time
	AbsoluteExpires time.Time
	QuickUnlocked   bool
}

// RememberedRecord joins a live session with its account and quick code.
type RememberedRecord struct {
	SessionID        id.ID
	State            SessionState
	IdleExpiresAt    time.Time
	AbsoluteExpires  time.Time
	AccountID        id.ID
	DisplayName      string
	Color            string
	Role             Role
	AccountState     AccountState
	HasQuickCode     bool
	QuickCodeAllowed bool
	QuickCodeRemote  bool
}

// AuditEvent records an administrative or security-relevant action.
type AuditEvent struct {
	At         time.Time
	Actor      *id.ID
	Action     string
	TargetType string
	TargetID   *id.ID
	Details    map[string]any
}
