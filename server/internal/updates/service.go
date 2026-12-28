package updates

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/storage"
)

// Files of the updates folder, shared with the root service.
const (
	requestFile  = "request.json"
	resultFile   = "result.json"
	downloadFile = "download.bin"
	FolderName   = "updates"
)

// Install layouts: how the server was installed, so what can replace it.
const (
	LayoutDeb = "deb"
	LayoutTar = "tar"
	// LayoutDocker: the image's two containers (docker.go), fed by the
	// archive of the tar layout.
	LayoutDocker = "docker"
	// LayoutWin: Windows' services and one folder for each version (windows.go,
	// ADR 0075). Its file is the setup program, read as an archive.
	LayoutWin = "win"
	// LayoutManual: files its administrator replaces by hand (a test bench, an
	// unusual service). It looks and announces, like any installation, and
	// never installs: no root service is there to do it (PROTOFLIX_SELF_UPDATE=check).
	LayoutManual = "manual"
)

// Policies.
const (
	PolicyNotify = "notify"
	PolicyAuto   = "auto"
)

// States of the service, as the admin screen shows them.
const (
	StateIdle        = "idle"
	StateAvailable   = "available"
	StateDownloading = "downloading"
	StateWaiting     = "waiting_for_playback"
	StateApplying    = "applying"
)

const (
	checkEvery = 24 * time.Hour
	tickEvery  = time.Minute
	askedWait  = 3 * time.Minute
	// freeMargin: what must stay free beyond the release itself.
	freeMargin = 200 << 20
)

// Domain errors, with their API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

// Errors of the service.
var (
	ErrDisabled   = &Error{"update_disabled", 409, "the updates module is disabled"}
	ErrNothing    = &Error{"update_none", 409, "no newer release is known"}
	ErrManual     = &Error{"update_manual", 409, "this installation is updated by hand"}
	ErrInProgress = &Error{"update_in_progress", 409, "an update is already in progress"}
	ErrNoArtifact = &Error{"update_no_artifact", 409, "this release has nothing for this machine"}
	// ErrNeedsSocket: under Docker, a release that comes as an image only, while
	// the updater does not have the Docker socket (or it does not answer).
	ErrNeedsSocket  = &Error{"update_needs_socket", 409, "this release comes as an image only: give the updater the Docker socket, or pull the image"}
	ErrNoSpace      = &Error{"update_no_space", 507, "not enough free disk space for this release"}
	ErrSourceFailed = &Error{"update_source_failed", 502, "the update source did not answer properly"}
)

// Options of the service.
type Options struct {
	Dir     string // the updates folder, inside the data folder
	Version string // of this binary
	Keys    []ed25519.PublicKey
	// Root is the project's root key: it signs the list of release keys
	// published beside the manifest (trust.go). nil: Keys only.
	Root   ed25519.PublicKey
	Layout string // "" when something else manages this installation
	Arch   string // default: this machine's
	Log    *slog.Logger
	Now    func() time.Time
	// Ask starts the updater once a request is there, where nothing watches for
	// it (Windows). nil under Linux: protoflix-update.path does.
	Ask func() error
	// AllowLocal lets the source be on this machine: tests only.
	AllowLocal bool
	// ClientsDir is the package's folder of apps (ADR 0063): with it, the server also takes newer
	// builds of the apps from the channel. "" leaves the apps to the package.
	ClientsDir string
	// AppSigners replaces the certificates the apps must be signed with, by platform: tests only.
	AppSigners map[string]string
}

// Settings are what the administrator chooses.
type Settings struct {
	Enabled     bool
	URL         string
	Policy      string
	WindowStart int // hours, local time; auto only
	WindowEnd   int
}

// Result is what the root service says of the last attempt.
type Result struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	OK         bool      `json:"ok"`
	RolledBack bool      `json:"rolled_back"`
	Error      string    `json:"error,omitempty"`
	FinishedAt time.Time `json:"finished_at"`
}

