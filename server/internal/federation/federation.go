// Package federation links ProtoFlix servers (ADR 0050).
//
// A server is its installation key (Ed25519). An account invites another
// server with a code that serves once; the other server's account accepts it,
// and each side pins the other's key. Every request between them is signed
// one by one: no bearer secret exists, so none can leak into a URL or a log.
// A link starts with nothing shared; the sharing account sets, per library or
// per work, what the other side may see, play or copy, and this server checks
// it on every request. The receiving server copies what is shared into its
// catalogue as linked libraries, relays playback (the holder decides and
// converts) and copies the files of a work when allowed.
package federation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/installkey"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/playback"
)

// Bounds.
const (
	InviteTTL = 7 * 24 * time.Hour
	// SyncEvery: how often a receiving server reads what is shared.
	SyncEvery = 15 * time.Minute
	maxLabel  = 80
	// maxGrants bounds what one link lists.
	maxGrants = 2000
	// requestsPerSecond a link may send (segments included).
	requestsPerSecond = 60
	// maxLinkNonces: what one link keeps in a window of the nonce cache, a
	// little above what its rate lets through in ten minutes; maxNonces, all
	// links together (some tens of megabytes at most).
	maxLinkNonces = requestsPerSecond * 600 * 6 / 5
	maxNonces     = 1_000_000
)

// Error carries its API code and status (httpapi.CodedError).
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

func newErr(status int, code, msg string) *Error { return &Error{Code: code, Status: status, Msg: msg} }

// Errors.
var (
	ErrNotFound      = newErr(http.StatusNotFound, "not_found", "No such link, invitation or title")
	ErrForbidden     = newErr(http.StatusForbidden, "forbidden", "This account may not make links between servers")
	ErrInvalid       = func(msg string) *Error { return newErr(http.StatusUnprocessableEntity, "validation_failed", msg) }
	ErrInviteUsed    = newErr(http.StatusConflict, "invite_unusable", "This invitation has expired, was withdrawn or has already served")
	ErrSelf          = newErr(http.StatusUnprocessableEntity, "validation_failed", "This invitation comes from this server")
	ErrAlreadyLinked = newErr(http.StatusConflict, "already_linked", "This invitation's server is already linked to this one by the same account")
	ErrUnreachable   = newErr(http.StatusBadGateway, "peer_unreachable", "The other server cannot be reached")
	ErrPeerRefused   = newErr(http.StatusBadGateway, "peer_refused", "The other server refused")
	ErrInsecure      = newErr(http.StatusUnprocessableEntity, "insecure_address", "Outside the local network, the other server must be reached over HTTPS")
	ErrPeerUnknown   = newErr(http.StatusUnauthorized, "peer_unknown", "Unknown link or key")
	ErrSuspended     = newErr(http.StatusForbidden, "link_suspended", "This link is suspended")
	ErrNotShared     = newErr(http.StatusForbidden, "not_shared", "This title is not shared on this link")
	ErrCopyDenied    = newErr(http.StatusForbidden, "federation_copy_denied", "The server holding this title does not allow copying it")
	// ErrClock: a server's clock is more than five minutes off; the requests
	// signed with it are refused until it is set right.
	// ErrForbiddenAddress: an address a linked server cannot have (this
	// machine, link-local).
	ErrForbiddenAddress = newErr(http.StatusUnprocessableEntity, "forbidden_address", "This address cannot be the one of another server")
	ErrClock            = newErr(http.StatusUnauthorized, "clock_skew", "The clocks of the two servers differ by more than five minutes")
	// ErrReplay: a request seen already.
	ErrReplay = newErr(http.StatusUnauthorized, "replayed", "This request was seen already")
	// ErrCatalogChanged: the catalogue changed while its pages were read.
	ErrCatalogChanged = newErr(http.StatusPreconditionFailed, "catalog_changed", "The shares changed while being read: read them again")
	ErrPlayDenied     = newErr(http.StatusForbidden, "federation_play_denied", "The server holding this title shares it to see, not to play")
	ErrTooManyRuns    = newErr(http.StatusTooManyRequests, "too_many_streams", "This link already plays as many titles as the other server allows")
	ErrRateLimited    = newErr(http.StatusTooManyRequests, "rate_limited", "Too many requests on this link")
	ErrLocalOnly      = newErr(http.StatusBadGateway, "peer_local_only", "The other server gave only addresses of its own network: it can be reached from there, or through a VPN, not from here")
	ErrNoTranscode    = newErr(http.StatusConflict, "transcode_not_allowed", "The other server only allows playing its files as they are, and this device cannot")
	// ErrOutdated: the other server, or its code, is of a version before
	// links v2; it must be brought up to date (audit V1, 6.1).
	ErrOutdated = newErr(http.StatusUpgradeRequired, "peer_outdated", "The other server must be updated to link with this one")
)

// Link states.
const (
	StateActive        = "active"
	StateSuspended     = "suspended"
	StateRevokedByPeer = "revoked_by_peer"
)

