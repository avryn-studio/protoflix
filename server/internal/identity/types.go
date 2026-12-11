// Package identity owns accounts, invitations, devices, sessions, quick
// codes and per-account rights (ADR 0009).
//
// Rules enforced here, never only in the UI:
//   - one account per person, created by the first-run setup or from a
//     single-use invitation; there is no self-signup;
//   - sessions are opaque random tokens; only their SHA-256 is stored;
//   - one session per (account, device); other accounts remembered on the
//     same device are locked and only allow unlocking;
//   - a quick code is a local convenience: it only works on a device where
//     the account signed in with its password, is disabled after
//     MaxQuickCodeFailures failures, and is refused from a remote network
//     unless the admin allowed it;
//   - an account's private data is visible to that account only, admins
//     included.
//
// The package defines a Store interface; persistence lives in
// identity/sqlstore. Every authorisation decision takes a Principal.
package identity

import (
	"net/netip"
	"time"

	"protoflix/server/internal/platform/id"
)

// Role of an account.
type Role string

// Roles.
const (
	RoleAdmin Role = "admin"
	RoleAdult Role = "adult"
	RoleChild Role = "child"
)

func (r Role) valid() bool { return r == RoleAdmin || r == RoleAdult || r == RoleChild }

// AccountState tells whether an account may sign in.
type AccountState string

// Account states.
const (
	StateActive   AccountState = "active"
	StateDisabled AccountState = "disabled"
)

// AgeLimit caps the age rating of visible content.
type AgeLimit string

// Age limits, from the most to the least restrictive.
const (
	AgeAll  AgeLimit = "all"
	Age10   AgeLimit = "10"
	Age12   AgeLimit = "12"
	Age16   AgeLimit = "16"
	AgeNone AgeLimit = "none"
)

// Quality caps the playback quality.
type Quality string

// Qualities.
const (
	QualityOriginal Quality = "original"
	Quality2160p    Quality = "2160p"
	Quality1080p    Quality = "1080p"
	Quality720p     Quality = "720p"
	Quality480p     Quality = "480p"
)

// Network classifies the client address.
type Network string

// Networks.
const (
	NetworkLocal  Network = "local"
	NetworkRemote Network = "remote"
)

// Policy holds the rights of an account, set by an admin.
type Policy struct {
	AllLibraries      bool
	LibraryIDs        []id.ID // used when AllLibraries is false (libraries arrive in lot 2)
	AgeLimit          AgeLimit
	RemoteAccess      bool
	RemoteMaxQuality  Quality
	QuickCodeAllowed  bool
	QuickCodeRemote   bool
	PrivateQuotaBytes int64
	DownloadsAllowed  bool
	LiveTVAllowed     bool // live TV has no age ratings: off for children by default
	// OfflineAllowed: may keep copies on a device, out of the server's reach
	// (mobile plan, step 7). Off by default, on for administrators.
	OfflineAllowed bool
}

// DefaultPolicy is the starting policy for a role. Admins edit it later.
func DefaultPolicy(r Role) Policy {
	p := Policy{
		AllLibraries:     true,
		AgeLimit:         AgeNone,
		RemoteAccess:     true,
		RemoteMaxQuality: QualityOriginal,
		QuickCodeAllowed: true,
		LiveTVAllowed:    true,
	}
	switch r {
	case RoleAdmin:
		p.DownloadsAllowed = true
		p.OfflineAllowed = true
	case RoleChild:
		p.AgeLimit = Age10
		p.LiveTVAllowed = false
	}
	return p
}

// Account is a person.
type Account struct {
	ID                id.ID
	Email             string
	DisplayName       string
	Color             string
	Locale            string
	Role              Role
	State             AccountState
	CreatedAt         time.Time
	PasswordChangedAt time.Time
}

// AccountSummary is the admin view of an account: no private data.
type AccountSummary struct {
	Account
	LastActiveAt      *time.Time
	LastDeviceName    string
	DeviceCount       int
	PrivateQuotaBytes int64
	// Owner: the server's owner, who alone acts on another administrator's account (audit V1, 1.1).
	Owner bool
	// SecondFactor: the account asks for a code at sign-in (ADR 0060).
	SecondFactor bool
}

// SecondFactor is an account's double authentication (ADR 0060): its TOTP secret, the recovery codes
// still unused (normalised), the last step a code was accepted for, and whether a first right code
// turned it on.
type SecondFactor struct {
	Secret   []byte
	Recovery []string
	LastStep int64
	Enabled  bool
}

// DeviceInfo is what a client declares about itself.
type DeviceInfo struct {
	Name          string
	Client        string
	ClientVersion string
}

// Device is a client device known to the server.
type Device struct {
	ID          id.ID
	Name        string
	Client      string
	LastSeenAt  time.Time
	LastNetwork Network
}

// Principal is the authenticated caller. Every service call that touches
// account data takes one.
type Principal struct {
	AccountID   id.ID
	SessionID   id.ID
	DeviceID    id.ID
	Role        Role
	DisplayName string
	Policy      Policy
	Network     Network
	// QuickUnlocked: the session was opened by quick code and the password has
	// not been entered since.
	QuickUnlocked bool
	// Peer: acting for another server on a link (ADR 0050), the link's public
	// id. The account is the one sharing; nothing is kept for it (no resume
	// point, no history), and the link bounds the conversions.
	Peer string
}

// IsAdmin reports whether the caller may administer now: a quick code is
// enough to watch, never to administer (authn-authz.md §3.5). Every check goes
// through here, so that a forgotten one refuses.
func (p Principal) IsAdmin() bool { return p.Role == RoleAdmin && !p.QuickUnlocked }

// AdminPasswordRequired reports an administrator who must enter their password
// again to administer.
func (p Principal) AdminPasswordRequired() bool { return p.Role == RoleAdmin && p.QuickUnlocked }

// RequestMeta describes where a request comes from.
type RequestMeta struct {
	ClientIP netip.Addr
	Network  Network
	// ContainerGateway: the request came through the gateway of the server's
	// container, counted remote (audit V1, 10.3). The browser of the machine
	// that runs Docker arrives that way too (localhost, Docker Desktop).
	ContainerGateway bool
}

// SessionGrant is returned when a session is opened or unlocked. Token and
// DeviceSecret are secrets: give them to the client once, never log them.
type SessionGrant struct {
	Account      Account
	Policy       Policy
	HasQuickCode bool
	Token        string
	// DeviceSecret is set only when a new device was registered.
	DeviceSecret  string
	ExpiresAt     time.Time
	QuickUnlocked bool // opened by quick code

	sessionID id.ID // the session opened, for the service's own follow-ups
}

// RememberedAccount is an account remembered on a device (shared screen).
type RememberedAccount struct {
	AccountID     id.ID
	DisplayName   string
	Color         string
	Role          Role
	Locked        bool
	UnlockMethods []string // "password", "quick_code"
}

// Invitation is an open invitation (admin view). Code is only set at creation.
type Invitation struct {
	ID         id.ID
	Code       string
	Role       Role
	Policy     Policy
	Note       string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	AcceptedAt *time.Time
}

// NewAccount is the input of setup and of invitation acceptance.
type NewAccount struct {
	// SetupToken is the first-run code, for Setup only.
	SetupToken string
	// ServerName, for Setup only: the name the server takes; "" keeps none.
	ServerName  string
	Email       string
	Password    string
	DisplayName string
	Color       string
	Locale      string
}