// Status is the admin view (UpdateStatus in the contract).
type Status struct {
	Current    string     `json:"current_version"`
	Managed    bool       `json:"managed"`
	Enabled    bool       `json:"enabled"`
	Policy     string     `json:"policy"`
	State      string     `json:"state"`
	Latest     *Release   `json:"latest"`
	Progress   float64    `json:"progress"`
	LastCheck  *time.Time `json:"last_check"`
	LastError  string     `json:"last_error,omitempty"`
	LastResult *Result    `json:"last_result"`
	// ManualInstall: it looks and announces, its administrator installs by hand (LayoutManual).
	ManualInstall bool `json:"manual_install"`
	// Apps are the native apps this server hands out, and their channel (ADR 0063).
	Apps []AppStatus `json:"apps"`
}

// Release is what the admin screen says of a release.
type Release struct {
	Version    string    `json:"version"`
	ReleasedAt time.Time `json:"released_at"`
	Notes      string    `json:"notes,omitempty"`
	SizeBytes  int64     `json:"size_bytes"`
}

// Service finds and fetches releases, and asks for their installation.
type Service struct {
	o    Options
	wake chan struct{}
	busy func(ctx context.Context) (bool, error)

	// op is held by whatever talks to the source.
	op sync.Mutex

	mu        sync.Mutex
	settings  Settings
	state     string
	latest    *Manifest
	raw, sig  []byte
	list      []byte // the root-signed key list that came with them
	progress  float64
	lastCheck time.Time
	lastErr   string
	asked     time.Time // when the root service was asked
	wanted    bool      // clicked: apply as soon as it may
	force     bool      // clicked, and playback may be cut
	said      bool      // why it does not update itself, written once
	apps      map[string]*appState
}

// New returns a service.
func New(o Options) *Service {
	if o.Arch == "" {
		o.Arch = runtime.GOARCH
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o, wake: make(chan struct{}, 1), state: StateIdle}
}

// SetBusy says how to know that someone is watching.
func (s *Service) SetBusy(f func(ctx context.Context) (bool, error)) { s.busy = f }

// Configure applies the administrator's choices.
func (s *Service) Configure(c Settings) {
	s.mu.Lock()
	s.settings = c
	s.mu.Unlock()
	s.nudge()
}

// ModulePolicy applies the administrator's choice to modules (ADR 0024): the daily
// search follows the same switch, on by default, and installing the same policy
// and hours, off by default.
func (s *Service) ModulePolicy() (check, install bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.settings
	return c.Enabled, c.Enabled && c.Policy == PolicyAuto && inWindow(s.o.Now().Hour(), c.WindowStart, c.WindowEnd)
}

// sayOnce writes, once after the start, why this server does not update itself,
// when it does not: the searches that never run would otherwise leave no trace.
func (s *Service) sayOnce(ctx context.Context, c Settings) {
	s.mu.Lock()
	said := s.said
	s.said = true
	s.mu.Unlock()
	if said {
		return
	}
	reason := ""
	switch {
	case !c.Enabled:
		reason = "looking is turned off by the administrator"
	case !s.trust().Usable():
		reason = "this build has no release keys"
	case s.o.Layout == "":
		reason = "this installation is managed elsewhere (Docker without its update agent, or started by hand)"
	case c.URL == "":
		reason = "no update source is set"
	}
	if reason == "" && s.o.Layout == LayoutManual {
		s.o.Log.InfoContext(ctx, "updates: looking, installed by hand", slog.String("source", c.URL), slog.String("version", s.o.Version))
		return
	}
	if reason == "" {
		return
	}
	apps := "the apps are not looked for either"
	if c.Enabled && c.URL != "" && s.appsUsable() {
		apps = "the apps are still looked for"
	}
	s.o.Log.InfoContext(ctx, "updates: this server does not update itself", slog.String("reason", reason), slog.String("apps", apps))
}

// Unavailable explains why this installation cannot update itself.
func (s *Service) Unavailable() string {
	switch {
	case !s.trust().Usable():
		return "Cette version n'a pas de clé de signature : elle ne peut pas vérifier une mise à jour."
	case s.o.Layout == "":
		return "Cette installation est gérée autrement (image Docker sans son conteneur de mise à jour, ou lancement manuel) : mettez-la à jour de la même façon."
	}
	return ""
}