// Link is a link to another server.
type Link struct {
	ID          id.ID
	AccountID   id.ID // owner here
	PeerKey     ed25519.PublicKey
	PeerLinkID  id.ID
	PeerName    string
	PeerAccount string
	Addresses   []string
	Label       string
	State       string
	MaxStreams  int
	MaxMbps     int // what the other server may draw from here; 0 = no cap
	Transcode   bool
	SyncedAt    *time.Time
	SyncError   string
	LastSeen    *time.Time
	CreatedAt   time.Time
	// MeetSeed: drawn by both servers from the invitation's secret, which
	// never travels after the code; the tokens of the meeting point come from
	// it (audit V1, 6.2). Empty for a link made before links v2.
	MeetSeed []byte
	// DeadNotified: when the account was told the other server no longer
	// answers; cleared when it answers again.
	DeadNotified *time.Time
}

// Invite is an invitation not shown again after its creation.
type Invite struct {
	ID        id.ID
	AccountID id.ID
	Label     string
	ExpiresAt time.Time
	UsedAt    *time.Time
	LinkID    *id.ID
	CreatedAt time.Time
	// SecretHash: the SHA-256 of its secret, all this server keeps of it.
	// Never shown: the API copies the other fields one by one.
	SecretHash []byte
}

// Scopes of a grant.
const (
	ScopeLibrary = "library"
	ScopeItem    = "item"
)

// Grant is what a link may do with a library or a work.
type Grant struct {
	Scope  string
	Target id.ID
	Level  Level
}

