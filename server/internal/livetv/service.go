package livetv

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/livetv/freebox"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

// AppID identifies ProtoFlix to the Freebox (shown in Freebox OS > Gestion
// des accès > Applications).
const AppID = "fr.protoflix.server"

// Publisher sends events to connected clients (events.Bus).
type Publisher interface {
	Publish(topic, typ string, data any, aud events.Audience)
}

// Config wires a Service.
type Config struct {
	Store Store
	Box   *secretbox.Box
	Hub   *Hub
	// Events, when set, receives "tv"/"freebox.status" for admins whenever
	// the Freebox state changes (pairing answered, channels imported…).
	Events Publisher

	// BoxHost is where the Freebox is looked for. Default mafreebox.freebox.fr.
	BoxHost string
	// ServerName is shown on the box's screen at pairing.
	ServerName string
	// Name, when set, gives the name at each pairing instead of ServerName: a name changed since the
	// start is the one shown (V2, administration).
	Name       func() string
	AppVersion string

	// ProgrammeImageDir keeps relayed programme images (regenerable). Empty:
	// fetched at each request.
	ProgrammeImageDir string

	// GuideClient fetches XMLTV guides. Default: 2 min timeout.
	GuideClient *http.Client
	Log         *slog.Logger
	Now         func() time.Time

	// NewClient overrides the Freebox client factory (tests).
	NewClient func(host string) (*freebox.Client, error)
	// PairingTimeout bounds the wait for the owner. Default 3 min.
	PairingTimeout time.Duration
	// PollInterval between pairing status checks. Default 2 s.
	PollInterval time.Duration
	// DefaultGuideURL is the XMLTV guide set at the first pairing ("" for none).
	DefaultGuideURL string
}

// FreeGuideURL is a free XMLTV guide of the French channels (xmltvfr.fr),
// refreshed daily.
const FreeGuideURL = "https://xmltvfr.fr/xmltv/xmltv.xml.gz"

// Service is the live TV domain service.
type Service struct {
	cfg Config
	log *slog.Logger

	mu      sync.Mutex
	client  *freebox.Client // linked box, nil otherwise
	pairing *pairing
	outcome string // last pairing outcome when no source is saved (denied)
	probe   probeResult

	// Filled by each channel import.
	notMultiposte []string
	remoteLogos   map[string]logoEntry // playlist logos, by URL
	logoBytes     int
	opens         map[id.ID]*openCount // streams started lately, by account
	imageMisses   map[string]time.Time // programme images refused, by URL

	// Playlist content is fetched with these: public addresses only, or
	// the local network too when the admin allowed it for a list.
	publicClient, localClient *http.Client
	// recordingClients open a module's recordings: no time limit on the body,
	// no redirect followed (its header names an account).
	recordingClients [2]*http.Client
	logos            map[string][]byte // by channel uuid; nil value = no logo

	// The two modules of the catalogue (module.go), switched by Configure.
	freeboxOn, iptvOn bool
	// modules are the TV modules on, by id (role "tv").
	modules        map[string]tvModule
	started        bool // Run has begun: enabling the Freebox loads it now
	sourcesChanged func(context.Context)
}

type pairing struct {
	cancel  context.CancelFunc
	expires time.Time
	done    chan struct{}
}

type probeResult struct {
	at    time.Time
	found bool
	model string
}

// New returns a service. Call Run to load the saved pairing and keep the
// channels and guide fresh.
func New(cfg Config) *Service {
	if cfg.BoxHost == "" {
		cfg.BoxHost = freebox.DefaultHost
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "ProtoFlix"
	}
	if cfg.AppVersion == "" {
		cfg.AppVersion = "dev"
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewClient == nil {
		cfg.NewClient = func(host string) (*freebox.Client, error) {
			return freebox.New(freebox.Options{Host: host, AppID: AppID})
		}
	}
	if cfg.PairingTimeout <= 0 {
		cfg.PairingTimeout = 3 * time.Minute
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	return &Service{cfg: cfg, log: cfg.Log,
		publicClient: PublicHTTPClient(2*time.Minute, false), localClient: PublicHTTPClient(2*time.Minute, true),
		recordingClients: [2]*http.Client{recordingClient(false), recordingClient(true)}}
}

func (s *Service) now() time.Time { return s.cfg.Now().UTC() }

// ---------- rights ----------

func requireAdmin(p identity.Principal) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	return nil
}

const (
	// maxGuideProgrammes bounds what a guide holds in memory: well above a
	// week of hundreds of channels.
	maxGuideProgrammes = 300000
	// maxOpensPerMinute: a stream runs a process for a while after its last
	// viewer. Someone zapping stays far below; a script does not.
	maxOpensPerMinute = 30
)

// mayOpenStream limits how fast one account starts streams.
func (s *Service) mayOpenStream(p identity.Principal) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opens == nil || len(s.opens) > 4096 {
		s.opens = map[id.ID]*openCount{}
	}
	o := s.opens[p.AccountID]
	if o == nil || now.Sub(o.since) >= time.Minute {
		o = &openCount{since: now}
		s.opens[p.AccountID] = o
	}
	o.n++
	return o.n <= maxOpensPerMinute
}

type openCount struct {
	since time.Time
	n     int
}

func requireViewer(p identity.Principal) error {
	if !p.Policy.LiveTVAllowed { // no age ratings on channels: a right of its own
		return ErrForbidden
	}
	if p.Network == identity.NetworkRemote && !p.Policy.RemoteAccess {
		return ErrRemoteDenied
	}
	return nil
}

