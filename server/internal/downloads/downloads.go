// Package downloads is the downloads module (ADR 0017): direct HTTP links,
// and torrents or hoster links through a debrid service. Each download is
// a durable job; the file lands in an incoming folder outside every
// library, then moves into the destination library and a scan follows.
// Downloaded files are never executed; a ZIP or a RAR is extracted only by
// the archives modules, which keep its audio and video files (ADR 0035).
package downloads

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/debrid"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/storage"
)

// JobFetch is the job type of one download.
const JobFetch = "downloads.fetch"

// State of a download (Download.state in the contract).
type State string

// States.
const (
	Queued      State = "queued"
	Caching     State = "caching"
	Downloading State = "downloading"
	Extracting  State = "extracting"
	Paused      State = "paused"
	Importing   State = "importing"
	Completed   State = "completed"
	Failed      State = "failed"
)

// Download is one download. Source is in clear in memory only: the store
// keeps it sealed.
type Download struct {
	ID          id.ID
	Owner       id.ID
	Library     id.ID
	Name        string
	SourceKind  string // url, magnet, torrent_file, upload
	Source      string
	Route       string // direct, debrid
	State       State
	RemoteRef   string
	CachedRatio *float64
	BytesTotal  *int64
	BytesDone   int64
	RateBps     int64
	ImportedAs  string
	ImportDone  int // files already in the library, for a torrent of several
	// RouteChosen: the person named the route; nothing changes it for them.
	RouteChosen bool
	// DestinationAuto: the server picks Library file by file (ADR 0036).
	DestinationAuto bool
	// TMDB is the id its owner gave when asked what it is (0: none); written
	// beside the imported files as an NFO.
	TMDB int64
	// MusicArtist and MusicAlbum: the album its music is filed under, once
	// known (answered by its owner, or read from its first track).
	MusicArtist, MusicAlbum string
	// Guess: what its name says it is (guess.go); written apart, by SetGuess.
	Guess Guess
	// Hoster: the listed domain of a debrided link's host. RetryAt: when a
	// download waiting for that host to be served asks again.
	Hoster     string
	RetryAt    *time.Time
	ErrCode    string
	ErrMsg     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	FinishedAt *time.Time
}

// Account is the debrid account linked by the administrator.
type Account struct {
	Provider      string
	Name          string
	Token         string // clear in memory only
	PremiumUntil  *time.Time
	RouteTorrents bool
	RouteHosters  bool
	ErrCode       string
	ErrMsg        string
}

// Store persists downloads and the debrid account. Sealed values are opaque.
type Store interface {
	Insert(ctx context.Context, d Download, sealedSource []byte) error
	Get(ctx context.Context, downloadID id.ID) (Download, []byte, error)
	List(ctx context.Context, owner *id.ID) ([]Download, error)
	Update(ctx context.Context, d Download) error
	Delete(ctx context.Context, downloadID id.ID) error
	Account(ctx context.Context, provider string) (Account, []byte, error)
	PutAccount(ctx context.Context, a Account, sealedToken []byte, now time.Time) error
	DeleteAccount(ctx context.Context, provider string) error
	// SetGuess writes a download's Guess alone: Update leaves it as it is.
	SetGuess(ctx context.Context, downloadID id.ID, g Guess) error
	// HosterServed adds bytes received from a host to its day and notes when;
	// HosterRefused notes that no server was free for it. DeleteAccount
	// forgets both.
	HosterServed(ctx context.Context, provider, domain, day string, bytes int64, at time.Time) error
	HosterRefused(ctx context.Context, provider, domain string, at time.Time) error
	HosterFacts(ctx context.Context, provider, day string) ([]HosterFact, error)
}

// ErrNotFound is returned by stores for a missing row.
var ErrNotFound = errors.New("downloads: not found")

// Error is a refusal with an API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrorCode is the API code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the HTTP status.
func (e *Error) HTTPStatus() int { return e.Status }

// Errors.
var (
	errDisabled    = &Error{"module_disabled", 403, "the downloads module is disabled"}
	errForbidden   = &Error{"forbidden", 403, "downloads are not allowed for this account"}
	errNotFound    = &Error{"not_found", 404, "download not found"}
	errNoDebrid    = &Error{"debrid_not_linked", 409, "no debrid account is linked"}
	errTorrents    = &Error{"torrents_unavailable", 409, "torrents need the debrid route, a client module or the BitTorrent module"}
	errYTMusic     = &Error{"ytmusic_unavailable", 409, "YouTube links need the YouTube Music module"}
	errRouteOff    = &Error{"debrid_route_disabled", 409, "the administrator turned this debrid route off"}
	errDestination = &Error{"destination_not_allowed", 403, "the administrator has not opened this library to downloads"}
	errTooMany     = &Error{"too_many_downloads", 409, "too many downloads for this account: remove finished or failed ones"}
)

// Limits. The size and the disk reserve are module settings.
const (
	defaultMaxFile  = 200 << 30
	defaultMinFree  = 10 << 30
	maxOwnDownloads = 100
	rightCheckEvery = time.Minute
)

func invalid(msg string) error { return &Error{"validation_failed", 422, msg} }