// Copy is a copy received from another server.
type Copy struct {
	ID         id.ID
	LinkID     id.ID
	AccountID  id.ID
	RemoteItem id.ID
	Title      string
	LibraryID  id.ID
	State      string
	BytesDone  int64
	BytesTotal int64
	Error      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Place is where a work lives on this server.
type Place struct {
	ItemID, RootID, LibraryID id.ID
	Kind                      string
	AgeMin                    *int64
	Federated                 bool // received from another server: never passed on
}

// SourceFile is a file of a work, for a copy.
type SourceFile struct {
	Root, RelPath string
	Size          int64
	MTime         int64 // Unix ms
	SHA256        string
	// Dest is the path relative to the work's folder over there.
	Dest string
}

// Remote is a local row that stands for something of another server.
type Remote struct {
	LinkID   id.ID
	RemoteID id.ID
	Level    Level
}

// Store persists links. Implementations return ErrNotFound.
type Store interface {
	Allowed(ctx context.Context, account id.ID) (bool, error)
	SetAllowed(ctx context.Context, account id.ID, allowed bool, now time.Time) error
	AllowedAccounts(ctx context.Context) ([]id.ID, error)

	CreateInvite(ctx context.Context, inv Invite, secretHash []byte) error
	Invites(ctx context.Context, account *id.ID) ([]Invite, error)
	Invite(ctx context.Context, inviteID id.ID) (Invite, error)
	DeleteInvite(ctx context.Context, inviteID id.ID, account *id.ID) (bool, error)
	// UseInvite checks the secret of an invitation not used and not expired,
	// creates the link and marks the invitation used, in one transaction.
	UseInvite(ctx context.Context, inviteID id.ID, secretHash []byte, l Link, now time.Time) (Invite, error)

	CreateLink(ctx context.Context, l Link) error
	Link(ctx context.Context, linkID id.ID) (Link, error)
	Links(ctx context.Context, account *id.ID) ([]Link, error)
	UpdateLink(ctx context.Context, l Link, now time.Time) error
	// DeleteLink removes a link, its grants, and what it brought: libraries,
	// works and files received, copies' records.
	DeleteLink(ctx context.Context, linkID id.ID) error
	Seen(ctx context.Context, linkID id.ID, now time.Time) error
	DeadNotified(ctx context.Context, linkID id.ID, at time.Time) error
	SetSync(ctx context.Context, linkID id.ID, at time.Time, syncErr string) error
	// CatalogTag is the tag of the last catalogue read whole from a link, '' before;
	// SetCatalogTag keeps it, over restarts.
	CatalogTag(ctx context.Context, linkID id.ID) (string, error)
	SetCatalogTag(ctx context.Context, linkID id.ID, tag string) error
	// SetPeerName keeps the name the other server now gives itself.
	SetPeerName(ctx context.Context, linkID id.ID, name string) error

	Grants(ctx context.Context, linkID id.ID) ([]Grant, error)
	PutGrants(ctx context.Context, linkID id.ID, gs []Grant, now time.Time) error
	Viewers(ctx context.Context, linkID id.ID) ([]id.ID, error)
	SetViewers(ctx context.Context, linkID id.ID, accounts []id.ID) error

	// Holder side.
	Place(ctx context.Context, itemID id.ID) (Place, error)
	// FileState is the work of a present file of this server, and its state.
	FileState(ctx context.Context, fileID id.ID) (item id.ID, size, mtime int64, err error)
	// Twins lists the external ids of the top works of libs (catalog.SetTwins).
	Twins(ctx context.Context, libs []id.ID) ([]catalog.Twin, error)
	// LevelOfFile is what a link allows for the work of a received file.
	LevelOfFile(ctx context.Context, localFile id.ID) (Level, error)
	// FileSource is where a present file of this server is.
	FileSource(ctx context.Context, fileID id.ID) (SourceFile, error)
	// LocalOf is what a work or file a link brought is here.
	LocalOf(ctx context.Context, linkID id.ID, kind string, remoteID id.ID) (id.ID, error)
	// Fingerprint sums up what Export would say, cheaply: the same means the
	// same catalogue.
	Fingerprint(ctx context.Context, libs []id.ID, gs []Grant, ageLimit int64) (string, error)
	// Export lists the shared works of the given libraries and grants, under
	// an age limit (catalog.AgeLimitValue).
	Export(ctx context.Context, libs []id.ID, gs []Grant, ageLimit int64) (Catalog, error)
	// ArtworkItem: the work an image belongs to.
	ArtworkItem(ctx context.Context, artID id.ID) (id.ID, error)
	// CopyFiles lists the present files of a work, in a fixed order.
	CopyFiles(ctx context.Context, rootID id.ID) ([]SourceFile, CopyManifest, error)
	// CarryProgress gives a copy, once in the catalogue, the progress of the
	// received title it was made of; found is false until it is there.
	CarryProgress(ctx context.Context, linkID, remoteItem, libraryID id.ID, paths []string) (moved int64, found bool, err error)

	// Receiving side.
	// ImportPage writes a page of a catalogue; after the last, what the pages
	// did not bring goes.
	ImportPage(ctx context.Context, l Link, c Catalog, now time.Time, st *ImportState, last bool) error
	// RemoteOf: what of another server a local work, file or image stands for.
	RemoteOf(ctx context.Context, kind string, localID id.ID) (Remote, error)
	CreateCopy(ctx context.Context, c Copy) error
	UpdateCopy(ctx context.Context, c Copy) error
	Copies(ctx context.Context, linkID id.ID) ([]Copy, error)
	// CopiesOf lists an account's copies, every link together, the latest first.
	CopiesOf(ctx context.Context, account id.ID) ([]Copy, error)
	ReceivedLibraries(ctx context.Context, linkID id.ID) ([]ReceivedLibrary, error)
	// Origins: for each received library, the link that brought it.
	Origins(ctx context.Context) (map[id.ID]catalog.Origin, error)
	// LinkArtwork: the images a link brought, those worth keeping ahead first.
	LinkArtwork(ctx context.Context, linkID id.ID, limit int) ([]catalog.ArtworkRef, error)
}

// ReceivedLibrary is a library a link brought.
type ReceivedLibrary struct {
	LibraryID id.ID
	Name      string
	Kind      string
	Level     Level
	Items     int
}

// Accounts reads this server's accounts.
type Accounts interface {
	// Principal acts as an account, without a session; ok false: gone or disabled.
	Principal(ctx context.Context, account id.ID) (identity.Principal, bool, error)
	DisplayName(ctx context.Context, account id.ID) string
	// Household lists the active accounts of this server: who a link can be
	// opened to, who an administrator can allow to make links.
	Household(ctx context.Context) ([]Member, error)
}

// Member is an account of this server, as the links' screens show it.
type Member struct {
	ID          id.ID
	DisplayName string
	Role        identity.Role
}

// Options configure the service.
type Options struct {
	Key ed25519.PrivateKey
	// Pace makes the copies, sent and received, give way to what is watched
	// (ADR 0068). Nil: they do not.
	Pace *yield.Controller
	// Name of this server, as the other one shows it.
	Name func(ctx context.Context) string
	// Addresses this server is reached at, best first.
	Addresses func(ctx context.Context) []string
	Accounts  Accounts
	// Visible lists the libraries an account sees (library.Service.VisibleIDs).
	Visible func(ctx context.Context, p identity.Principal) ([]id.ID, error)
	// Shareable lists the libraries an account may share on a link: those it sees but its private space,
	// which the peer catalogue leaves out and no grant may open (ADR 0018, audit V1 2.2). Nil: Visible.
	Shareable func(ctx context.Context, p identity.Principal) ([]id.ID, error)
	// Playback runs the sessions this server serves to linked servers.
	Playback *playback.Service
	// Interfaces lists this machine's network interfaces, for the addresses
	// of its VPNs (SystemInterfaces); Port is the one this server listens on.
	Interfaces func() []Interface
	Port       int
	// TLSPublic: the name (or address) and port at which this server's own
	// HTTPS is reached from the Internet, a port open in the box; optional.
	TLSPublic string
	// KeyHistory: the acts of succession of the installation key (ADR 0066).
	KeyHistory []installkey.Act
	// AppDevices: the devices of the apps that may come home through the boxes (ADR 0067). Nil: none.
	AppDevices AppDevices
	// LocalNetworks: plain HTTP is allowed to these addresses only, and to
	// private and loopback ones.
	LocalNetworks []netip.Prefix
	// AllowPlainHTTP lifts that rule (tests).
	AllowPlainHTTP bool
	// AllowLoopback lets a linked server be on this very machine (tests, a
	// trial with two servers): refused otherwise, as link-local always is.
	AllowLoopback bool
	HTTP          *http.Client
	Logger        *slog.Logger
	Now           func() time.Time
	// Audit keeps what accounts do with links.
	Audit func(ctx context.Context, p identity.Principal, action string, details map[string]any)
	// Scan looks at a library source after a copy arrived.
	Scan func(ctx context.Context, libraryID id.ID, dir string) error
	// Destination is a library an account may copy into, and the folder of
	// its first source; ok false: it may not.
	Destination func(ctx context.Context, p identity.Principal, libraryID id.ID) (root string, kind string, ok bool, err error)
	// CopyDone tells an account its copy arrived, or failed (code set).
	CopyDone func(ctx context.Context, c Copy, code string)
	// LinkDead tells a link's account its other server has been silent for
	// DeadAfter (reportDead), once until it answers again.
	LinkDead func(ctx context.Context, l Link)
	// ArtworkFetch serves the image of a local work for a link.
	ArtworkFetch func(ctx context.Context, p identity.Principal, artID id.ID, width int) (path, contentType string, err error)
}

// Service holds the links.
type Service struct {
	o      Options
	store  Store
	key    ed25519.PrivateKey
	pub    ed25519.PublicKey
	nonces *NonceCache
	log    *slog.Logger

	mu       sync.Mutex
	sessions map[id.ID]peerSession // holder side: sessions served to links
	rates    map[id.ID]*rate
	syncing  map[id.ID]bool
	remote   *remotePlayer
	reach    reachCache
	// tunnels: the connections linked servers opened here; out: those this
	// server keeps open to them (the reverse connection).
	tunnels        tunnels
	out            map[id.ID]*tunnelOut
	tunnelsChanged chan struct{}
	// pace: one bandwidth cap per link, shared by its streams and copies.
	pace pacers
	// routeLog: how each link's server was reached last.
	routeLog routeLog
	previews Previews
	// flight: what links have under way here.
	flight inflight
	// revived: when a link the other server undid was last asked again.
	revived map[id.ID]time.Time
	// punch: the way through two boxes, by the meeting point (ADR 0052).
	punch *puncher
	// wholes: catalogues made whole, for servers of before the pages.
	wholes map[id.ID]wholeCatalog
	// tunnelHTTP opens the connections this server keeps at linked ones.
	tunnelOnce sync.Once
	tunnelHTTP *http.Client
	// tlsPort: this server's own HTTPS for linked servers, 0 when off (tlsdirect.go).
	tlsPort atomic.Int32
	// imported: what a link brings changed (the catalogue's twins).
	imported func()
	// synced: a link's shares were read, its server answers.
	synced func(linkID id.ID)
	// rechecked: when a link was last read again out of turn (recheck).
	rechecked map[id.ID]time.Time
	// exports keeps the last catalogue made for each link (holder side). The tag of
	// the last one read from each link is in the store (CatalogTag).
	exports map[id.ID]export
	// origins caches Origins.
	origins   map[id.ID]catalog.Origin
	originsAt time.Time
}

type peerSession struct {
	link    id.ID
	account id.ID
}

type rate struct {
	window time.Time
	n      int
}

// New returns the service.
func New(store Store, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	s := &Service{o: o, store: store, key: o.Key, pub: o.Key.Public().(ed25519.PublicKey), nonces: NewNonceCache(maxNonces).PerOwner(maxLinkNonces), log: o.Logger,
		sessions: map[id.ID]peerSession{}, rates: map[id.ID]*rate{}, syncing: map[id.ID]bool{}, exports: map[id.ID]export{}, wholes: map[id.ID]wholeCatalog{},
		out: map[id.ID]*tunnelOut{}, tunnelsChanged: make(chan struct{}, 1)}
	if s.o.HTTP == nil {
		// An address that leads nowhere (a home network or a VPN the other
		// server is not on) must not hold the next one for minutes; one a
		// linked server cannot have is refused as it is dialled.
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second, Control: s.dialControl}).DialContext
		tr.TLSHandshakeTimeout = 10 * time.Second
		// An address that takes the connection and never answers must not hold the next ones for the
		// whole call (30 min for a sync); a proxy of the environment would hide the address dialled from
		// dialControl (audit V1, 6.1).
		tr.ResponseHeaderTimeout = time.Minute
		tr.Proxy = nil
		// An https address: the other server's own HTTPS, pinned by its key, or a proxy's (tlsdirect.go).
		tr.DialTLSContext = s.dialTLS([]string{"h2", "http/1.1"})
		s.o.HTTP = &http.Client{Transport: pinCheck{tr}}
	}
	s.o.HTTP.CheckRedirect = noRedirect
	s.remote = newRemotePlayer(s)
	s.punch = newPuncher(s)
	return s
}