// allowedQualities returns the variants this viewer may get, best first.
func allowedQuality(p identity.Principal, q string) bool {
	if p.Network != identity.NetworkRemote {
		return true
	}
	switch p.Policy.RemoteMaxQuality {
	case identity.Quality720p, identity.Quality480p:
		return q == "sd" || q == "ld"
	case identity.Quality1080p:
		return q != "uhd"
	}
	return true
}

func pickVariant(p identity.Principal, ch Channel) (Variant, bool) {
	for _, v := range ch.Variants {
		if allowedQuality(p, v.Quality) {
			return v, true
		}
	}
	return Variant{}, false
}

func visible(src Source, ch Channel) bool {
	return src.Scope != ScopeTNT || ch.Number <= tntMax
}

// ---------- errors from the box ----------

func boxErr(err error) error {
	if err == nil {
		return nil
	}
	var ue *freebox.UnreachableError
	switch {
	case errors.As(err, &ue), errors.Is(err, freebox.ErrRedirect), errors.Is(err, context.DeadlineExceeded):
		return ErrFreeboxUnreachable
	case freebox.IsAPIError(err, "insufficient_rights"):
		return ErrFreeboxRights
	case freebox.IsAPIError(err, "new_apps_denied", "apps_denied"):
		return ErrFreeboxAppsDenied
	case freebox.IsAPIError(err, "invalid_token", "pending_token"):
		return ErrFreeboxPairingDenied.with("l'accès de ProtoFlix a été révoqué sur la Freebox ; associez de nouveau le serveur")
	case freebox.IsAPIError(err, "denied_from_external_ip"):
		return ErrFreeboxUnreachable.with("la Freebox refuse ProtoFlix depuis l'extérieur ; le serveur doit être sur le réseau de la box")
	case freebox.IsAPIError(err, "ratelimited"):
		e := *ErrFreeboxUnreachable
		e.Message, e.Retry = "la Freebox limite les requêtes ; réessayez dans un moment", 30*time.Second
		return &e
	case errors.Is(err, freebox.ErrNotPaired):
		return ErrFreeboxNotPaired
	}
	var ae *freebox.APIError
	if errors.As(err, &ae) {
		return ErrFreeboxUnreachable.with("la Freebox a répondu une erreur (" + ae.Code + ")")
	}
	return err
}

// ---------- admin: status and settings ----------

// FreeboxStatus returns the admin view, probing the LAN when unpaired.
func (s *Service) FreeboxStatus(ctx context.Context, p identity.Principal) (FreeboxStatus, error) {
	if err := s.adminFreebox(p); err != nil {
		return FreeboxStatus{}, err
	}
	return s.status(ctx)
}

// publishStatus tells connected admins the Freebox state changed.
func (s *Service) publishStatus(ctx context.Context) {
	if s.cfg.Events == nil {
		return
	}
	st, err := s.status(context.WithoutCancel(ctx))
	if err != nil {
		return
	}
	s.cfg.Events.Publish("tv", "freebox.status", st, events.Audience{Admins: true})
}

func (s *Service) status(ctx context.Context) (FreeboxStatus, error) {
	src, ok, err := s.cfg.Store.Freebox(ctx)
	if err != nil {
		return FreeboxStatus{}, err
	}
	st := FreeboxStatus{Host: s.cfg.BoxHost, Scope: ScopeAll, EPG: true, MaxStreams: 2}
	if ok {
		st.State, st.Host, st.Model = src.State, src.Host, src.Model
		st.Scope, st.EPG, st.PVR, st.XMLTVURL, st.MaxStreams = src.Scope, src.EPG, src.PVR, src.XMLTVURL, src.MaxStreams
		st.LastError = src.LastError
		s.mu.Lock()
		st.NotMultiposte = s.notMultiposte
		s.mu.Unlock()
		if !src.LastSyncAt.IsZero() {
			t := src.LastSyncAt
			st.LastSyncAt = &t
		}
		if !src.LastGuideAt.IsZero() {
			t := src.LastGuideAt
			st.LastGuideAt = &t
		}
		chs, err := s.cfg.Store.Channels(ctx)
		if err != nil {
			return FreeboxStatus{}, err
		}
		for _, c := range chs {
			if c.SourceID != src.ID {
				continue
			}
			st.ChannelsAll++
			if c.Number <= tntMax {
				st.ChannelsTNT++
			}
			if visible(src, c) {
				st.Channels++
			}
		}
	}
	if s.cfg.Hub != nil {
		st.ActiveStreams = s.cfg.Hub.Active()
	}

	s.mu.Lock()
	pr, outcome := s.pairing, s.outcome
	s.mu.Unlock()
	switch {
	case pr != nil:
		st.State = StatePending
		e := pr.expires
		st.PairingExpiresAt = &e
	case ok && src.State == StateLinked:
	default:
		found, model := s.probeBox(ctx)
		if st.Model == "" {
			st.Model = model
		}
		switch {
		case outcome == StateDenied:
			st.State = StateDenied
		case found:
			if st.State != StateDenied {
				st.State = StateDetected
			}
		default:
			st.State = StateAbsent
		}
	}
	return st, nil
}

// probeBox checks whether a Freebox answers, cached for 30 s.
func (s *Service) probeBox(ctx context.Context) (bool, string) {
	s.mu.Lock()
	pr := s.probe
	s.mu.Unlock()
	if !pr.at.IsZero() && s.now().Sub(pr.at) < 30*time.Second {
		return pr.found, pr.model
	}
	c, err := s.cfg.NewClient(s.cfg.BoxHost)
	if err != nil {
		return false, ""
	}
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	info, err := c.Discover(pctx)
	pr = probeResult{at: s.now(), found: err == nil}
	if err == nil {
		pr.model = info.Model()
	}
	s.mu.Lock()
	s.probe = pr
	s.mu.Unlock()
	return pr.found, pr.model
}