// Options configure the service.
type Options struct {
	// DNS: the servers the administrator chose, for the modules that ask names themselves.
	DNS []netip.AddrPort
	// Pace makes the transfers give way to what is watched (ADR 0068); nil: never.
	Pace      *yield.Controller
	Store     Store
	Box       *secretbox.Box
	Libraries *library.Service
	Queue     *jobs.Queue
	Bus       *events.Bus
	Logger    *slog.Logger
	// Incoming is the folder of partial downloads, outside every library.
	Incoming string
	// Scan asks a scan of a source after an import.
	Scan func(ctx context.Context, src library.Source) error
	// IsMedia accepts a file name worth importing.
	IsMedia func(name string) bool
	// Arrivals lets a film be watched while it downloads (ADR 0048). Nil: off.
	Arrivals Arrivals
	// ToIdentify finds the work a download's file was taken for, when the
	// provider did not recognise it or not surely: someone must say what it
	// is. ok is false otherwise, or before the file is in the catalogue.
	// Nil: never asked.
	ToIdentify func(ctx context.Context, d Download) (w Identify, ok bool, err error)
	// Recognize finds what a download is from its name, before any file is
	// there (guess.go). Empty: only the albums' source (UseAlbums) is asked.
	Recognize Recognizer
	// WorkOf finds the work a download's file became in the catalogue, with
	// its picture, from the moment the file is there. Nil: never shown.
	WorkOf func(ctx context.Context, d Download) (w Work, ok bool, err error)
	// Connections: how many a download may open to a server that gives
	// ranges (parallel.go). 0: 4; 1: one, as before.
	Connections int
	// FileWithTags finds a file of a library whose tags hold all of want (the
	// mediaanalysis names, case aside): a YouTube song already there (ADR
	// 0051). Nil: none.
	// Of several, the one whose length is nearest nearMs; ms is its length (0:
	// unknown).
	FileWithTags func(ctx context.Context, libraryID id.ID, want map[string]string, nearMs int64) (sourceID id.ID, rel string, ms int64, ok bool, err error)
	// Probe reads the finished file's real type before it reaches a library;
	// nil without ffprobe: the name alone then decides.
	Probe ma.Prober
	// HTTP fetches files; nil builds a public-hosts streaming client.
	HTTP *outbound.Client
	// MayDownload says whether an account may still download to a library.
	// It is asked when a download runs, long after it was added. Nil: yes.
	MayDownload func(ctx context.Context, account, libraryID id.ID) (bool, error)
	// AccountChanged runs after the debrid account is linked, unlinked or
	// refused, so the module's state follows (optional).
	AccountChanged func(ctx context.Context)
}

// Service runs downloads.
type Service struct {
	o Options
	// started dates this process: a row not touched since shows the last run.
	started time.Time
	log     *slog.Logger
	http    *outbound.Client
	// space is « Ma bibliothèque », privateLibs what is known of each library.
	space       PrivateSpace
	privateLibs sync.Map
	// gates: what each server takes at once (hostgate.go); gateFirst shortens
	// its first wait (tests). bodies: the running ones, by download.
	gatesMu   sync.Mutex
	gates     map[string]*hostGate
	gateFirst time.Duration
	bodies    sync.Map
	now       func() time.Time
	free      func(string) (int64, bool)
	// spared: the torrents watched as they arrive, not slowed (torrentPace).
	sparedMu sync.Mutex
	spared   map[id.ID]bool

	mu       sync.RWMutex
	ytWho    YouTubeWho // the accounts' pseudonyms for YouTube Music (ytmusic_catalog.go)
	maxFile  int64
	minFree  int64
	enabled  bool
	debridOn bool
	provider debrid.Provider
	owner    *DebridModule // what provider belongs to
	// hosters are the domains the provider lists (hosters.go), true when it
	// serves them now; nil until it has answered. hosterList is its answer,
	// for the page. Asked again after hostersMaxAge.
	hosters    map[string]bool
	hosterList []debrid.Hoster
	hostersAt  time.Time // when to count the age from (pushed back after a failure)
	// hostersCheckedAt: when the provider last answered.
	hostersCheckedAt time.Time
	// providerGen counts provider changes: a provider is not comparable
	// (the module's carries a function).
	providerGen uint64
	// albums confirms a guessed album (music.go); nil or returning nil: none.
	albums func() metadata.MusicSource
	// guesses are what downloads' names say they are (guess.go).
	guesses guesser
	// peers: the live count of each torrent being fetched (peers.go).
	peers livePeers
	// hasCover says whether an album has a picture (SetCoverCheck).
	hasCover func(ctx context.Context, itemID string) bool

	clients     map[string]attachedClient
	clientTick  time.Duration // between looks at a client; tests shorten it
	searchOwner *SearchModule
	searcher    indexsearch.Provider
	// found: what searches gave that is a file, until it is asked for.
	foundMu sync.Mutex
	found   map[string]foundTorrent
	// policy is a module that chooses routes and names (role "downloads").
	policy      policyCaller
	policyOwner *PolicyModule
	// torrents is the BitTorrent module, nil unless it is active.
	torrents *TorrentModule
	// ytmusic is the YouTube Music module, nil unless it is active.
	ytmusic *YTMusicModule
	// follows are the followed playlists of YouTube Music (ytmusic_follow.go);
	// followMu runs one sync at a time, so that no song is asked twice.
	follows        FollowStore
	followAccounts FollowAccounts
	followPage     func(ctx context.Context, p identity.Principal, page string) (ytmusicwire.Page, error)
	followAsk      func(ctx context.Context, p identity.Principal, video string) error
	followUp       func() bool // the module is there to read the lists
	followMu       sync.Mutex
	// passages are the songs YouTube Music's chaining plays without keeping
	// them (ytmusic_passage.go).
	passages passageSet
	plays    passagePlays // listens of passing songs (ytmusic_keep.go)
	// archives turns the extraction of a ZIP on (module downloads.archives);
	// extracting holds how many files each running extraction takes out.
	archives   bool
	extracting sync.Map
	// rar is the archives module, for RAR (ADR 0035, §6), nil unless it is
	// active; sources are the archives it may read, by reference.
	rar     *RarModule
	sources sync.Map
	// earlies: the extraction following each archive being downloaded (§7).
	earlies sync.Map
	maxRate int64 // bytes per second, 0 = unlimited
	// maxActive is read once, when the worker starts.
	maxActive int
	limiter   *limiter
}

// New returns the service.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	h := o.HTTP
	if h == nil {
		h = outbound.New(outbound.Options{AnyHost: true, AllowHTTP: true, Stream: true, Timeout: 60 * time.Second,
			UserAgent: "ProtoFlix downloads"})
	}
	return &Service{o: o, started: time.Now().UTC(), log: o.Logger.With(slog.String("component", "downloads")), http: h,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }, limiter: &limiter{},
		free: storage.FreeBytes, maxFile: defaultMaxFile, minFree: defaultMinFree}
}