func (s *Service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Status returns the admin view.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Current: s.o.Version, Managed: s.Unavailable() == "", ManualInstall: s.o.Layout == LayoutManual, Enabled: s.settings.Enabled, Policy: s.settings.Policy,
		State: s.state, Progress: s.progress, LastError: s.lastErr}
	if s.latest != nil {
		st.Latest = &Release{Version: s.latest.Version, ReleasedAt: s.latest.ReleasedAt, Notes: s.latest.Notes}
		if a, ok := s.latest.Artifacts[s.artifactName()]; ok {
			st.Latest.SizeBytes = a.Size
		}
	}
	if !s.lastCheck.IsZero() {
		t := s.lastCheck
		st.LastCheck = &t
	}
	if r, err := ReadResult(s.o.Dir); err == nil {
		st.LastResult = &r
	}
	st.Apps = s.appsStatus()
	return st
}

// ReadResult reads what the root service said last.
func ReadResult(dir string) (Result, error) {
	var r Result
	b, err := os.ReadFile(filepath.Join(dir, resultFile))
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

func (s *Service) artifactName() string { return ArtifactKind(s.o.Layout) + "-" + s.o.Arch }

// ArtifactKind is the kind of release file a layout installs: a container
// takes the server and the interface from the archive; an installation by
// hand is offered the archive too.
func ArtifactKind(layout string) string {
	if layout == LayoutManual && runtime.GOOS == "windows" {
		return LayoutWin
	}
	if layout == LayoutDocker || layout == LayoutManual {
		return LayoutTar
	}
	return layout
}

func (s *Service) client(stream bool) *outbound.Client {
	o := outbound.Options{AnyHost: true, Timeout: 30 * time.Second, MaxBody: 1 << 20, UserAgent: "ProtoFlix/" + s.o.Version}
	if stream {
		o.Stream = true
	}
	if s.o.AllowLocal {
		o.AllowPrivate, o.AllowHTTP = true, true
	}
	return outbound.New(o)
}

// Check asks the source for its latest release.
func (s *Service) Check(ctx context.Context) (Status, error) {
	if !s.op.TryLock() {
		return s.Status(), ErrInProgress
	}
	defer s.op.Unlock()
	err := s.check(ctx)
	if err == ErrDisabled && s.Unavailable() != "" {
		// The apps may still come from the channel when the server cannot update itself.
		s.mu.Lock()
		on := s.settings.Enabled
		s.lastCheck = s.o.Now()
		s.mu.Unlock()
		if on && s.appsUsable() {
			err = nil
		}
	}
	s.checkApps(ctx)
	s.nudge() // the apps due are taken by the loop
	if err != nil {
		return s.Status(), err
	}
	return s.Status(), nil
}

func (s *Service) check(ctx context.Context) error {
	s.mu.Lock()
	c := s.settings
	s.mu.Unlock()
	if !c.Enabled || c.URL == "" || s.Unavailable() != "" {
		return ErrDisabled
	}
	raw, sig, list, m, err := s.fetchManifest(ctx, c.URL)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastCheck = s.o.Now()
	if err != nil {
		s.lastErr = err.Error()
		s.o.Log.WarnContext(ctx, "updates: check failed", slog.Any("error", err))
		return ErrSourceFailed
	}
	s.lastErr = ""
	if !Newer(m.Version, s.o.Version) {
		s.o.Log.InfoContext(ctx, "updates: checked, nothing new", slog.String("source", c.URL), slog.String("version", s.o.Version))
		s.latest, s.raw, s.sig, s.list = nil, nil, nil, nil
		if s.state == StateAvailable {
			s.state = StateIdle
		}
		return nil
	}
	if err := m.Fresh(s.o.Now()); err != nil {
		s.lastErr = err.Error()
		s.o.Log.WarnContext(ctx, "updates: newer version refused", slog.String("version", m.Version), slog.Any("error", err))
		return ErrSourceFailed
	}
	if err := s.missing(&m); err != nil {
		s.lastErr = err.Msg
		return err
	}
	s.o.Log.InfoContext(ctx, "updates: checked, new version", slog.String("source", c.URL), slog.String("version", s.o.Version), slog.String("found", m.Version))
	s.latest, s.raw, s.sig, s.list = &m, raw, sig, list
	if s.state == StateIdle {
		s.state = StateAvailable
	}
	return nil
}

func (s *Service) trust() Trust {
	return Trust{Keys: s.o.Keys, Root: s.o.Root, State: filepath.Join(s.o.Dir, "keys-version")}
}

func (s *Service) fetchManifest(ctx context.Context, url string) (raw, sig, list []byte, m Manifest, err error) {
	hc := s.client(false)
	nc := http.Header{"Cache-Control": {"no-cache"}}
	r, err := hc.Get(ctx, url, nc)
	if err != nil {
		return nil, nil, nil, m, err
	}
	if r.Status != http.StatusOK {
		return nil, nil, nil, m, fmt.Errorf("manifest: HTTP %d", r.Status)
	}
	g, err := hc.Get(ctx, url+".sig", nc)
	if err != nil {
		return nil, nil, nil, m, err
	}
	if g.Status != http.StatusOK {
		return nil, nil, nil, m, fmt.Errorf("signature: HTTP %d", g.Status)
	}
	keys, list, err := s.resolveKeys(ctx, hc, url)
	if err != nil {
		return nil, nil, nil, m, err
	}
	if m, err = Verify(r.Body, g.Body, keys); err != nil {
		return nil, nil, nil, m, err
	}
	return r.Body, g.Body, list, m, nil
}

// releaseKeys are the keys a manifest of the source at url may be signed with.
func (s *Service) releaseKeys(ctx context.Context, hc *outbound.Client, url string) ([]ed25519.PublicKey, error) {
	keys, _, err := s.resolveKeys(ctx, hc, url)
	return keys, err
}

func (s *Service) resolveKeys(ctx context.Context, hc *outbound.Client, url string) (keys []ed25519.PublicKey, list []byte, err error) {
	// The list of release keys, when the root key is known: a source without
	// one leaves the keys of this build.
	if len(s.o.Root) != 0 {
		k, err := hc.Get(ctx, keysURL(url), http.Header{"Cache-Control": {"no-cache"}})
		if err != nil {
			return nil, nil, err
		}
		switch k.Status {
		case http.StatusOK:
			list = k.Body
		case http.StatusNotFound:
		default:
			return nil, nil, fmt.Errorf("keys: HTTP %d", k.Status)
		}
	}
	t := s.trust()
	before := t.seen()
	if keys, err = t.Resolve(list); err != nil {
		return nil, nil, err
	}
	if t.seen() > before {
		s.passKeys(ctx, list)
	}
	return keys, list, nil
}

// passKeys hands a newer list of release keys to the root service, without an update: it keeps its own
// highest list, which only moved when an update was installed (audit V1, 8.1). A request already waiting
// is left as it is: it carries the list too.
func (s *Service) passKeys(ctx context.Context, list []byte) {
	if s.o.Layout == LayoutManual {
		return // installed by hand: no root service reads it
	}
	path := filepath.Join(s.o.Dir, requestFile)
	if _, err := os.Lstat(path); err == nil {
		return
	}
	if err := os.MkdirAll(s.o.Dir, 0o750); err != nil {
		return
	}
	b, err := json.Marshal(Request{Keys: list})
	if err != nil {
		return
	}
	tmp := path + ".keys.tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return
	}
	if s.o.Ask != nil {
		_ = s.o.Ask() // else read at its next start
	}
	s.o.Log.InfoContext(ctx, "updates: a new list of release keys goes to the root service")
}