func (s *Service) now() time.Time { return s.o.Now().UTC().Truncate(time.Millisecond) }

// Fingerprint of this server's key.
func (s *Service) Fingerprint() string { return Fingerprint(s.pub) }

// MayLink: administrators, and the accounts they allowed.
func (s *Service) MayLink(ctx context.Context, p identity.Principal) (bool, error) {
	if p.Peer != "" {
		return false, nil
	}
	if p.IsAdmin() {
		return true, nil
	}
	if p.Role == identity.RoleChild {
		return false, nil
	}
	return s.store.Allowed(ctx, p.AccountID)
}

func (s *Service) mustLink(ctx context.Context, p identity.Principal) error {
	ok, err := s.MayLink(ctx, p)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	return nil
}

// mustAdmin: making a link and settling it is the administrators' (since 1.5, the pages are in the
// management of the server). An account they allowed keeps its links working, chooses what of its own it
// shares on them, and may undo them: no more, whatever the application that asks.
func mustAdmin(p identity.Principal) error {
	if p.Peer != "" || !p.IsAdmin() {
		return ErrForbidden
	}
	return nil
}

func (s *Service) audit(ctx context.Context, p identity.Principal, action string, details map[string]any) {
	if s.o.Audit != nil {
		s.o.Audit(ctx, p, action, details)
	}
}