var maxStreamsLimit = 4

// UpdateFreebox changes the Freebox settings.
func (s *Service) UpdateFreebox(ctx context.Context, p identity.Principal, in FreeboxUpdate) (FreeboxStatus, error) {
	if err := s.adminFreebox(p); err != nil {
		return FreeboxStatus{}, err
	}
	src, ok, err := s.cfg.Store.Freebox(ctx)
	if err != nil {
		return FreeboxStatus{}, err
	}
	if !ok {
		return FreeboxStatus{}, ErrFreeboxNotPaired
	}
	if in.Scope != nil {
		if *in.Scope != ScopeAll && *in.Scope != ScopeTNT {
			return FreeboxStatus{}, invalid("scope", "all ou tnt")
		}
		src.Scope = *in.Scope
	}
	if in.EPG != nil {
		src.EPG = *in.EPG
	}
	if in.PVR != nil {
		src.PVR = *in.PVR
	}
	if in.MaxStreams != nil {
		if *in.MaxStreams < 1 || *in.MaxStreams > maxStreamsLimit {
			return FreeboxStatus{}, invalid("max_streams", fmt.Sprintf("entre 1 et %d", maxStreamsLimit))
		}
		src.MaxStreams = *in.MaxStreams
	}
	guideChanged := false
	if in.XMLTVURL != nil {
		u := strings.TrimSpace(*in.XMLTVURL)
		if err := validGuideURL(u); err != nil {
			return FreeboxStatus{}, err
		}
		guideChanged = u != src.XMLTVURL
		src.XMLTVURL = u
	}
	src.UpdatedAt = s.now()
	if err := s.cfg.Store.SaveSource(ctx, src); err != nil {
		return FreeboxStatus{}, err
	}
	if s.cfg.Hub != nil {
		s.cfg.Hub.SetMax(src.MaxStreams)
	}
	s.publishStatus(ctx)
	if guideChanged && src.EPG && src.XMLTVURL != "" {
		go func() {
			gctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			s.recordBackground(gctx, s.refreshGuide(gctx))
		}()
	}
	return s.FreeboxStatus(ctx, p)
}

func validGuideURL(u string) error {
	if u == "" {
		return nil
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || len(u) > 2000 {
		return invalid("xmltv_url", "adresse http(s) d'un guide XMLTV")
	}
	return nil
}

// ---------- admin: pairing ----------

// StartPairing asks the box for access. The owner confirms on the Freebox
// Server's screen; the service polls in the background and finishes the
// pairing (session, channel import) on its own.
func (s *Service) StartPairing(ctx context.Context, p identity.Principal) (FreeboxStatus, error) {
	if err := s.adminFreebox(p); err != nil {
		return FreeboxStatus{}, err
	}
	s.mu.Lock()
	if s.pairing != nil {
		s.mu.Unlock()
		return FreeboxStatus{}, ErrFreeboxPairingPending
	}
	// Reserve the slot before network calls.
	pr := &pairing{done: make(chan struct{})}
	s.pairing = pr
	s.mu.Unlock()
	release := func() {
		s.mu.Lock()
		if s.pairing == pr {
			s.pairing = nil
		}
		s.mu.Unlock()
		close(pr.done)
	}

	c, err := s.cfg.NewClient(s.cfg.BoxHost)
	if err != nil {
		release()
		return FreeboxStatus{}, err
	}
	info, err := c.Discover(ctx)
	if err != nil {
		release()
		return FreeboxStatus{}, boxErr(err)
	}
	token, track, err := c.RequestAuthorization(ctx, freebox.AppInfo{AppName: "ProtoFlix", AppVersion: s.cfg.AppVersion, DeviceName: s.deviceName()})
	if err != nil {
		release()
		return FreeboxStatus{}, boxErr(err)
	}

	pctx, cancel := context.WithTimeout(context.Background(), s.cfg.PairingTimeout)
	s.mu.Lock()
	pr.cancel, pr.expires = cancel, s.now().Add(s.cfg.PairingTimeout)
	s.outcome = ""
	s.mu.Unlock()
	go func() {
		s.pollPairing(pctx, c, info, token, track)
		cancel()
		release()
		s.publishStatus(context.Background())
	}()
	s.publishStatus(ctx)
	return s.FreeboxStatus(ctx, p)
}

// CancelPairing stops waiting for the owner (the request on the box's
// screen expires by itself).
func (s *Service) CancelPairing(ctx context.Context, p identity.Principal) (FreeboxStatus, error) {
	if err := s.adminFreebox(p); err != nil {
		return FreeboxStatus{}, err
	}
	s.mu.Lock()
	pr := s.pairing
	s.mu.Unlock()
	if pr != nil && pr.cancel != nil {
		pr.cancel()
		<-pr.done
	}
	return s.FreeboxStatus(ctx, p)
}

func (s *Service) pollPairing(ctx context.Context, c *freebox.Client, info freebox.Info, token string, track int) {
	t := time.NewTicker(s.cfg.PollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.log.InfoContext(ctx, "freebox pairing stopped", slog.Any("reason", ctx.Err()))
			return
		case <-t.C:
		}
		st, err := c.AuthorizationStatus(ctx, track)
		if err != nil {
			s.log.WarnContext(ctx, "freebox pairing status", slog.Any("error", boxErr(err)))
			continue // transient; the deadline ends the wait
		}
		switch st {
		case freebox.StatusPending:
			continue
		case freebox.StatusGranted:
			if err := s.finishPairing(ctx, c, info, token); err != nil {
				s.log.ErrorContext(ctx, "freebox pairing could not finish", slog.Any("error", err))
			}
			return
		default: // denied, timeout, unknown
			s.log.InfoContext(ctx, "freebox pairing refused", slog.String("status", st))
			s.mu.Lock()
			if st == freebox.StatusDenied {
				s.outcome = StateDenied
			}
			s.mu.Unlock()
			return
		}
	}
}