// Apply is the click: install the known release as soon as nobody is
// watching, or at once with force. It returns before the download ends.
func (s *Service) Apply(force bool) (Status, error) {
	s.mu.Lock()
	switch {
	case !s.settings.Enabled || s.Unavailable() != "":
		s.mu.Unlock()
		return s.Status(), ErrDisabled
	case s.o.Layout == LayoutManual:
		s.mu.Unlock()
		return s.Status(), ErrManual
	case s.latest == nil:
		s.mu.Unlock()
		return s.Status(), ErrNothing
	case s.state == StateApplying:
		s.mu.Unlock()
		return s.Status(), ErrInProgress
	}
	s.wanted, s.force = true, s.force || force
	s.mu.Unlock()
	s.nudge()
	return s.Status(), nil
}

// Run does the work until ctx ends.
func (s *Service) Run(ctx context.Context) {
	// Said at once, not at the first tick: a search started by the module may hold the lock then.
	s.mu.Lock()
	c := s.settings
	s.mu.Unlock()
	s.sayOnce(ctx, c)
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	if !s.op.TryLock() {
		return
	}
	defer s.op.Unlock()
	s.mu.Lock()
	c := s.settings
	due := s.lastCheck.IsZero() || s.o.Now().Sub(s.lastCheck) >= checkEvery
	s.mu.Unlock()
	if !c.Enabled {
		return
	}
	if due {
		if s.Unavailable() == "" {
			_ = s.check(ctx) // said in the status
		} else {
			s.mu.Lock()
			s.lastCheck = s.o.Now()
			s.mu.Unlock()
		}
		// The apps (ADR 0063) come from the channel even where the server cannot update itself.
		s.checkApps(ctx)
	}
	s.takeApps(ctx)
	if s.Unavailable() != "" || s.o.Layout == LayoutManual {
		return
	}
	s.mu.Lock()
	wanted := s.wanted || s.autoDue()
	force, m, raw, sig := s.force, s.latest, s.raw, s.sig
	applying := s.state == StateApplying
	s.mu.Unlock()
	if applying {
		s.watchApplying()
		return
	}
	if !wanted || m == nil {
		return
	}
	if err := s.install(ctx, m, raw, sig, force); err != nil && ctx.Err() == nil {
		s.mu.Lock()
		s.lastErr, s.wanted, s.force, s.state, s.progress = err.Error(), false, false, StateAvailable, 0
		s.mu.Unlock()
		s.o.Log.WarnContext(ctx, "updates: not installed", slog.String("version", m.Version), slog.Any("error", err))
	}
}