// Household lists this server's accounts, for whoever may make links: the
// accounts a link can be opened to.
func (s *Service) Household(ctx context.Context, p identity.Principal) ([]Member, error) {
	if err := mustAdmin(p); err != nil {
		return nil, err
	}
	return s.o.Accounts.Household(ctx)
}

// AllowedAccounts lists the accounts allowed besides administrators (admin).
func (s *Service) AllowedAccounts(ctx context.Context, p identity.Principal) ([]id.ID, error) {
	if !p.IsAdmin() {
		return nil, ErrForbidden
	}
	return s.store.AllowedAccounts(ctx)
}

// SetAllowed lets an account make links, or no longer (admin). Its links stay;
// they are refused until it is allowed again.
func (s *Service) SetAllowed(ctx context.Context, p identity.Principal, account id.ID, allowed bool) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	if err := s.store.SetAllowed(ctx, account, allowed, s.now()); err != nil {
		return err
	}
	s.audit(ctx, p, "federation.account_allowed", map[string]any{"account": id.Encode(id.Account, account), "allowed": allowed})
	return nil
}

// ---------- Invitations (holder side) ----------

// CreateInvite makes an invitation and returns the code, shown once.
// origin is the address the account reaches this server at, used when no
// public address is set.
func (s *Service) CreateInvite(ctx context.Context, p identity.Principal, label, origin string, extra []string) (Invite, string, error) {
	if err := mustAdmin(p); err != nil {
		return Invite{}, "", err
	}
	label = strings.TrimSpace(label)
	if len([]rune(label)) > maxLabel {
		return Invite{}, "", ErrInvalid("label: at most 80 characters")
	}
	extra, err := cleanExtra(extra)
	if err != nil {
		return Invite{}, "", err
	}
	addrs := s.ownAddresses(ctx, origin, extra)
	if len(addrs) == 0 {
		return Invite{}, "", ErrInvalid("this server has no address another server could reach: set its public address (Welcome of friends and family)")
	}
	var secret [16]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Invite{}, "", err
	}
	now := s.now()
	inv := Invite{ID: id.New(), AccountID: p.AccountID, Label: label, ExpiresAt: now.Add(InviteTTL), CreatedAt: now}
	h := sha256.Sum256(secret[:])
	if err := s.store.CreateInvite(ctx, inv, h[:]); err != nil {
		return Invite{}, "", err
	}
	code := Code{KeyHash: KeyHash(s.pub), Secret: secret[:], Invite: inv.ID.Bytes(), Addresses: addrs}.Encode()
	s.audit(ctx, p, "federation.invite_created", map[string]any{"invite": id.Encode(id.LinkInvite, inv.ID)})
	return inv, code, nil
}

// Invites lists the invitations still open.
func (s *Service) Invites(ctx context.Context, p identity.Principal) ([]Invite, error) {
	if err := mustAdmin(p); err != nil {
		return nil, err
	}
	return s.store.Invites(ctx, nil)
}