func (s *Service) finishPairing(ctx context.Context, c *freebox.Client, info freebox.Info, token string) error {
	c.SetAppToken(token)
	if _, err := c.OpenSession(ctx); err != nil {
		return boxErr(err)
	}
	src, ok, err := s.cfg.Store.Freebox(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	if !ok {
		// A new pairing gets the free French guide right away: channels
		// without programmes look broken. The admin can change or clear it.
		src = Source{ID: id.New(), Kind: KindFreebox, Scope: ScopeAll, EPG: true, MaxStreams: 2, XMLTVURL: s.cfg.DefaultGuideURL, CreatedAt: now}
	}
	sealed, err := s.cfg.Box.Seal([]byte(token), tokenAD(src.ID))
	if err != nil {
		return err
	}
	src.Host, src.Model, src.BoxUID = c.Host(), info.Model(), info.UID
	src.State, src.AppTokenSealed, src.LastError, src.UpdatedAt = StateLinked, sealed, "", now
	if err := s.cfg.Store.SaveSource(ctx, src); err != nil {
		return err
	}
	s.mu.Lock()
	s.client = c
	s.outcome = ""
	s.mu.Unlock()
	if s.cfg.Hub != nil {
		s.cfg.Hub.SetMax(src.MaxStreams)
	}
	s.log.InfoContext(ctx, "freebox paired", slog.String("model", src.Model))
	s.notifySources(ctx)

	s.recordBackground(ctx, s.importChannels(ctx))
	if src.EPG && src.XMLTVURL != "" {
		s.recordBackground(ctx, s.refreshGuide(ctx))
	}
	return nil
}

func tokenAD(sourceID id.ID) []byte { return secretbox.AD("tv_sources", "app_token", sourceID.Bytes()) }

// Unpair forgets the box: streams stop, channels and guide are removed.
// The app stays listed in Freebox OS until the owner removes it there.
func (s *Service) Unpair(ctx context.Context, p identity.Principal) error {
	if err := s.adminFreebox(p); err != nil {
		return err
	}
	if s.cfg.Hub != nil {
		s.cfg.Hub.StopAll()
	}
	s.mu.Lock()
	c := s.client
	s.client, s.outcome = nil, ""
	s.mu.Unlock()
	if c != nil {
		lctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_ = c.Logout(lctx)
		cancel()
	}
	src, ok, err := s.cfg.Store.Freebox(ctx)
	if err != nil || !ok {
		return err
	}
	if err := s.cfg.Store.DeleteSource(ctx, src.ID); err != nil {
		return err
	}
	s.publishStatus(ctx)
	s.notifySources(ctx)
	return nil
}

// ---------- background ----------

// Run loads the saved pairing and holds the service until ctx ends.
// Channel and guide refreshes run as jobs (see JobHandlers).
func (s *Service) Run(ctx context.Context) error {
	s.mu.Lock()
	s.started = true
	on := s.freeboxOn
	s.mu.Unlock()
	if on {
		s.loadLogged(ctx)
	}
	<-ctx.Done()
	return nil
}

func (s *Service) loadLogged(ctx context.Context) {
	if err := s.load(ctx); err != nil {
		s.log.WarnContext(ctx, "freebox not loaded", slog.Any("error", err))
		s.publishStatus(ctx)
	}
}

func (s *Service) load(ctx context.Context) error {
	src, ok, err := s.cfg.Store.Freebox(ctx)
	if err != nil || !ok || src.State != StateLinked {
		return err
	}
	if s.cfg.Hub != nil {
		s.cfg.Hub.SetMax(src.MaxStreams)
	}
	token, err := s.cfg.Box.Open(src.AppTokenSealed, tokenAD(src.ID))
	if err != nil {
		src.State, src.LastError, src.UpdatedAt = StateDenied, ErrFreeboxTokenLost.Message, s.now()
		_ = s.cfg.Store.SaveSource(ctx, src)
		return ErrFreeboxTokenLost
	}
	c, err := s.cfg.NewClient(src.Host)
	if err != nil {
		return err
	}
	c.SetAppToken(string(token))
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	_, _ = c.Discover(dctx) // refines the API prefix; v4 works meanwhile
	cancel()
	s.mu.Lock()
	s.client = c
	s.mu.Unlock()
	return nil
}

// recordBackground keeps the last background failure for the admin page.
func (s *Service) recordBackground(ctx context.Context, err error) {
	if err == nil {
		return
	}
	s.log.WarnContext(ctx, "live tv refresh failed", slog.Any("error", err))
	src, ok, lerr := s.cfg.Store.Freebox(ctx)
	if lerr != nil || !ok {
		return
	}
	var de *Error
	msg := "échec de la mise à jour"
	if errors.As(err, &de) {
		msg = de.Message
	}
	src.LastError, src.UpdatedAt = msg, s.now()
	_ = s.cfg.Store.SaveSource(ctx, src)
	s.publishStatus(ctx)
}

// RefreshChannels imports the multiposte playlist now.
func (s *Service) RefreshChannels(ctx context.Context, p identity.Principal) (FreeboxStatus, error) {
	if err := s.adminFreebox(p); err != nil {
		return FreeboxStatus{}, err
	}
	if err := s.importChannels(ctx); err != nil {
		return FreeboxStatus{}, err
	}
	return s.FreeboxStatus(ctx, p)
}

// RefreshGuide imports the XMLTV guide now.
func (s *Service) RefreshGuide(ctx context.Context, p identity.Principal) (FreeboxStatus, error) {
	if err := s.adminFreebox(p); err != nil {
		return FreeboxStatus{}, err
	}
	if err := s.refreshGuide(ctx); err != nil {
		return FreeboxStatus{}, err
	}
	return s.FreeboxStatus(ctx, p)
}

func (s *Service) linked(ctx context.Context) (Source, *freebox.Client, error) {
	src, ok, err := s.cfg.Store.Freebox(ctx)
	if err != nil {
		return Source{}, nil, err
	}
	s.mu.Lock()
	c := s.client
	s.mu.Unlock()
	if !ok || src.State != StateLinked || c == nil {
		return src, nil, ErrFreeboxNotPaired
	}
	return src, c, nil
}

func (s *Service) importChannels(ctx context.Context) error {
	src, c, err := s.linked(ctx)
	if err != nil {
		return err
	}
	// Network first, outside any transaction: the box's bouquet (what the
	// subscription includes, with logos), else the multiposte playlist.
	var missing []string
	list, err := func() ([]freebox.Channel, error) {
		bq, err := c.Bouquet(ctx)
		if err != nil {
			return nil, err
		}
		names, err := c.TVChannels(ctx)
		if err != nil {
			return nil, err
		}
		chs, notShared := freebox.Lineup(bq, names, c.Host())
		if len(chs) == 0 {
			return nil, errors.New("empty bouquet")
		}
		missing = notShared
		return chs, nil
	}()
	if err != nil {
		s.log.InfoContext(ctx, "freebox bouquet unavailable, using the multiposte playlist", slog.Any("error", err))
		if list, err = c.Playlist(ctx); err != nil {
			return boxErr(err)
		}
	}
	s.mu.Lock()
	s.notMultiposte = missing
	s.mu.Unlock()
	existing, err := s.cfg.Store.Channels(ctx)
	if err != nil {
		return err
	}
	byKey := map[string]id.ID{}
	for _, ch := range existing {
		if ch.SourceID == src.ID {
			byKey[channelKey(ch.Service, ch.Number)] = ch.ID
		}
	}
	now := s.now()
	chs := make([]Channel, 0, len(list))
	for _, fc := range list {
		cid, ok := byKey[channelKey(fc.Service, fc.Number)]
		if !ok {
			cid = id.New()
		}
		ch := Channel{ID: cid, SourceID: src.ID, Number: fc.Number, Name: fc.Name, Service: fc.Service, UpdatedAt: now}
		for _, v := range fc.Variants {
			ch.Variants = append(ch.Variants, Variant{Quality: v.Quality, URL: v.URL})
		}
		chs = append(chs, ch)
	}
	if err := s.cfg.Store.ReplaceChannels(ctx, src.ID, chs); err != nil {
		return err
	}
	// Re-read: the source may have changed while the playlist downloaded.
	src, _, err = s.linked(ctx)
	if err != nil {
		return err
	}
	src.LastSyncAt, src.LastError, src.UpdatedAt = now, "", now
	if err := s.cfg.Store.SaveSource(ctx, src); err != nil {
		return err
	}
	s.publishStatus(ctx)
	return nil
}

func channelKey(service string, number int) string {
	if service != "" {
		return "s:" + service
	}
	return fmt.Sprintf("n:%d", number)
}

const maxGuideBytes = 256 << 20

func (s *Service) refreshGuide(ctx context.Context) error {
	src, ok, err := s.cfg.Store.Freebox(ctx)
	if err != nil || !ok {
		return err
	}
	return s.refreshGuideFor(ctx, src)
}

// refreshGuideFor imports the XMLTV guide of one source. Guide channels are
// matched on the playlist's tvg-id first, then the channel number (Freebox
// line-up), then the normalised name.
func (s *Service) refreshGuideFor(ctx context.Context, src Source) error {
	if src.XMLTVURL == "" {
		return nil
	}
	chs, err := s.cfg.Store.Channels(ctx)
	if err != nil {
		return err
	}
	byGuideID := map[string]id.ID{}
	byNumber := map[int]id.ID{}
	byName := map[string]id.ID{}
	for _, c := range chs {
		if c.SourceID != src.ID {
			continue
		}
		if c.GuideID != "" {
			byGuideID[strings.ToLower(c.GuideID)] = c.ID
		}
		if src.Kind == KindFreebox {
			byNumber[c.Number] = c.ID
		}
		if n := NormalizeName(c.Name); n != "" {
			if _, dup := byName[n]; !dup {
				byName[n] = c.ID
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.XMLTVURL, nil)
	if err != nil {
		return ErrGuideFetch
	}
	req.Header.Set("User-Agent", "ProtoFlix/"+s.cfg.AppVersion)
	guide := s.cfg.GuideClient
	if guide == nil {
		// A playlist may name its guide: then the address is not the admin's choice.
		guide = s.publicFetch(src.AllowLocal || src.Kind != KindM3U)
	}
	resp, err := guide.Do(req)
	if err != nil {
		return ErrGuideFetch.with("le guide XMLTV ne répond pas")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrGuideFetch.with(fmt.Sprintf("le guide XMLTV répond HTTP %d", resp.StatusCode))
	}
	body := bufio.NewReader(io.LimitReader(resp.Body, maxGuideBytes))
	var r io.Reader = body
	if magic, _ := body.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(body)
		if err != nil {
			return ErrGuideFetch.with("le guide XMLTV compressé est illisible")
		}
		defer gz.Close()
		r = io.LimitReader(gz, maxGuideBytes)
	}

	now := s.now()
	from, to := now.Add(-6*time.Hour), now.Add(8*24*time.Hour)
	mapping := map[string]id.ID{}
	var progs []Programme
	err = ParseXMLTV(r, func(xc XMLTVChannel) {
		if cid, ok := byGuideID[strings.ToLower(xc.ID)]; ok {
			mapping[xc.ID] = cid
			return
		}
		if cid, ok := byNumber[xc.LCN]; ok && xc.LCN > 0 {
			mapping[xc.ID] = cid
			return
		}
		for _, n := range xc.Names {
			if cid, ok := byName[NormalizeName(n)]; ok {
				mapping[xc.ID] = cid
				return
			}
		}
	}, func(xp XMLTVProgramme) {
		cid, ok := mapping[xp.Channel]
		if !ok || !xp.Stop.After(from) || !xp.Start.Before(to) || len(progs) >= maxGuideProgrammes {
			return
		}
		progs = append(progs, Programme{
			ID: id.NewAt(xp.Start), ChannelID: cid, Start: xp.Start, End: xp.Stop,
			Title: xp.Title, Subtitle: xp.SubTitle, Description: xp.Desc, Category: xp.Category, Icon: xp.Icon,
		})
	})
	if err != nil {
		return ErrGuideFetch.with("le guide XMLTV est mal formé")
	}
	if err := s.cfg.Store.ReplaceGuide(ctx, src.ID, progs); err != nil {
		return err
	}
	cur, ok, err := s.cfg.Store.Source(ctx, src.ID)
	if err != nil || !ok {
		return err
	}
	cur.LastGuideAt, cur.LastError, cur.UpdatedAt = now, "", now
	s.log.InfoContext(ctx, "tv guide imported", slog.String("source", cur.Kind), slog.Int("programmes", len(progs)), slog.Int("channels_matched", len(mapping)))
	if err := s.cfg.Store.SaveSource(ctx, cur); err != nil {
		return err
	}
	s.publishStatus(ctx)
	return nil
}

// ---------- viewers ----------

// activeSources returns the sources whose channels are shown: the paired
// Freebox and the playlists switched on.
func (s *Service) activeSources(ctx context.Context) (map[id.ID]Source, error) {
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		return nil, err
	}
	out := map[id.ID]Source{}
	for _, src := range all {
		if !s.sourceOn(src) {
			continue
		}
		if (src.Kind == KindFreebox && src.State == StateLinked) || (src.Kind == KindM3U && src.State == StateActive) {
			out[src.ID] = src
		}
	}
	return out, nil
}

// listed gives the source of a channel that Channels would list: same checks as Watch, for
// its logo and its programmes' images too (audit V1, 4.3). A disabled playlist, or a Freebox
// channel outside the TNT set, gives nothing, even to whoever knows the identifier.
func (s *Service) listed(ctx context.Context, ch Channel) (Source, bool, error) {
	srcs, err := s.activeSources(ctx)
	if err != nil {
		return Source{}, false, err
	}
	src, ok := shown(srcs, ch)
	return src, ok, nil
}

// shown reports whether a channel of an active source is listed.
func shown(srcs map[id.ID]Source, c Channel) (Source, bool) {
	src, ok := srcs[c.SourceID]
	return src, ok && (src.Kind != KindFreebox || visible(src, c))
}

// Channels lists the channels this viewer can watch, with now and next.
func (s *Service) Channels(ctx context.Context, p identity.Principal) ([]ChannelView, error) {
	if err := s.viewerOn(p); err != nil {
		return nil, err
	}
	srcs, err := s.activeSources(ctx)
	if err != nil {
		return nil, err
	}
	out := []ChannelView{}
	if len(srcs) == 0 {
		return out, nil
	}
	chs, err := s.cfg.Store.Channels(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	progs, err := s.cfg.Store.Programmes(ctx, now, now.Add(12*time.Hour))
	if err != nil {
		return nil, err
	}
	byChannel := map[id.ID][]Programme{}
	for _, pg := range progs {
		byChannel[pg.ChannelID] = append(byChannel[pg.ChannelID], pg)
	}
	for _, c := range chs {
		src, ok := shown(srcs, c)
		if !ok {
			continue
		}
		v, ok := pickVariant(p, c)
		if !ok {
			continue
		}
		cv := ChannelView{ID: id.Encode(id.Channel, c.ID), Number: c.Number, Name: c.Name, Quality: v.Quality, Source: src.Kind}
		if src.Kind == KindM3U {
			cv.Category, cv.Group, cv.SourceName = "iptv", c.Group, src.Name
		} else {
			cv.Category = CategoryOf(c.Number)
		}
		if c.Service != "" || c.Logo != "" {
			cv.Logo = "/api/v1/tv/channels/" + cv.ID + "/logo"
		}
		for _, pg := range byChannel[c.ID] {
			view := programmeView(pg)
			if !pg.Start.After(now) && cv.Now == nil {
				cv.Now = &view
			} else if pg.Start.After(now) && cv.Next == nil {
				cv.Next = &view
				break
			}
		}
		out = append(out, cv)
	}
	return out, nil
}

func programmeView(pg Programme) ProgrammeView {
	v := ProgrammeView{
		ID: id.Encode(id.Programme, pg.ID), ChannelID: id.Encode(id.Channel, pg.ChannelID),
		Start: pg.Start, End: pg.End, Title: pg.Title, Subtitle: pg.Subtitle,
		Description: pg.Description, Category: pg.Category, Icon: pg.Icon,
	}
	if httpURL(pg.Icon) {
		v.Image = "/api/v1/tv/programmes/" + v.ID + "/image"
	}
	return v
}

// Guide returns programmes in [from, to) for the visible channels (at most
// 48 hours).
func (s *Service) Guide(ctx context.Context, p identity.Principal, from, to time.Time) ([]ProgrammeView, error) {
	if err := s.viewerOn(p); err != nil {
		return nil, err
	}
	if !to.After(from) || to.Sub(from) > 48*time.Hour {
		return nil, invalid("to", "la période doit durer entre 1 minute et 48 heures")
	}
	srcs, err := s.activeSources(ctx)
	if err != nil {
		return nil, err
	}
	out := []ProgrammeView{}
	if len(srcs) == 0 {
		return out, nil
	}
	chs, err := s.cfg.Store.Channels(ctx)
	if err != nil {
		return nil, err
	}
	listed := map[id.ID]bool{}
	for _, c := range chs {
		if _, ok := shown(srcs, c); ok {
			listed[c.ID] = true
		}
	}
	progs, err := s.cfg.Store.Programmes(ctx, from, to)
	if err != nil {
		return nil, err
	}
	for _, pg := range progs {
		if listed[pg.ChannelID] {
			out = append(out, programmeView(pg))
		}
	}
	return out, nil
}

var streamKey = regexp.MustCompile(`^(chn_[0-9A-Z]{26})-(uhd|hd|sd|ld|auto)$`)

// Watch starts (or joins) the live stream of a channel and returns where
// the HLS playlist is.
func (s *Service) Watch(ctx context.Context, p identity.Principal, channelID string) (WatchInfo, error) {
	if err := s.viewerOn(p); err != nil {
		return WatchInfo{}, err
	}
	if s.cfg.Hub == nil {
		return WatchInfo{}, ErrTVUnavailable
	}
	cid, err := id.Decode(id.Channel, channelID)
	if err != nil {
		return WatchInfo{}, ErrNotFound
	}
	srcs, err := s.activeSources(ctx)
	if err != nil {
		return WatchInfo{}, err
	}
	ch, ok, err := s.cfg.Store.Channel(ctx, cid)
	if err != nil {
		return WatchInfo{}, err
	}
	if !ok {
		return WatchInfo{}, ErrNotFound
	}
	src, ok := shown(srcs, ch)
	if !ok {
		return WatchInfo{}, ErrNotFound
	}
	v, ok := pickVariant(p, ch)
	if !ok {
		return WatchInfo{}, ErrNotFound
	}
	if !s.mayOpenStream(p) {
		return WatchInfo{}, ErrTunerBusy.with("trop de changements de chaîne en peu de temps : réessayez dans une minute")
	}
	encoded := id.Encode(id.Channel, ch.ID)
	key := encoded + "-" + v.Quality
	if src.Kind == KindM3U {
		// A playlist may only send the server to the Internet, or to its own host.
		if err := streamAllowed(ctx, src, v.URL); err != nil {
			return WatchInfo{}, ErrStreamFailed.with("l'adresse de ce flux est refusée (réseau local)")
		}
		// The server fetches http(s) streams itself (feed.go), each request
		// checked as this one: a module's streams may reach a tuner of the home,
		// a playlist's only when its admin allowed the local network.
		spec := StreamSpec{InputURL: v.URL, AllowLocal: src.AllowLocal || moduleOf(src) != ""}
		err = s.cfg.Hub.OpenSpec(ctx, key, spec, hubGroupPlaylist+src.ID.String(), src.MaxStreams)
	} else {
		err = s.cfg.Hub.Open(ctx, key, v.URL)
	}
	if err != nil {
		return WatchInfo{}, err
	}
	return WatchInfo{ChannelID: encoded, Playlist: "/api/v1/tv/streams/" + key + "/" + PlaylistName, Quality: v.Quality}, nil
}

// StreamFile opens a playlist or segment of a running stream.
func (s *Service) StreamFile(ctx context.Context, p identity.Principal, key, name string) (io.ReadSeekCloser, error) {
	if err := s.viewerOn(p); err != nil {
		return nil, err
	}
	m := streamKey.FindStringSubmatch(key)
	if m == nil || !allowedQuality(p, m[2]) {
		return nil, ErrNotFound
	}
	if s.cfg.Hub == nil {
		return nil, ErrNotFound
	}
	// The channel must still be one this viewer may open, as in Watch: a playlist disabled or deleted,
	// a scope narrowed, and the stream stops instead of living on as long as someone polls it
	// (audit V1, 4.3).
	if ok, err := s.stillShown(ctx, m[1]); err != nil {
		return nil, err
	} else if !ok {
		s.cfg.Hub.StopKey(key)
		return nil, ErrNotFound
	}
	return s.cfg.Hub.File(key, name)
}

// stillShown says whether a channel is still shown by an active source.
func (s *Service) stillShown(ctx context.Context, channelID string) (bool, error) {
	cid, err := id.Decode(id.Channel, channelID)
	if err != nil {
		return false, nil
	}
	srcs, err := s.activeSources(ctx)
	if err != nil {
		return false, err
	}
	ch, ok, err := s.cfg.Store.Channel(ctx, cid)
	if err != nil || !ok {
		return false, err
	}
	_, ok = shown(srcs, ch)
	return ok, nil
}

// ---------- recordings ----------

// Recordings lists the box's finished recordings, when the admin enabled them.
func (s *Service) Recordings(ctx context.Context, p identity.Principal) ([]RecordingView, error) {
	if err := s.viewerOn(p); err != nil {
		return nil, err
	}
	// The modules' recordings, then the box's.
	out := append([]RecordingView{}, s.moduleRecordings(ctx)...)
	if !s.kindOn(KindFreebox) {
		return out, nil // only the playlists are on: no box to ask
	}
	src, c, err := s.linked(ctx)
	if errors.Is(err, ErrFreeboxNotPaired) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if !src.PVR {
		return out, nil
	}
	recs, err := c.FinishedRecordings(ctx)
	if err != nil {
		return nil, boxErr(err)
	}
	for _, r := range recs {
		out = append(out, RecordingView{
			ID: recordingIDOf(src, string(r.ID)), Title: r.Name, Subtitle: r.Subname, Channel: r.ChannelName,
			Start: time.Unix(r.Start, 0).UTC(), End: time.Unix(r.End, 0).UTC(), Size: r.ByteSize, State: r.State,
		})
	}
	return out, nil
}

// recordingID derives a stable public ID from the box and its recording id.
func recordingIDOf(src Source, boxID string) string {
	sum := sha256.Sum256([]byte("freebox-recording\x00" + src.ID.String() + "\x00" + boxID))
	var u id.ID
	copy(u[:], sum[:16])
	return id.Encode(id.Recording, u)
}

// RecordingFile is an open recording, streamed from the box.
type RecordingFile struct {
	Body   io.ReadCloser
	Status int // 200 or 206
	Header http.Header
}

// OpenRecording streams a recording from the box (MPEG-TS), forwarding an
// optional Range header.
func (s *Service) OpenRecording(ctx context.Context, p identity.Principal, recordingID, rangeHeader string) (RecordingFile, error) {
	if err := s.viewerOn(p); err != nil {
		return RecordingFile{}, err
	}
	if f, ok, err := s.openModuleRecording(ctx, recordingID, rangeHeader); ok || err != nil {
		return f, err
	}
	if !s.kindOn(KindFreebox) {
		return RecordingFile{}, ErrModuleDisabled
	}
	src, c, err := s.linked(ctx)
	if err != nil {
		return RecordingFile{}, err
	}
	if !src.PVR {
		return RecordingFile{}, ErrNotFound
	}
	recs, err := c.FinishedRecordings(ctx)
	if err != nil {
		return RecordingFile{}, boxErr(err)
	}
	for _, r := range recs {
		if recordingIDOf(src, string(r.ID)) != recordingID || r.Path == "" {
			continue
		}
		resp, err := c.Download(ctx, r.Path, rangeHeader)
		if err != nil {
			return RecordingFile{}, boxErr(err)
		}
		h := http.Header{}
		for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
			if v := resp.Header.Get(k); v != "" {
				h.Set(k, v)
			}
		}
		if h.Get("Content-Type") == "" {
			h.Set("Content-Type", "video/mp2t")
		}
		return RecordingFile{Body: resp.Body, Status: resp.StatusCode, Header: h}, nil
	}
	return RecordingFile{}, ErrNotFound
}

// ---------- line-up helpers ----------

// CategoryOf files a channel by its number, as Free organises its line-up.
func CategoryOf(number int) string {
	switch {
	case number <= tntMax:
		return "tnt"
	case number < 200:
		return "entertainment"
	case number < 300:
		return "sport"
	case number < 400:
		return "kids"
	case number < 600:
		return "discovery"
	case number < 700:
		return "news"
	case number < 900:
		return "music"
	case number < 1000:
		return "regional"
	default:
		return "international"
	}
}

// ChannelLogo returns a channel's logo (PNG), fetched once from the box.
func (s *Service) ChannelLogo(ctx context.Context, p identity.Principal, channelID string) ([]byte, string, error) {
	if err := s.viewerOn(p); err != nil {
		return nil, "", err
	}
	cid, err := id.Decode(id.Channel, channelID)
	if err != nil {
		return nil, "", ErrNotFound
	}
	ch, ok, err := s.cfg.Store.Channel(ctx, cid)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", ErrNotFound
	}
	src, ok, err := s.listed(ctx, ch)
	if err != nil || !ok {
		return nil, "", ErrNotFound
	}
	if ch.Logo != "" {
		return s.playlistLogo(ctx, src, ch.Logo)
	}
	if ch.Service == "" {
		return nil, "", ErrNotFound
	}
	b, err := s.freeboxLogo(ctx, ch.Service)
	return b, "image/png", err
}

// freeboxLogo fetches a Freebox channel logo once.
func (s *Service) freeboxLogo(ctx context.Context, service string) ([]byte, error) {
	var err error
	uuid := freebox.LogoUUID(service)
	s.mu.Lock()
	b, cached := s.logos[uuid]
	c := s.client
	s.mu.Unlock()
	if cached {
		if b == nil {
			return nil, ErrNotFound
		}
		return b, nil
	}
	if c == nil {
		return nil, ErrNotFound
	}
	b, err = c.Logo(ctx, uuid)
	if err != nil && !errors.Is(err, freebox.ErrNoLogo) {
		return nil, ErrNotFound // box unreachable: try again on the next request
	}
	s.mu.Lock()
	if s.logos == nil {
		s.logos = map[string][]byte{}
	}
	s.logos[uuid] = b // nil when the box has none: not asked again
	s.mu.Unlock()
	if b == nil {
		return nil, ErrNotFound
	}
	return b, nil
}

// deviceName is the server's name as the box shows it at pairing.
func (s *Service) deviceName() string {
	if s.cfg.Name != nil {
		if n := s.cfg.Name(); n != "" {
			return n
		}
	}
	return s.cfg.ServerName
}