// autoDue: an automatic update waits for its hours, and leaves to a person what
// may break (another major version) or has already failed once. mu is held.
func (s *Service) autoDue() bool {
	c := s.settings
	if c.Policy != PolicyAuto || s.latest == nil || !sameMajor(s.latest.Version, s.o.Version) {
		return false
	}
	if r, err := ReadResult(s.o.Dir); err == nil && r.To == s.latest.Version && !r.OK {
		return false
	}
	return inWindow(s.o.Now().Hour(), c.WindowStart, c.WindowEnd)
}

func inWindow(h, start, end int) bool {
	if start <= end {
		return h >= start && h < end
	}
	return h >= start || h < end // over midnight
}

// missing says why this machine cannot install m, or nil.
func (s *Service) missing(m *Manifest) *Error {
	if _, ok := m.Artifacts[s.artifactName()]; ok || s.byImage(m) {
		return nil
	}
	if _, ok := m.Images[s.o.Arch]; ok && s.o.Layout == LayoutDocker {
		return ErrNeedsSocket
	}
	return ErrNoArtifact
}

// byImage reports whether the updater replaces the image for this release:
// then nothing is downloaded here, Docker pulls it.
func (s *Service) byImage(m *Manifest) bool {
	if s.o.Layout != LayoutDocker || !ImagesByAgent(s.o.Dir) {
		return false
	}
	_, ok := m.Images[s.o.Arch]
	return ok
}