// RevokeInvite withdraws an invitation.
func (s *Service) RevokeInvite(ctx context.Context, p identity.Principal, inviteID id.ID) error {
	if err := mustAdmin(p); err != nil {
		return err
	}
	ok, err := s.store.DeleteInvite(ctx, inviteID, nil)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

func (s *Service) name(ctx context.Context) string {
	n := ""
	if s.o.Name != nil {
		n = strings.TrimSpace(s.o.Name(ctx))
	}
	if n == "" {
		n = "ProtoFlix"
	}
	if r := []rune(n); len(r) > maxLabel {
		n = string(r[:maxLabel])
	}
	return n
}

func (s *Service) addresses(ctx context.Context) []string {
	if s.o.Addresses == nil {
		return nil
	}
	var out []string
	for _, a := range s.o.Addresses(ctx) {
		if c, err := CleanAddress(a); err == nil && !slices.Contains(out, c) {
			out = append(out, c)
		}
		if len(out) == 8 {
			break
		}
	}
	return out
}

// ---------- Links ----------

// Links lists an account's links (all of them for an administrator).
func (s *Service) Links(ctx context.Context, p identity.Principal) ([]Link, error) {
	if err := s.mustLink(ctx, p); err != nil {
		// Someone let into a link sees it, without managing it.
		return s.viewerLinks(ctx, p)
	}
	var who *id.ID
	if !p.IsAdmin() {
		who = &p.AccountID
	}
	return s.store.Links(ctx, who)
}

func (s *Service) viewerLinks(ctx context.Context, p identity.Principal) ([]Link, error) {
	all, err := s.store.Links(ctx, nil)
	if err != nil {
		return nil, err
	}
	var out []Link
	for _, l := range all {
		vs, err := s.store.Viewers(ctx, l.ID)
		if err != nil {
			return nil, err
		}
		if slices.Contains(vs, p.AccountID) {
			out = append(out, l)
		}
	}
	return out, nil
}

// owned loads a link an account manages: its own, or any for an administrator.
func (s *Service) owned(ctx context.Context, p identity.Principal, linkID id.ID) (Link, error) {
	if err := s.mustLink(ctx, p); err != nil {
		return Link{}, err
	}
	l, err := s.store.Link(ctx, linkID)
	if err != nil {
		return Link{}, err
	}
	if l.AccountID != p.AccountID && !p.IsAdmin() {
		return Link{}, ErrNotFound
	}
	return l, nil
}

// Get returns a link an account manages.
func (s *Service) Get(ctx context.Context, p identity.Principal, linkID id.ID) (Link, error) {
	return s.owned(ctx, p, linkID)
}

// LinkChange is what an account may change on a link.
type LinkChange struct {
	Label      *string
	Suspended  *bool
	MaxStreams *int
	MaxMbps    *int
	Transcode  *bool
}

// Update changes a link.
func (s *Service) Update(ctx context.Context, p identity.Principal, linkID id.ID, ch LinkChange) (Link, error) {
	if err := mustAdmin(p); err != nil {
		return Link{}, err
	}
	l, err := s.owned(ctx, p, linkID)
	if err != nil {
		return Link{}, err
	}
	if ch.Label != nil {
		lb := strings.TrimSpace(*ch.Label)
		if len([]rune(lb)) > maxLabel {
			return Link{}, ErrInvalid("label: at most 80 characters")
		}
		l.Label = lb
	}
	if ch.Suspended != nil {
		if l.State == StateRevokedByPeer {
			return Link{}, ErrInvalid("the other server undid this link: it can only be removed")
		}
		l.State = StateActive
		if *ch.Suspended {
			l.State = StateSuspended
		}
	}
	if ch.MaxStreams != nil {
		if *ch.MaxStreams < 0 || *ch.MaxStreams > 20 {
			return Link{}, ErrInvalid("max_streams: between 0 and 20")
		}
		l.MaxStreams = *ch.MaxStreams
	}
	if ch.MaxMbps != nil {
		if *ch.MaxMbps < 0 || *ch.MaxMbps > 1000 {
			return Link{}, ErrInvalid("max_mbps: between 0 and 1000")
		}
		l.MaxMbps = *ch.MaxMbps
	}
	if ch.Transcode != nil {
		l.Transcode = *ch.Transcode
	}
	if err := s.store.UpdateLink(ctx, l, s.now()); err != nil {
		return Link{}, err
	}
	s.forgetOrigins()
	if l.State != StateActive {
		s.endSessions(l.ID)
		s.tunnels.drop(l.ID)
		s.punch.dropKey(l.PeerKey)
		s.flight.cut(l.ID)
	}
	s.tunnelsNow()
	s.audit(ctx, p, "federation.link_changed", map[string]any{"link": id.Encode(id.Link, l.ID), "state": l.State})
	return l, nil
}

// forgetLink lets go of what was kept in memory for a link that is gone (audit V1, 6.7).
func (s *Service) forgetLink(linkID id.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.exports, linkID)
	delete(s.wholes, linkID)
	delete(s.rates, linkID)
	delete(s.revived, linkID)
}

// Delete undoes a link: the other server's key is forgotten at once, what it
// brought is removed, and it is told (best effort).
func (s *Service) Delete(ctx context.Context, p identity.Principal, linkID id.ID) error {
	l, err := s.owned(ctx, p, linkID)
	if err != nil {
		return err
	}
	if err := s.undo(ctx, l); err != nil {
		return err
	}
	s.audit(ctx, p, "federation.link_deleted", map[string]any{"link": id.Encode(id.Link, l.ID), "peer": Fingerprint(l.PeerKey)})
	return nil
}