// setEnabled is called by the module.
func (s *Service) setEnabled(on bool, maxRate int64) {
	s.mu.Lock()
	s.enabled, s.maxRate = on, maxRate
	s.mu.Unlock()
	s.limiter.set(maxRate)
}

func (s *Service) setLimits(maxFile, minFree int64) {
	s.mu.Lock()
	s.maxFile, s.minFree = maxFile, minFree
	s.mu.Unlock()
}

func (s *Service) limits() (maxFile, minFree int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.maxFile, s.minFree
}

// notInstalled answers while the module is not there.
type notInstalled struct{}

func (notInstalled) failure() error {
	return &debrid.Error{Code: debrid.CodeUnavailable, Msg: "Le module Mega-Debrid n'est pas installé."}
}

func (n notInstalled) Connect(context.Context, string, string) (string, debrid.Account, error) {
	return "", debrid.Account{}, n.failure()
}
func (n notInstalled) Unlock(context.Context, string, string) (string, error) {
	return "", n.failure()
}
func (n notInstalled) SubmitMagnet(context.Context, string, string) (string, debrid.Torrent, error) {
	return "", debrid.Torrent{}, n.failure()
}
func (n notInstalled) Torrent(context.Context, string, string) (debrid.Torrent, error) {
	return debrid.Torrent{}, n.failure()
}

func (s *Service) clientEvery() time.Duration {
	if s.clientTick > 0 {
		return s.clientTick
	}
	return 10 * time.Second
}

func (s *Service) setProvider(p debrid.Provider) {
	s.mu.Lock()
	s.provider = p
	s.hosters, s.hosterList, s.hostersAt, s.hostersCheckedAt = nil, nil, time.Time{}, time.Time{}
	s.providerGen++
	s.mu.Unlock()
}

func (s *Service) attachDebrid(owner *DebridModule, p debrid.Provider, on bool) {
	s.mu.Lock()
	s.provider, s.owner, s.debridOn = p, owner, on
	s.hosters, s.hosterList, s.hostersAt, s.hostersCheckedAt = nil, nil, time.Time{}, time.Time{}
	s.providerGen++
	s.mu.Unlock()
}

// detachDebrid does nothing once another version has taken over.
func (s *Service) detachDebrid(owner *DebridModule) {
	s.mu.Lock()
	if s.owner == owner {
		s.provider, s.owner, s.debridOn = nil, nil, false
	}
	s.mu.Unlock()
}

// debrid returns the service to ask.
func (s *Service) debrid() debrid.Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.provider == nil {
		return notInstalled{}
	}
	return s.provider
}

func (s *Service) setDebrid(on bool) {
	s.mu.Lock()
	s.debridOn = on
	s.mu.Unlock()
}

func (s *Service) isEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enabled
}

func (s *Service) isDebridOn() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enabled && s.debridOn
}

func sourceAD(downloadID id.ID) []byte {
	return secretbox.AD("downloads", "source_sealed", downloadID.Bytes())
}
func tokenAD(provider string) []byte {
	return secretbox.AD("debrid_accounts", "token_sealed", []byte(provider))
}

// ---------- Adding and listing ----------

// Request is a new download (DownloadRequest in the contract).
type Request struct {
	Kind   string // url, magnet, torrent_file, search_result
	Source string
	// File is the .torrent file of a torrent_file.
	File    []byte
	Library id.ID
	// Private sends it to the caller's own space (ADR 0018), not to Library.
	Private bool
	// Auto lets the server pick the library from what the files are (ADR 0036).
	Auto  bool
	Route string // "", direct, debrid
}

// PrivateSpace is what downloads need of « Ma bibliothèque ».
type PrivateSpace struct {
	// Target returns the account's own library, created if need be.
	Target func(ctx context.Context, p identity.Principal) (id.ID, error)
	// Room says how many bytes an account's space can still take.
	Room func(ctx context.Context, account id.ID) (int64, error)
}

// SetPrivate opens the private space to downloads.
func (s *Service) SetPrivate(ps PrivateSpace) {
	s.mu.Lock()
	s.space = ps
	s.mu.Unlock()
}

func (s *Service) privateSpace() PrivateSpace {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.space
}