func (s *Service) install(ctx context.Context, m *Manifest, raw, sig []byte, force bool) error {
	if err := os.MkdirAll(s.o.Dir, 0o750); err != nil {
		return err
	}
	if !s.byImage(m) {
		if err := s.missing(m); err != nil {
			return err
		}
		a := m.Artifacts[s.artifactName()]
		if err := s.download(ctx, a); err != nil {
			return err
		}
	}
	if !force && s.busy != nil {
		busy, err := s.busy(ctx)
		if err != nil {
			return err
		}
		if busy {
			s.setState(StateWaiting)
			return nil // the next tick looks again
		}
	}
	s.mu.Lock()
	list := s.list
	s.mu.Unlock()
	b, err := json.Marshal(Request{Manifest: raw, Signature: sig, Keys: list})
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.o.Dir, requestFile+".tmp")
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	s.mu.Lock()
	s.state, s.asked, s.wanted, s.force = StateApplying, s.o.Now(), false, false
	s.mu.Unlock()
	s.o.Log.InfoContext(ctx, "updates: installing", slog.String("version", m.Version))
	// The root service watches for this name: it stops this server next.
	if err := os.Rename(tmp, filepath.Join(s.o.Dir, requestFile)); err != nil {
		return err
	}
	if s.o.Ask != nil {
		if err := s.o.Ask(); err != nil {
			_ = os.Remove(filepath.Join(s.o.Dir, requestFile))
			return fmt.Errorf("the updater does not start: %w", err)
		}
	}
	return nil
}

// watchApplying notices a request nobody took: the root service is stopped by
// the time this could still run otherwise, so an old request means no service.
func (s *Service) watchApplying() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Refused before this server was stopped (an image that cannot be pulled, no
	// room, a broken apt): it still runs, and says why.
	if r, err := ReadResult(s.o.Dir); err == nil && !r.OK && r.Error != "" && !r.FinishedAt.Before(s.asked) {
		s.state, s.progress, s.lastErr = StateAvailable, 0, r.Error
		s.o.Log.Warn("updates: " + s.lastErr)
		return
	}
	req := filepath.Join(s.o.Dir, requestFile)
	if _, err := os.Stat(req); err != nil {
		return
	}
	if s.o.Now().Sub(s.asked) < askedWait {
		if s.o.Ask != nil {
			_ = s.o.Ask() // it was ending when it was asked
		}
		return
	}
	_ = os.Remove(req)
	s.state, s.progress = StateAvailable, 0
	s.lastErr = "the installer did not answer: is protoflix-update.path active?"
	if s.o.Ask != nil {
		s.lastErr = "the installer did not answer: is the ProtoFlixUpdate service there?"
	}
	s.o.Log.Warn("updates: " + s.lastErr)
}

func (s *Service) setState(st string) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

// download fetches the artifact, unless it is already here, whole and right.
func (s *Service) download(ctx context.Context, a Artifact) error {
	final := filepath.Join(s.o.Dir, downloadFile)
	if ok, err := fileMatches(final, a); err == nil && ok {
		return nil
	}
	if free, ok := storage.FreeBytes(s.o.Dir); ok && free < a.Size+freeMargin {
		return ErrNoSpace
	}
	s.setState(StateDownloading)
	// A deadline after the size: 10 min, and a minute more per 25 MiB (about 400 kB/s). A host that
	// sends a byte now and then would otherwise hold the updates for ever (audit V1, 8.1).
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute+time.Duration(a.Size/(25<<20))*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return err
	}
	resp, err := s.client(true).Do(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	part := final + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h, &progressWriter{s: s, total: a.Size}), io.LimitReader(resp.Body, a.Size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != a.Size || !sumIs(h, a.SHA256) {
		return errors.New("download: the file is not what the release announces")
	}
	return os.Rename(part, final)
}

type progressWriter struct {
	s     *Service
	total int64
	done  int64
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	p.s.mu.Lock()
	p.s.progress = float64(p.done) / float64(p.total)
	p.s.mu.Unlock()
	return len(b), nil
}

func fileMatches(path string, a Artifact) (bool, error) {
	st, err := os.Stat(path)
	if err != nil || st.Size() != a.Size {
		return false, err
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return sumIs(h, a.SHA256), nil
}

func sumIs(h hash.Hash, want string) bool { return hex.EncodeToString(h.Sum(nil)) == want }