// ForgetAccount undoes the links of an account being deleted. Their received libraries go with them:
// left behind without their link, they would be shown to every account that sees all libraries
// (audit V1, 7.6). The other servers are told.
func (s *Service) ForgetAccount(ctx context.Context, account id.ID) error {
	links, err := s.store.Links(ctx, &account)
	if err != nil {
		return err
	}
	for _, l := range links {
		if err := s.undo(ctx, l); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// undo removes a link and what it brought, and tells the other server (best effort).
func (s *Service) undo(ctx context.Context, l Link) error {
	s.endSessions(l.ID)
	s.flight.cut(l.ID)
	if err := s.store.DeleteLink(ctx, l.ID); err != nil {
		return err
	}
	s.forgetOrigins()
	s.tunnels.drop(l.ID)
	s.punch.dropKey(l.PeerKey)
	s.forgetLink(l.ID)
	s.tunnelsNow()
	if l.State != StateRevokedByPeer {
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			if _, err := s.call(ctx, l, http.MethodDelete, "/api/v1/federation/peer/link", nil, nil); err != nil {
				s.log.InfoContext(ctx, "federation: the other server was not told the link is undone", slog.String("peer", Fingerprint(l.PeerKey)), slog.Any("error", err))
			}
		}()
	}
	return nil
}

// Grants lists what this server shares on a link.
func (s *Service) Grants(ctx context.Context, p identity.Principal, linkID id.ID) ([]Grant, error) {
	if _, err := s.owned(ctx, p, linkID); err != nil {
		return nil, err
	}
	return s.store.Grants(ctx, linkID)
}

// PutGrants replaces what this server shares on a link. Only what the link's
// owner sees can be shared, and nothing this server received.
func (s *Service) PutGrants(ctx context.Context, p identity.Principal, linkID id.ID, gs []Grant) error {
	l, err := s.owned(ctx, p, linkID)
	if err != nil {
		return err
	}
	if len(gs) > maxGrants {
		return ErrInvalid("too many shares on one link")
	}
	owner, ok, err := s.o.Accounts.Principal(ctx, l.AccountID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	owner.Peer = id.Encode(id.Link, l.ID) // what was received is never passed on
	shareable := s.o.Visible
	if s.o.Shareable != nil {
		shareable = s.o.Shareable
	}
	visible, err := shareable(ctx, owner)
	if err != nil {
		return err
	}
	seen := map[[2]string]bool{}
	for _, g := range gs {
		if !g.Level.Valid() || (g.Scope != ScopeLibrary && g.Scope != ScopeItem) {
			return ErrInvalid("unknown scope or level")
		}
		k := [2]string{g.Scope, g.Target.String()}
		if seen[k] {
			return ErrInvalid("a library or a title is shared twice")
		}
		seen[k] = true
		switch g.Scope {
		case ScopeLibrary:
			if !slices.Contains(visible, g.Target) {
				return ErrInvalid("a library is not one the link's owner sees")
			}
		case ScopeItem:
			pl, err := s.store.Place(ctx, g.Target)
			if errors.Is(err, ErrNotFound) {
				return ErrInvalid("unknown title")
			}
			if err != nil {
				return err
			}
			if pl.RootID != g.Target || pl.Federated || !slices.Contains(visible, pl.LibraryID) {
				return ErrInvalid("a title is not a film or a series the link's owner sees")
			}
		}
	}
	old, err := s.store.Grants(ctx, linkID)
	if err != nil {
		return err
	}
	if err := s.store.PutGrants(ctx, linkID, gs, s.now()); err != nil {
		return err
	}
	if lowered(old, gs) {
		// What is being sent stops; asked again, it is answered as now shared.
		s.flight.cut(l.ID)
	}
	s.audit(ctx, p, "federation.grants_changed", map[string]any{"link": id.Encode(id.Link, l.ID), "count": len(gs)})
	go s.notifyChanged(l)
	return nil
}

// Viewers lists the accounts of this server let into a link.
func (s *Service) Viewers(ctx context.Context, p identity.Principal, linkID id.ID) ([]id.ID, error) {
	if _, err := s.owned(ctx, p, linkID); err != nil {
		return nil, err
	}
	return s.store.Viewers(ctx, linkID)
}

// SetViewers lets accounts of this server see what a link brings, each in its
// own rights (age limit, remote access).
func (s *Service) SetViewers(ctx context.Context, p identity.Principal, linkID id.ID, accounts []id.ID) error {
	if err := mustAdmin(p); err != nil {
		return err
	}
	l, err := s.owned(ctx, p, linkID)
	if err != nil {
		return err
	}
	if len(accounts) > 200 {
		return ErrInvalid("too many accounts")
	}
	accounts = slices.DeleteFunc(slices.Clone(accounts), func(a id.ID) bool { return a == l.AccountID })
	for _, a := range accounts {
		if _, ok, err := s.o.Accounts.Principal(ctx, a); err != nil {
			return err
		} else if !ok {
			return ErrInvalid("unknown account")
		}
	}
	if err := s.store.SetViewers(ctx, linkID, accounts); err != nil {
		return err
	}
	s.audit(ctx, p, "federation.viewers_changed", map[string]any{"link": id.Encode(id.Link, l.ID), "count": len(accounts)})
	return nil
}

// Received lists what a link brought: libraries an account sees on it.
func (s *Service) Received(ctx context.Context, p identity.Principal, linkID id.ID) ([]ReceivedLibrary, error) {
	l, err := s.store.Link(ctx, linkID)
	if err != nil {
		return nil, err
	}
	if l.AccountID != p.AccountID && !p.IsAdmin() {
		vs, err := s.store.Viewers(ctx, linkID)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(vs, p.AccountID) {
			return nil, ErrNotFound
		}
	}
	return s.store.ReceivedLibraries(ctx, linkID)
}

// ItemSource says which link a work came on, and what may be done with it;
// ok false: it is this server's own.
func (s *Service) ItemSource(ctx context.Context, p identity.Principal, itemID id.ID) (Link, Level, bool, error) {
	if ok, err := s.sees(ctx, p, itemID); err != nil || !ok {
		return Link{}, LevelNone, false, err // a title the account does not see is no one's
	}
	rem, err := s.store.RemoteOf(ctx, "item", itemID)
	if errors.Is(err, ErrNotFound) {
		return Link{}, LevelNone, false, nil
	}
	if err != nil {
		return Link{}, LevelNone, false, err
	}
	l, err := s.store.Link(ctx, rem.LinkID)
	if err != nil {
		return Link{}, LevelNone, false, err
	}
	return l, rem.Level, true, nil
}

// sees: the account sees the work here, in its own rights (its libraries,
// those of the links it is let into, its age limit).
func (s *Service) sees(ctx context.Context, p identity.Principal, itemID id.ID) (bool, error) {
	pl, err := s.store.Place(ctx, itemID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	root := pl
	if pl.RootID != pl.ItemID {
		if root, err = s.store.Place(ctx, pl.RootID); err != nil {
			return false, err
		}
	}
	if s.o.Visible == nil {
		return false, nil
	}
	libs, err := s.o.Visible(ctx, p)
	if err != nil {
		return false, err
	}
	if !slices.Contains(libs, root.LibraryID) {
		return false, nil
	}
	limit := catalog.AgeLimitValue(string(p.Policy.AgeLimit))
	return limit >= 99 || (root.AgeMin != nil && *root.AgeMin <= limit), nil
}

// MyCopies lists the copies an account asked for, every link together.
func (s *Service) MyCopies(ctx context.Context, p identity.Principal) ([]Copy, error) {
	return s.store.CopiesOf(ctx, p.AccountID)
}

// Copies lists the copies received on a link.
func (s *Service) Copies(ctx context.Context, p identity.Principal, linkID id.ID) ([]Copy, error) {
	if _, err := s.owned(ctx, p, linkID); err != nil {
		if errors.Is(err, ErrForbidden) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s.store.Copies(ctx, linkID)
}

func (s *Service) endSessions(linkID id.ID) {
	s.mu.Lock()
	var ended []peerSession
	var sids []id.ID
	for sid, ps := range s.sessions {
		if ps.link == linkID {
			ended = append(ended, ps)
			sids = append(sids, sid)
			delete(s.sessions, sid)
		}
	}
	s.mu.Unlock()
	if s.o.Playback == nil {
		return
	}
	for i, sid := range sids {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if pr, ok, err := s.o.Accounts.Principal(ctx, ended[i].account); err == nil && ok {
			pr.Peer = id.Encode(id.Link, linkID)
			_ = s.o.Playback.Stop(ctx, pr, sid)
		}
		cancel()
	}
}

// Origins says, for each received library, the link that brought it: what
// the catalogue shows on cards and filters by (catalog.Service.SetOrigins).
// Read once a minute at most.
func (s *Service) Origins(ctx context.Context) (map[id.ID]catalog.Origin, error) {
	s.mu.Lock()
	if s.origins != nil && s.o.Now().Sub(s.originsAt) < time.Minute {
		m := s.origins
		s.mu.Unlock()
		return m, nil
	}
	s.mu.Unlock()
	m, err := s.store.Origins(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.origins, s.originsAt = m, s.o.Now()
	s.mu.Unlock()
	return m, nil
}

// SetImported is called when a reading of a link's shares changed something.
func (s *Service) SetImported(f func()) { s.imported = f }

// SetSynced is called each time a link's shares were read: its server answers now.
func (s *Service) SetSynced(f func(linkID id.ID)) { s.synced = f }

// LinkArtwork lists the images a link brought, to keep them here ahead.
func (s *Service) LinkArtwork(ctx context.Context, linkID id.ID, limit int) ([]catalog.ArtworkRef, error) {
	return s.store.LinkArtwork(ctx, linkID, limit)
}

// Twins says which works are the same, for the catalogue to show them once.
func (s *Service) Twins(ctx context.Context, libs []id.ID) ([]catalog.Twin, error) {
	return s.store.Twins(ctx, libs)
}

// forgetOrigins: a link or what it brought changed.
func (s *Service) forgetOrigins() {
	s.mu.Lock()
	s.origins = nil
	s.mu.Unlock()
}