// ForgetAccount removes the partial files of an account that goes away; its
// downloads follow it in the database.
func (s *Service) ForgetAccount(ctx context.Context, account id.ID) error {
	list, err := s.o.Store.List(ctx, &account)
	if err != nil {
		return err
	}
	for _, d := range list {
		if err := os.Remove(s.partPath(d.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		s.dropStaged(ctx, d) // and beside the libraries
		s.dropUploads(ctx, d)
		if r, ok := s.remoteOf(d); ok {
			s.dropRemote(&d, r, true)
		}
	}
	return nil
}

// isPrivate says whether a library is someone's own. A library's nature never
// changes, so the answer is kept.
func (s *Service) isPrivate(ctx context.Context, libraryID id.ID) (bool, error) {
	if v, ok := s.privateLibs.Load(libraryID); ok {
		return v.(bool), nil
	}
	owner, err := s.o.Libraries.OwnerOf(ctx, libraryID)
	if errors.Is(err, library.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.privateLibs.Store(libraryID, owner != nil)
	return owner != nil, nil
}

// PrivateOwner is the account a download goes to the private space of; nil for a shared library or an
// unknown download. The job queue uses it to keep such downloads to that account (audit V1, 2.2).
func (s *Service) PrivateOwner(ctx context.Context, downloadID id.ID) (*id.ID, error) {
	d, _, err := s.o.Store.Get(ctx, downloadID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	private, err := s.isPrivate(ctx, d.Library)
	if err != nil || !private {
		return nil, err
	}
	return &d.Owner, nil
}

// hiddenFrom says that a download is on its way to another account's private
// space: nobody else sees it, administrators included.
func (s *Service) hiddenFrom(ctx context.Context, p identity.Principal, d Download) (bool, error) {
	if d.Owner == p.AccountID {
		return false, nil
	}
	return s.isPrivate(ctx, d.Library)
}

// Add queues a download for p.
func (s *Service) Add(ctx context.Context, p identity.Principal, r Request) (Download, error) {
	if !s.isEnabled() {
		return Download{}, errDisabled
	}
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return Download{}, errForbidden
	}
	if r.Kind == KindSearchResult {
		var err error
		if r, err = s.fetchFound(ctx, p.AccountID, r); err != nil {
			return Download{}, err
		}
	}
	if r.Auto {
		kind := natureOf(nameOf(r)).kind()
		lid, err := s.libraryOf(ctx, p, kind)
		if err != nil {
			return Download{}, err
		}
		r.Library = lid
	} else if r.Private {
		target := s.privateSpace().Target
		if target == nil {
			return Download{}, errDestination
		}
		lid, err := target(ctx, p)
		if err != nil {
			return Download{}, err
		}
		r.Library = lid
	} else {
		lib, err := s.o.Libraries.Get(ctx, p, r.Library)
		if err != nil {
			return Download{}, err // not found when not visible
		}
		if !MayDownloadTo(p, lib) {
			return Download{}, errDestination
		}
	}
	src := strings.TrimSpace(r.Source)
	var file torrentFile
	if len(src) > 8192 {
		return Download{}, invalid("source: too long")
	}
	name := ""
	switch r.Kind {
	case "url":
		u, err := url.Parse(src)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return Download{}, invalid("source.url: an http(s) link is expected")
		}
		if u.User != nil {
			return Download{}, invalid("source.url: credentials in the link are refused")
		}
		name = nameFromURL(u)
	case "magnet":
		u, err := url.Parse(src)
		if err != nil || u.Scheme != "magnet" || !strings.Contains(u.RawQuery, "xt=urn:btih:") {
			return Download{}, invalid("source.uri: a magnet link (urn:btih) is expected")
		}
		name = strings.TrimSpace(u.Query().Get("dn"))
		if src, err = cleanMagnet(ctx, u); err != nil {
			return Download{}, err
		}
	case KindTorrentFile:
		var err error
		if file, err = readTorrent(r.File); err != nil {
			return Download{}, err
		}
		name, src = file.name, base64.StdEncoding.EncodeToString(file.clean())
	default:
		return Download{}, invalid("source.kind: url, magnet, torrent_file or search_result")
	}
	if !p.IsAdmin() {
		own, err := s.o.Store.List(ctx, &p.AccountID)
		if err != nil {
			return Download{}, err
		}
		held := 0
		for _, d := range own {
			if d.State != Completed {
				held++
			}
		}
		if held >= maxOwnDownloads {
			return Download{}, errTooMany
		}
	}
	acc, _ := s.account(ctx)
	_, hasClient := s.client()
	route := r.Route
	youtube := r.Kind == "url" && ytmusicwire.IsLink(src)
	if youtube {
		// A YouTube page is no file: only the module can fetch what it names.
		if route != "" && route != "direct" {
			return Download{}, invalid("route: a YouTube link goes to the YouTube Music module")
		}
		if s.ytmusicProgram() == nil {
			return Download{}, errYTMusic
		}
		route, name = "direct", ""
	}
	if route == "" {
		// The policy: the module in this role when there is one, else the server's.
		debridOn := s.isDebridOn() && acc.Token != ""
		// Asked of the provider only when its answer can matter.
		hoster := r.Kind == "url" && debridOn && acc.RouteHosters && s.hosterOf(ctx, src)
		kind, asked := r.Kind, src
		if kind == KindTorrentFile { // the same question as for its link, its trackers left out
			kind, asked = "magnet", "magnet:?xt=urn:btih:"+file.hash+"&"+url.Values{"dn": {file.name}}.Encode()
		}
		a := s.route(ctx, RouteQuestion{Kind: kind, Source: asked, Debrid: debridOn,
			RouteTorrents: acc.RouteTorrents, RouteHosters: acc.RouteHosters, Client: hasClient && !file.private, Hoster: hoster})
		route = a.Route
		if a.Name != "" {
			name = a.Name
		}
	}
	switch route {
	case "direct":
		if isTorrent(r.Kind) && s.torrentProgram() == nil {
			return Download{}, errTorrents
		}
	case "client":
		if !isTorrent(r.Kind) || file.private {
			return Download{}, invalid("route: a client takes magnet links, and .torrent files that are not private")
		}
		if !hasClient {
			return Download{}, errTorrents
		}
	case "debrid":
		if !s.isDebridOn() || acc.Token == "" {
			return Download{}, errNoDebrid
		}
		if !routeOn(acc, r.Kind) {
			return Download{}, errRouteOff
		}
	default:
		return Download{}, invalid("route: direct, debrid or client")
	}
	now := s.now()
	d := Download{ID: id.New(), Owner: p.AccountID, Library: r.Library, Name: trimName(name), SourceKind: r.Kind, Source: src,
		Route: route, State: Queued, CreatedAt: now, UpdatedAt: now, DestinationAuto: r.Auto, RouteChosen: r.Route != ""}
	sealed, err := s.o.Box.Seal([]byte(src), sourceAD(d.ID))
	if err != nil {
		return Download{}, err
	}
	if err := s.o.Store.Insert(ctx, d, sealed); err != nil {
		return Download{}, err
	}
	if err := s.enqueue(ctx, d); err != nil {
		return Download{}, err
	}
	s.publish(d) // and what its name says it is, found in the background
	return d, nil
}

// MayDownloadTo is the rule for a library the account can see: administrators
// choose freely, others need the right and a library opened to downloads. A
// file's name decides what it becomes in the catalogue, so seeing a library
// (a children's one, say) must not be enough to add to it.
func MayDownloadTo(p identity.Principal, lib library.Library) bool {
	return lib.Kind != library.Books && (p.IsAdmin() || (p.Policy.DownloadsAllowed && lib.AcceptsDownloads))
}

// MayDownloadToOwn says whether p may still fill its own space.
func MayDownloadToOwn(p identity.Principal) bool {
	return p.Policy.PrivateQuotaBytes > 0 && (p.IsAdmin() || p.Policy.DownloadsAllowed)
}

// routeOn says whether the administrator leaves this kind of source to the
// debrid account: asking for the route by name changes nothing.
func routeOn(a Account, kind string) bool {
	if isTorrent(kind) {
		return a.RouteTorrents
	}
	return a.RouteHosters
}

// hosterLink tells a file-hosting link from a plain direct link: the
// debrid route is only worth it for hosters. Unknown hosts go direct. This
// list is only the fallback while the provider has never given its own
// (hosters.go): once it has, its list alone decides.
func hosterLink(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, k := range []string{"1fichier", "uptobox", "rapidgator", "turbobit", "nitroflare", "uploaded", "mega.nz", "mega.co",
		"mediafire", "katfile", "ddownload", "fikper", "hexupload", "filefactory", "dailyuploads", "send.cm", "doodstream", "uploady"} {
		if strings.Contains(h, k) {
			return true
		}
	}
	return false
}

// nameOf is what a request's source says of its name, before anything is fetched.
func nameOf(r Request) string {
	if r.Kind == KindTorrentFile {
		t, _ := readTorrent(r.File)
		return t.name
	}
	u, err := url.Parse(strings.TrimSpace(r.Source))
	if err != nil {
		return ""
	}
	if r.Kind == "magnet" {
		return u.Query().Get("dn")
	}
	return nameFromURL(u)
}

func nameFromURL(u *url.URL) string {
	base := filepath.Base(u.Path)
	if base == "." || base == "/" || base == `\` {
		return ""
	}
	if s, err := url.PathUnescape(base); err == nil {
		return s
	}
	return base
}

func trimName(n string) string {
	n = strings.TrimSpace(naming.Unescape(n))
	if len(n) > 250 {
		n = n[:250]
	}
	return n
}

func (s *Service) enqueue(ctx context.Context, d Download) error {
	label := "Téléchargement"
	var params map[string]string
	if d.Name != "" {
		label += " : " + d.Name
		params = map[string]string{"name": d.Name}
	}
	_, _, err := s.o.Queue.Enqueue(ctx, jobs.EnqueueRequest{Type: JobFetch, Label: label, LabelParams: params, Priority: 40, MaxAttempts: fetchTries,
		IdempotencyKey: "dl:" + d.ID.String(), Hasten: true, Payload: fetchPayload{DownloadID: id.Encode(id.Download, d.ID)},
		Owner: &d.Owner, Subject: &jobs.Subject{Kind: "download", ID: id.Encode(id.Download, d.ID)}})
	return err
}

// List returns the downloads p may see: their own; every one for admins.
func (s *Service) List(ctx context.Context, p identity.Principal) ([]Download, error) {
	if !s.isEnabled() {
		return nil, errDisabled
	}
	if p.IsAdmin() {
		all, err := s.o.Store.List(ctx, nil)
		if err != nil {
			return nil, err
		}
		out := all[:0]
		for _, d := range all {
			hidden, err := s.hiddenFrom(ctx, p, d)
			if err != nil {
				return nil, err
			}
			if !hidden {
				out = append(out, d)
			}
		}
		return out, nil
	}
	if !p.Policy.DownloadsAllowed {
		return nil, errForbidden
	}
	return s.o.Store.List(ctx, &p.AccountID)
}

func (s *Service) mine(ctx context.Context, p identity.Principal, downloadID id.ID) (Download, error) {
	if !s.isEnabled() {
		return Download{}, errDisabled
	}
	d, _, err := s.o.Store.Get(ctx, downloadID)
	if errors.Is(err, ErrNotFound) || (err == nil && d.Owner != p.AccountID && !p.IsAdmin()) {
		return Download{}, errNotFound
	}
	if err != nil {
		return d, err
	}
	hidden, err := s.hiddenFrom(ctx, p, d)
	if err != nil {
		return d, err
	}
	if hidden {
		return Download{}, errNotFound
	}
	return d, nil
}

// Pause stops a download; its partial file stays for a resume.
func (s *Service) Pause(ctx context.Context, p identity.Principal, downloadID id.ID) (Download, error) {
	d, err := s.mine(ctx, p, downloadID)
	if err != nil {
		return Download{}, err
	}
	if d.State == Completed || d.State == Failed || d.State == Importing || d.State == Paused {
		return d, nil
	}
	d.State, d.RateBps, d.UpdatedAt = Paused, 0, s.now()
	if err := s.o.Store.Update(ctx, d); err != nil {
		return Download{}, err
	}
	s.arrivalPaused(ctx, d)
	s.publish(d)
	return d, nil
}

// Resume restarts a paused or failed download.
func (s *Service) Resume(ctx context.Context, p identity.Principal, downloadID id.ID) (Download, error) {
	d, err := s.mine(ctx, p, downloadID)
	if err != nil {
		return Download{}, err
	}
	// Pausing and removing stay possible: they only stop things.
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return Download{}, errForbidden
	}
	private, err := s.isPrivate(ctx, d.Library)
	if err != nil {
		return Download{}, err
	}
	if private {
		if !MayDownloadToOwn(p) {
			return Download{}, errDestination
		}
	} else {
		lib, err := s.o.Libraries.Get(ctx, p, d.Library)
		if err != nil {
			return Download{}, errForbidden
		}
		if !MayDownloadTo(p, lib) {
			return Download{}, errDestination
		}
	}
	if d.State != Paused && d.State != Failed && d.RetryAt == nil {
		return d, nil // a download waiting for its host asks again now
	}
	d.RetryAt = nil
	d.State, d.ErrCode, d.ErrMsg, d.UpdatedAt = Queued, "", "", s.now()
	if err := s.o.Store.Update(ctx, d); err != nil {
		return Download{}, err
	}
	if err := s.enqueue(ctx, d); err != nil {
		return Download{}, err
	}
	s.publish(d)
	return d, nil
}

// Delete cancels a download and removes its partial file. An imported
// file stays in the library.
func (s *Service) Delete(ctx context.Context, p identity.Principal, downloadID id.ID) error {
	d, err := s.mine(ctx, p, downloadID)
	if err != nil {
		return err
	}
	if err := s.o.Store.Delete(ctx, d.ID); err != nil {
		return err
	}
	if d.State != Completed {
		s.arrivalWithdrawn(ctx, d) // gone from the catalogue with its file
	}
	_ = os.Remove(s.partPath(d.ID)) // a running job also notices the row is gone
	s.dropStaged(ctx, d)
	s.dropUploads(ctx, d)
	if r, ok := s.remoteOf(d); ok {
		s.dropRemote(&d, r, true)
	}
	s.forgetGuess(d.ID)
	s.publishGone(d)
	return nil
}

// PauseAll and ResumeAll act on one account's queue.
func (s *Service) PauseAll(ctx context.Context, p identity.Principal, owner id.ID) error {
	return s.all(ctx, p, owner, s.Pause)
}

// ResumeAll resumes every paused download of owner.
func (s *Service) ResumeAll(ctx context.Context, p identity.Principal, owner id.ID) error {
	// One that waits for its host keeps its time: it is not stopped.
	return s.all(ctx, p, owner, func(ctx context.Context, p identity.Principal, downloadID id.ID) (Download, error) {
		if d, err := s.mine(ctx, p, downloadID); err != nil || d.RetryAt != nil && d.State == Queued {
			return d, err
		}
		return s.Resume(ctx, p, downloadID)
	})
}

func (s *Service) all(ctx context.Context, p identity.Principal, owner id.ID, fn func(context.Context, identity.Principal, id.ID) (Download, error)) error {
	if owner != p.AccountID && !p.IsAdmin() {
		return errForbidden
	}
	list, err := s.List(ctx, p)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.Owner == owner {
			if _, err := fn(ctx, p, d.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- Events ----------

// View is a download for clients (Download in the contract): no source.
type View struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	SourceKind  string   `json:"source_kind"`
	Route       string   `json:"route"`
	State       State    `json:"state"`
	CachedRatio *float64 `json:"cached_ratio"`
	Progress    float64  `json:"progress"`
	BytesTotal  *int64   `json:"bytes_total"`
	BytesDone   int64    `json:"bytes_done"`
	RateBps     int64    `json:"rate_bps"`
	// Slowed: held back for what is being watched (ADR 0068); it goes on by itself.
	Slowed     bool           `json:"slowed,omitempty"`
	Peers      *int           `json:"peers"`
	EtaMs      *int64         `json:"eta_ms"`
	Library    string         `json:"destination_library_id"`
	Auto       bool           `json:"destination_auto"`
	Owner      string         `json:"owner_id"`
	ImportedAs string         `json:"imported_as,omitempty"`
	Error      map[string]any `json:"error"`
	CreatedAt  time.Time      `json:"created_at"`
	FinishedAt *time.Time     `json:"finished_at"`
	// SourceConnections: how many connections the file's server takes at once,
	// when it refused more: what is slow then is the source. Absent otherwise.
	SourceConnections int `json:"source_connections,omitempty"`
	// Hoster: the debrid provider's name for the link's host. RetryAt: when a
	// download whose host has no server for now asks again.
	Hoster  string     `json:"hoster,omitempty"`
	RetryAt *time.Time `json:"retry_at,omitempty"`
	// Identify: the work its file was taken for waits to be identified
	// (administrators, who may identify it; Views only).
	Identify *Identify `json:"identify,omitempty"`
	// Work: what its file became in the catalogue, once there, with its picture.
	Work *Work `json:"work,omitempty"`
	// Origin: "youtube" for music fetched by the YouTube Music module, so the
	// music page finds what came from there (ADR 0051). The link stays here.
	Origin string `json:"origin,omitempty"`
	// Guess: what its name says it is, found when it is added (V2): a title,
	// and a picture of this server. Work, once there, says it better.
	Guess *GuessView `json:"guess,omitempty"`
	// AlbumHint: what « which album? » proposes (needs_album), from the
	// tracks' tags and the name.
	AlbumHint *AlbumHint `json:"album_hint,omitempty"`
}

// Work is the work a download's file became: the film, the series of an
// episode, the album of a track. Image is a URL of this server, empty when
// the work has no picture yet. Gone: its file has left the library since
// (deleted from its folder): the download leads nowhere now.
type Work struct {
	ItemID string `json:"item_id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Image  string `json:"image,omitempty"`
	Gone   bool   `json:"gone,omitempty"`
}

// Identify is a work to identify: its id (an item's) and the title read from the file.
type Identify struct {
	ItemID string `json:"item_id"`
	Title  string `json:"title"`
}

// Views converts downloads for p: an administrator also learns which wait
// for their work to be identified, from the moment the file is in the
// catalogue (while it arrives, or once filed).
func (s *Service) Views(ctx context.Context, p identity.Principal, ds []Download) []View {
	out := make([]View, len(ds))
	for i, d := range ds {
		out[i] = s.View(d)
		if s.o.WorkOf != nil && d.State != Failed && d.State != Queued && d.State != Caching {
			if w, ok, err := s.workOf(ctx, d); err != nil {
				s.log.WarnContext(ctx, "download: its work", slog.Any("error", err))
			} else if ok {
				out[i].Work = &w
			}
		}
		if s.o.ToIdentify == nil || !p.IsAdmin() || d.State == Failed || d.State == Queued || d.State == Caching {
			continue
		}
		w, ok, err := s.o.ToIdentify(ctx, d)
		if err != nil {
			s.log.WarnContext(ctx, "download: work to identify", slog.Any("error", err))
			continue
		}
		if ok {
			out[i].Identify = &w
		}
	}
	return out
}

// SetCoverCheck gives what says whether an album has a picture, its own or
// MusicBrainz's: a card links an album's cover only then (set at start, once
// the catalogue is there).
func (s *Service) SetCoverCheck(f func(ctx context.Context, itemID string) bool) {
	s.mu.Lock()
	s.hasCover = f
	s.mu.Unlock()
}

// workOf is WorkOf, an album's picture kept only when it has one: no picture
// yet, and the guess's, if any, stands meanwhile.
func (s *Service) workOf(ctx context.Context, d Download) (Work, bool, error) {
	w, ok, err := s.o.WorkOf(ctx, d)
	if err == nil && ok && w.Kind == "album" && w.Image != "" && !s.coverCheck()(ctx, w.ItemID) {
		w.Image = ""
	}
	return w, ok, err
}

func (s *Service) coverCheck() func(context.Context, string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.hasCover == nil {
		return func(context.Context, string) bool { return true }
	}
	return s.hasCover
}

// ToView converts a download.
func ToView(d Download) View {
	v := View{ID: id.Encode(id.Download, d.ID), Name: d.Name, SourceKind: d.SourceKind, Route: d.Route, State: d.State,
		CachedRatio: d.CachedRatio, BytesTotal: d.BytesTotal, BytesDone: d.BytesDone, RateBps: d.RateBps,
		Library: id.Encode(id.Library, d.Library), Auto: d.DestinationAuto, Owner: id.Encode(id.Account, d.Owner), ImportedAs: d.ImportedAs,
		CreatedAt: d.CreatedAt, FinishedAt: d.FinishedAt}
	if fromYTMusic(d) {
		v.Origin = "youtube"
	}
	if v.Name == "" {
		v.Name = "Téléchargement"
	}
	if d.BytesTotal != nil && *d.BytesTotal > 0 {
		v.Progress = min(float64(d.BytesDone)/float64(*d.BytesTotal), 1)
		if d.RateBps > 0 && d.State == Downloading {
			eta := (*d.BytesTotal - d.BytesDone) * 1000 / d.RateBps
			v.EtaMs = &eta
		}
	}
	if d.State == Completed || d.State == Importing {
		v.Progress = 1
	}
	if d.ErrCode != "" {
		v.Error = map[string]any{"code": d.ErrCode, "message": d.ErrMsg}
	}
	return v
}

// View is ToView with what the service knows beside the row: what the name
// says it is, what « which album? » proposes. A name not asked about yet is,
// in the background.
func (s *Service) View(d Download) View {
	if d.State == Downloading {
		d.BytesDone = s.receivedOf(d)
		if d.UpdatedAt.Before(s.started) {
			d.RateBps = 0 // the last run's, cut short: nothing comes in yet
		}
	}
	v := ToView(d)
	s.recognizeLater(d)
	v.Guess = guessView(d, s.guessOf(d))
	v.Peers = s.peers.of(d)
	v.Slowed = s.slowed(d)
	if d.State == Downloading {
		v.SourceConnections = s.sourceLimit(d.ID)
	}
	if d.Hoster != "" {
		v.Hoster = s.hosterName(d.Hoster)
	}
	if d.State == Queued {
		v.RetryAt = d.RetryAt
	}
	if d.ErrCode == needsAlbumCode {
		h := s.albumProposal(d)
		v.AlbumHint = &h
	}
	return v
}

func (s *Service) publish(d Download) {
	if s.o.Bus != nil {
		s.o.Bus.Publish("downloads", "updated", s.View(d), s.audience(d))
	}
}

// audience: what goes to someone's private space is that account's business.
func (s *Service) audience(d Download) events.Audience {
	owner := d.Owner
	private, err := s.isPrivate(context.Background(), d.Library)
	return events.Audience{Admins: err == nil && !private, Account: &owner}
}

func (s *Service) publishGone(d Download) {
	if s.o.Bus != nil {
		s.o.Bus.Publish("downloads", "deleted", map[string]string{"id": id.Encode(id.Download, d.ID)}, s.audience(d))
	}
}

// ---------- The debrid account ----------

// account returns the linked account with its token opened.
func (s *Service) account(ctx context.Context) (Account, error) {
	a, sealed, err := s.o.Store.Account(ctx, "megadebrid")
	if errors.Is(err, ErrNotFound) {
		return Account{Provider: "megadebrid"}, nil
	}
	if err != nil {
		return Account{}, err
	}
	if len(sealed) > 0 {
		if t, err := s.o.Box.Open(sealed, tokenAD(a.Provider)); err == nil {
			a.Token = string(t)
		}
	}
	return a, nil
}

// AccountView is the debrid account for admins (DebridAccount): no token.
type AccountView struct {
	Provider      string         `json:"provider"`
	Connected     bool           `json:"connected"`
	Account       *string        `json:"account"`
	PremiumUntil  *time.Time     `json:"premium_until"`
	RouteTorrents bool           `json:"route_torrents"`
	RouteHosters  bool           `json:"route_hosters"`
	LastError     map[string]any `json:"last_error"`
}

func accountView(a Account) AccountView {
	v := AccountView{Provider: "megadebrid", Connected: a.Token != "", PremiumUntil: a.PremiumUntil,
		RouteTorrents: a.RouteTorrents, RouteHosters: a.RouteHosters}
	if a.Name != "" {
		n := a.Name
		v.Account = &n
	}
	if a.ErrCode != "" {
		v.LastError = map[string]any{"code": a.ErrCode, "message": a.ErrMsg}
	}
	return v
}

func admin(p identity.Principal) error {
	if !p.IsAdmin() {
		return &Error{"forbidden", 403, "administrators only"}
	}
	return nil
}

// DebridAccount returns the linked account.
func (s *Service) DebridAccount(ctx context.Context, p identity.Principal) (AccountView, error) {
	if err := admin(p); err != nil {
		return AccountView{}, err
	}
	a, err := s.account(ctx)
	return accountView(a), err
}

// Connect links a Mega-Debrid account: the credentials are exchanged for
// the provider's token, which alone is stored, sealed.
func (s *Service) Connect(ctx context.Context, p identity.Principal, login, password string) (AccountView, error) {
	if err := admin(p); err != nil {
		return AccountView{}, err
	}
	login = strings.TrimSpace(login)
	if login == "" || password == "" || len(login) > 200 || len(password) > 512 {
		return AccountView{}, invalid("login and password are required")
	}
	token, acc, err := s.debrid().Connect(ctx, login, password)
	if err != nil {
		if c := debrid.CodeOf(err); c != "" {
			status := 422
			if c == debrid.CodeUnavailable {
				status = 502
			}
			return AccountView{}, &Error{c, status, err.Error()}
		}
		return AccountView{}, err
	}
	prev, _ := s.account(ctx)
	a := Account{Provider: "megadebrid", Name: acc.Name, Token: token, PremiumUntil: acc.PremiumUntil, RouteTorrents: true, RouteHosters: true}
	if prev.Name != "" { // relinking keeps the routes chosen
		a.RouteTorrents, a.RouteHosters = prev.RouteTorrents, prev.RouteHosters
	}
	sealed, err := s.o.Box.Seal([]byte(token), tokenAD(a.Provider))
	if err != nil {
		return AccountView{}, err
	}
	if err := s.o.Store.PutAccount(ctx, a, sealed, s.now()); err != nil {
		return AccountView{}, err
	}
	s.accountChanged(ctx)
	return accountView(a), nil
}

func (s *Service) accountChanged(ctx context.Context) {
	if s.o.AccountChanged != nil {
		s.o.AccountChanged(ctx)
	}
}

// SetRoutes turns the debrid routes on or off.
func (s *Service) SetRoutes(ctx context.Context, p identity.Principal, torrents, hosters *bool) (AccountView, error) {
	if err := admin(p); err != nil {
		return AccountView{}, err
	}
	a, sealed, err := s.o.Store.Account(ctx, "megadebrid")
	if errors.Is(err, ErrNotFound) {
		return AccountView{}, errNoDebrid
	}
	if err != nil {
		return AccountView{}, err
	}
	if torrents != nil {
		a.RouteTorrents = *torrents
	}
	if hosters != nil {
		a.RouteHosters = *hosters
	}
	if err := s.o.Store.PutAccount(ctx, a, sealed, s.now()); err != nil {
		return AccountView{}, err
	}
	a, err = s.account(ctx)
	return accountView(a), err
}

// Unlink forgets the account and its token.
func (s *Service) Unlink(ctx context.Context, p identity.Principal) error {
	if err := admin(p); err != nil {
		return err
	}
	if err := s.o.Store.DeleteAccount(ctx, "megadebrid"); err != nil {
		return err
	}
	s.accountChanged(ctx)
	return nil
}

// purgeDownloads removes every download row and its partial file. A running
// job notices its row is gone, as for Delete.
func (s *Service) purgeDownloads(ctx context.Context) error {
	rows, err := s.o.Store.List(ctx, nil)
	if err != nil {
		return err
	}
	for _, d := range rows {
		if err := s.o.Store.Delete(ctx, d.ID); err != nil {
			return err
		}
		if err := os.Remove(s.partPath(d.ID)); err != nil && !os.IsNotExist(err) {
			s.log.WarnContext(ctx, "partial file not removed", slog.Any("error", err))
		}
		s.dropStaged(ctx, d)
		s.dropUploads(ctx, d)
	}
	return nil
}

// accountFailed records a provider refusal on the account (expired token…).
func (s *Service) accountFailed(ctx context.Context, err error) {
	code := debrid.CodeOf(err)
	if code != debrid.CodeTokenExpired && code != debrid.CodeNotPremium && code != debrid.CodeBadCredentials {
		return
	}
	a, sealed, gerr := s.o.Store.Account(ctx, "megadebrid")
	if gerr != nil {
		return
	}
	a.ErrCode, a.ErrMsg = code, err.Error()
	if code == debrid.CodeTokenExpired {
		sealed = nil // useless now: the admin relinks
	}
	if perr := s.o.Store.PutAccount(ctx, a, sealed, s.now()); perr != nil {
		s.log.WarnContext(ctx, "debrid account", slog.Any("error", perr))
		return
	}
	s.accountChanged(ctx)
}

func (s *Service) partPath(downloadID id.ID) string {
	return filepath.Join(s.o.Incoming, downloadID.String()+".part")
}

// Check verifies the incoming folder (module health) and removes partial
// files without a download: account or library deleted, for instance.
func (s *Service) Check(ctx context.Context) error {
	if err := os.MkdirAll(s.o.Incoming, 0o750); err != nil {
		return fmt.Errorf("dossier d’arrivée %s inutilisable : %w", s.o.Incoming, err)
	}
	// Folder first: a download's row always exists before its file.
	entries, err := os.ReadDir(s.o.Incoming)
	if err != nil {
		return fmt.Errorf("dossier d’arrivée %s illisible : %w", s.o.Incoming, err)
	}
	rows, err := s.o.Store.List(ctx, nil)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(rows))
	for _, d := range rows {
		known[filepath.Base(s.partPath(d.ID))] = true
		known[filepath.Base(s.extractPath(d.ID))] = true
		known[d.ID.String()] = true
	}
	s.dropOrphans(ctx, known)
	s.sweepUploads(rows)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") && !known[e.Name()] {
			if err := os.Remove(filepath.Join(s.o.Incoming, e.Name())); err != nil {
				s.log.WarnContext(ctx, "orphan partial file not removed", slog.String("name", e.Name()), slog.Any("error", err))
			}
		}
	}
	return nil
}

// say is an error whose text is written for a person (French, full
// sentence): it is shown as is on the download.
type say string

func (m say) Error() string { return string(m) }
