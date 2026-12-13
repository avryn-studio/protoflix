// Package store installs, updates and removes external modules (ADR 0024). It
// checks what comes in with package repo, keeps it under DATA_DIR/modules, and
// shows each installed module to the catalogue as package external runs it.
//
// It calls no one by itself: the only requests to a repository follow an
// administrator's action.
package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/outbound"
)

// OfficialID names the official repository as a source.
const OfficialID = "official"

// UnsignedID names the source of a file with no signature.
const UnsignedID = "file"

// UnofficialPrefix starts the id of every module that is not official. So a
// module from elsewhere can never take the place, the settings or the data of an
// official one, even one this server has never heard of.
const UnofficialPrefix = "x."

const (
	stateDirName = ".store"
	stateFile    = "state.json"
	stagedLife   = time.Hour
	maxStaged    = 4
	maxSources   = 16
)

func apiError(status int, code, msg string) *modules.Error {
	return &modules.Error{Code: code, Status: status, Msg: msg}
}

// Errors of the API. Their text is for the administrator's log; clients word them
// by code.
var (
	ErrBusy         = apiError(409, "module_store_busy", "another module operation is running")
	ErrCapabilities = apiError(409, "module_capabilities_changed", "this is not the version, or not what it may do, that was approved")
	ErrRisk         = apiError(428, "module_risk_not_accepted", "this module is not official: the risk must be accepted")
	ErrIDTaken      = apiError(409, "module_id_taken", "another module has this id")
	ErrOtherSource  = apiError(409, "module_other_source", "this module was installed from another source")
	ErrDowngrade    = apiError(409, "module_downgrade", "this is older than a version already installed")
	ErrNoPrevious   = apiError(409, "module_no_previous", "there is no previous version to go back to")
	ErrUnknownKey   = apiError(422, "module_unknown_key", "this file is signed by a key this server does not know")
	ErrRefused      = apiError(422, "module_refused", "this module failed its checks")
	ErrNoPlatform   = apiError(422, "module_no_platform", "this module does not exist for this machine")
	ErrUnreachable  = apiError(502, "module_repository_unreachable", "the repository cannot be read")
	ErrStaleFile    = apiError(404, "not_found", "this file is no longer waiting to be installed")
	ErrNotInstalled = apiError(404, "not_found", "this module is not installed")
	ErrNotOffered   = apiError(404, "not_found", "this source does not offer this module")
	ErrBadSource    = apiError(422, "validation_failed", "a source needs a name, an https address and a public key")
	ErrDataTooLarge = apiError(409, "module_data_too_large", "this module's data are too large to keep a copy of")
	ErrUseAdmin     = apiError(409, "module_use_administration", "this module is installed: update it from the administration, which can check it")
	ErrTooMany      = apiError(409, "module_too_many_sources", "too many sources")
)

// RolledBack is an update that failed its check. The previous version runs again.
type RolledBack struct {
	Version string
	Reason  string
}

func (e *RolledBack) Error() string { return "update failed its check: " + e.Reason }

// ErrorCode is the API code.
func (e *RolledBack) ErrorCode() string { return "module_update_rolled_back" }

// HTTPStatus is the HTTP status.
func (e *RolledBack) HTTPStatus() int { return 409 }

// Catalog is what the store asks of the module catalogue.
type Catalog interface {
	Has(moduleID string) bool
	Swap(ctx context.Context, m modules.Module) error
	ClearSettings(ctx context.Context, moduleID string) error
}

// Runner is an installed module as the catalogue runs it.
type Runner interface {
	modules.Module
	modules.Purger
	Close()
}

// Options configure a Store.
type Options struct {
	DataDir string
	// Launcher and LauncherArgs start a module (external.Options).
	Launcher     string
	LauncherArgs []string
	// OfficialURL and OfficialKey make the official repository. Without a key
	// there is no official source: nothing can pretend to be it.
	OfficialURL string
	OfficialKey ed25519.PublicKey
	Log         *slog.Logger
	Changed     func(moduleID string)
	// Purged runs once a module has been removed, however it ended, for what the
	// server keeps on its behalf.
	Purged func(ctx context.Context, moduleID string) error
	// Client replaces the restricted client (tests only).
	Client *outbound.Client
	// Build replaces external.New: the server puts its side of a point of extension
	// around a program, and tests their own.
	Build func(d external.Definition, execDir string, o external.Options) Runner
	// Now and Platform replace the clock and this machine (tests only).
	Now      func() time.Time
	Platform string
	// Surfaces and Forgets go to each module (external.Options).
	Surfaces external.SurfaceHost
	Forgets  external.Forgets
	// Sealer seals the secrets modules keep (external.Options).
	Sealer external.Sealer
	// Confined says whether Landlock keeps modules in their folders; nil asks
	// this machine. Without it, updates wait for a click (tests replace it).
	Confined func() bool
}

// Source is a repository an administrator added.
type Source struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	PublicKey string `json:"public_key"`
}

// Version is one installed version of a module.
type Version struct {
	Dir      string `json:"dir"` // relative to the module's folder
	Text     string `json:"text"`
	Sequence uint64 `json:"sequence"` // 0 for a file with no signature
	Tree     string `json:"tree"`
	// Release and Root prove a signed version again at each start.
	Release []byte `json:"release,omitempty"`
	Root    []byte `json:"root,omitempty"`
}

// install is an installed module.
type install struct {
	ID         string   `json:"id"`
	Source     string   `json:"source"`
	SourceName string   `json:"source_name"`
	Key        string   `json:"key,omitempty"` // of a repository other than the official one
	Current    Version  `json:"current"`
	Previous   *Version `json:"previous,omitempty"`
	// Pending is set while an update is tried: found at start, the server stopped
	// in the middle, and the update is gone back on.
	Pending *Version `json:"pending,omitempty"`
	// RollingBack is set while going back to Previous: found at start, it finishes.
	RollingBack bool `json:"rolling_back,omitempty"`
	// Fresh was installed with the server stopped: what an earlier module with this
	// id left in the settings goes when the catalogue is back.
	Fresh bool `json:"fresh,omitempty"`
}

// Event is something to audit that no request could: done with the server stopped,
// or by the server alone.
type Event struct {
	Action  string         `json:"action"`
	Details map[string]any `json:"details"`
}

func (i *install) official() bool { return i.Source == OfficialID }

// state is what survives a restart. Next to the modules rather than in the
// database: a server whose modules folder is gone only forgets its modules.
type state struct {
	Sources []Source            `json:"sources"`
	Install map[string]*install `json:"installed"`
	// Highest versions seen, for each source: never lowered, not even by a purge.
	Roots   map[string][]byte `json:"roots"`
	RootVer map[string]uint64 `json:"root_versions"`
	Indexes map[string]uint64 `json:"indexes"`
	Seqs    map[string]uint64 `json:"sequences"`
	// The key behind each floor: a stolen key that set a floor at the very top
	// would otherwise refuse every honest version, for good. Replaced or revoked,
	// its floor goes with it.
	IndexKey map[string]string `json:"index_keys"`
	SeqKey   map[string]string `json:"sequence_keys"`
	// The highest version each key signed, for each module: revoking the key behind the floor
	// brings it down to what the keys still trusted signed, not to zero (audit V1, 5.4).
	SeqsByKey map[string]map[string]uint64 `json:"sequences_by_key,omitempty"`
	// Revoked keys of each source only ever grow: a later root that forgets one
	// does not bring it back.
	Revoked map[string][]string `json:"revoked"`
	Events  []Event             `json:"events,omitempty"`
	// The last version of each module that an automatic update had to go back on.
	AutoFailed map[string]uint64 `json:"auto_failed,omitempty"`
}

// Store is safe for concurrent use. Only one operation changes modules at a time.
type Store struct {
	o       Options
	dir     string // DATA_DIR/modules
	client  *outbound.Client
	catalog Catalog

	op sync.Mutex // held for a whole operation, tried and never waited for

	mu      sync.Mutex
	st      state
	running map[string]Runner
	offers  map[string]offerSet // by source
	checked time.Time
	staged  map[string]*staged
	// autoWait holds back a version that could not go in, for a day: it costs a
	// download, and may restart the module.
	autoWait map[string]time.Time
}

// New opens the store. A damaged state file is an error for the store only: the
// caller goes on without modules.
func New(o Options) (*Store, error) {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Platform == "" {
		o.Platform = runtime.GOOS + "/" + runtime.GOARCH
	}
	if o.Build == nil {
		o.Build = func(d external.Definition, execDir string, eo external.Options) Runner {
			return external.New(d, execDir, eo)
		}
	}
	s := &Store{o: o, dir: filepath.Join(o.DataDir, "modules"), client: o.Client,
		running: map[string]Runner{}, offers: map[string]offerSet{}, staged: map[string]*staged{}}
	if s.client == nil {
		s.client = outbound.New(outbound.Options{AnyHost: true, Stream: true, Timeout: 30 * time.Second,
			MaxBody: repo.MaxArchive, UserAgent: "ProtoFlix"})
	}
	if err := s.readState(); err != nil {
		return nil, err
	}
	return s, nil
}

// Close ends every program, at server shutdown.
func (s *Store) Close() {
	s.mu.Lock()
	running := make([]Runner, 0, len(s.running))
	for _, r := range s.running {
		running = append(running, r)
	}
	s.mu.Unlock()
	for _, r := range running {
		r.Close()
	}
}

// SetCatalog connects the catalogue, which is built from what Load returns.
func (s *Store) SetCatalog(c Catalog) {
	s.catalog = c
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for id, in := range s.st.Install {
		if !in.Fresh {
			continue
		}
		if err := c.ClearSettings(context.Background(), id); err != nil {
			s.o.Log.Error("modules: clearing old settings", slog.String("module", id), slog.Any("error", err))
			continue
		}
		in.Fresh, changed = false, true
	}
	if changed {
		if err := s.saveState(); err != nil {
			s.o.Log.Error("modules: saving state", slog.Any("error", err))
		}
	}
}

// addEvent keeps something to audit. s.mu is held; the caller saves.
func (s *Store) addEvent(action string, in *install, extra map[string]any) {
	d := map[string]any{"module": in.ID, "source": in.Source, "official": in.official(), "version": in.Current.Text}
	for k, v := range extra {
		d[k] = v
	}
	s.st.Events = append(s.st.Events, Event{Action: action, Details: d})
}

// DrainEvents hands over what is waiting to be audited. What the caller could not
// write goes back with PutBackEvents.
func (s *Store) DrainEvents() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.st.Events
	s.st.Events = nil
	if len(out) > 0 {
		if err := s.saveState(); err != nil {
			s.o.Log.Error("modules: saving state", slog.Any("error", err))
		}
	}
	return out
}

// PutBackEvents keeps events that could not be written.
func (s *Store) PutBackEvents(events []Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Events = append(events, s.st.Events...)
	if err := s.saveState(); err != nil {
		s.o.Log.Error("modules: saving state", slog.Any("error", err))
	}
}

func (s *Store) stateDir() string { return filepath.Join(s.dir, stateDirName) }

func (s *Store) stagingDir() string { return filepath.Join(s.stateDir(), "staging") }

func (s *Store) moduleDir(id string) string { return filepath.Join(s.dir, id) }

func (s *Store) dataDir(id string) string { return filepath.Join(s.moduleDir(id), "data") }

func (s *Store) readState() error {
	s.st = state{Install: map[string]*install{}, Roots: map[string][]byte{}, RootVer: map[string]uint64{},
		Indexes: map[string]uint64{}, Seqs: map[string]uint64{}, IndexKey: map[string]string{}, SeqKey: map[string]string{},
		Revoked: map[string][]string{}, SeqsByKey: map[string]map[string]uint64{}}
	b, err := os.ReadFile(filepath.Join(s.stateDir(), stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &s.st); err != nil {
		return fmt.Errorf("modules state: %w", err)
	}
	if s.st.SeqsByKey == nil {
		s.st.SeqsByKey = map[string]map[string]uint64{}
	}
	return nil
}

// saveState writes the state whole, or not at all. s.mu is held.
func (s *Store) saveState() error {
	if err := os.MkdirAll(s.stateDir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.stateDir(), "state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.stateDir(), stateFile))
}

// opWait is how long an operation waits for the one under way.
var opWait = 10 * time.Second

func (s *Store) tryOp() (func(), error) {
	// The server's own check, just after it starts, is short: wait for it
	// rather than refuse the administrator.
	for end := time.Now().Add(opWait); !s.op.TryLock(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			return nil, ErrBusy
		}
	}
	return s.op.Unlock, nil
}

// Load finishes what a stop interrupted and returns the installed modules.
// Taken ids belong to the built-in modules. Nothing here can stop the server:
// a module with something wrong shows as unavailable, for the administrator to
// see and remove.
func (s *Store) Load(taken []string) []modules.Module {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.RemoveAll(s.stagingDir())
	var out []modules.Module
	ids := make([]string, 0, len(s.st.Install))
	for id := range s.st.Install {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		in := s.st.Install[id]
		ok := s.recoverInterrupted(in)
		if slices.Contains(taken, id) {
			s.o.Log.Warn("modules: left out, the id is taken", slog.String("module", id))
			continue
		}
		if !ok {
			out = append(out, s.wrap(in, &broken{in: in, why: "une opération interrompue n'a pas pu être reprise : voir le journal du serveur"}))
			continue
		}
		out = append(out, s.wrap(in, s.build(in, in.Current)))
	}
	return out
}

// recoverInterrupted finishes or goes back on what a stop interrupted, and says
// whether the module can run. s.mu is held.
func (s *Store) recoverInterrupted(in *install) bool {
	_ = external.RemoveData(s.dataDir(in.ID) + ".update.tmp")
	switch {
	case in.RollingBack:
		if err := s.finishRollback(in); err != nil {
			s.o.Log.Error("modules: finishing a rollback", slog.String("module", in.ID), slog.Any("error", err))
			return false
		}
		s.addEvent("module.recovered", in, map[string]any{"interrupted": "rollback"})
	case in.Pending != nil:
		if !s.recoverPending(in) {
			return false
		}
		s.addEvent("module.recovered", in, map[string]any{"interrupted": "update"})
	default:
		// Stopped just after a success: the saved data become the way back.
		saved := s.dataDir(in.ID) + ".update"
		if _, err := os.Stat(saved); err == nil {
			if err := replaceDir(s.dataDir(in.ID)+".previous", saved); err != nil {
				s.o.Log.Warn("modules: keeping the previous data", slog.String("module", in.ID), slog.Any("error", err))
			}
		}
		return true
	}
	if err := s.saveState(); err != nil {
		s.o.Log.Error("modules: saving state", slog.Any("error", err))
	}
	return true
}

// recoverPending goes back on an update that a stop interrupted. If the data cannot
// be put back, it stays pending, to try again at the next start: the old program
// must not run on the new data. s.mu is held.
func (s *Store) recoverPending(in *install) bool {
	s.o.Log.Warn("modules: going back on an interrupted update", slog.String("module", in.ID))
	saved := s.dataDir(in.ID) + ".update"
	if _, err := os.Stat(saved); err == nil {
		if err := replaceDir(s.dataDir(in.ID), saved); err != nil {
			s.o.Log.Error("modules: restoring data", slog.String("module", in.ID), slog.Any("error", err))
			return false
		}
	}
	_ = os.RemoveAll(filepath.Join(s.moduleDir(in.ID), in.Pending.Dir))
	in.Pending = nil
	return true
}

// finishRollback puts the previous data and version in place. Each step can run
// again if a stop interrupts it. s.mu is held.
func (s *Store) finishRollback(in *install) error {
	prevData := s.dataDir(in.ID) + ".previous"
	if _, err := os.Stat(prevData); err == nil {
		if err := replaceDir(s.dataDir(in.ID), prevData); err != nil {
			return err
		}
	}
	leaving := in.Current
	if in.Previous != nil {
		in.Current = *in.Previous
	}
	in.Previous, in.RollingBack = nil, false
	if err := s.saveState(); err != nil {
		return err
	}
	if leaving.Dir != in.Current.Dir {
		_ = os.RemoveAll(filepath.Join(s.moduleDir(in.ID), leaving.Dir))
	}
	return nil
}

// build makes the module for one version, or one that says what is wrong. s.mu
// is held.
func (s *Store) build(in *install, v Version) Runner {
	dir := filepath.Join(s.moduleDir(in.ID), v.Dir)
	d, err := readDefinition(dir)
	if err == nil {
		err = d.LoadGraph(dir)
	}
	if err != nil {
		s.o.Log.Warn("modules: unavailable", slog.String("module", in.ID), slog.Any("error", err))
		return &broken{in: in, why: fmt.Sprintf("ce module ne peut pas être lu : %v", err), dir: dir}
	}
	id := in.ID
	o := external.Options{DataDir: s.o.DataDir, Launcher: s.o.Launcher, LauncherArgs: s.o.LauncherArgs,
		Log: s.o.Log.With(slog.String("component", "modules")), Changed: s.o.Changed,
		BeforeStart: func() error { return s.verifyFiles(id, v) }, Surfaces: s.o.Surfaces, Forgets: s.o.Forgets,
		Engines: s.Engine, Sealer: s.o.Sealer}
	if !in.official() {
		o.Unofficial = in.SourceName
	}
	r := s.o.Build(d, filepath.Join(dir, "bin"), o)
	s.running[id] = r
	return r
}

func readDefinition(dir string) (external.Definition, error) {
	f, err := os.Open(filepath.Join(dir, repo.ManifestName))
	if err != nil {
		return external.Definition{}, err
	}
	defer f.Close()
	return external.ParseDefinition(f)
}

// anchor is the key trusted for a source. s.mu is held.
func (s *Store) anchor(in *install) (ed25519.PublicKey, error) {
	if in.official() {
		if len(s.o.OfficialKey) == 0 {
			return nil, errors.New("ce serveur n'a pas la clé du dépôt officiel")
		}
		return s.o.OfficialKey, nil
	}
	return repo.ParseKey(in.Key)
}

// verifyFiles says whether a version on disk is what was signed or approved. It
// runs before each start of the program.
func (s *Store) verifyFiles(id string, v Version) error {
	s.mu.Lock()
	in := s.st.Install[id]
	if in == nil {
		s.mu.Unlock()
		return errors.New("ce module n'est plus installé")
	}
	want := v.Tree
	var err error
	if in.Source != UnsignedID {
		want, err = s.signedTree(in, v)
	}
	s.mu.Unlock()
	if err != nil {
		if errors.Is(err, repo.ErrRevoked) {
			return errors.New("la clé qui a signé cette version a été révoquée")
		}
		return errors.New("la signature de ce module n'est plus valable")
	}
	got, err := repo.TreeDigest(filepath.Join(s.moduleDir(id), v.Dir))
	if err != nil {
		return fmt.Errorf("les fichiers du module ne se lisent pas : %v", err)
	}
	if got != want {
		return errors.New("les fichiers du module ont changé depuis son installation : installez-le de nouveau")
	}
	return nil
}

// signedTree checks the signature kept with a version. s.mu is held.
func (s *Store) signedTree(in *install, v Version) (string, error) {
	key, err := s.anchor(in)
	if err != nil {
		return "", err
	}
	installRoot, err := repo.OpenRoot(v.Root, key, 0)
	if err != nil {
		return "", err
	}
	rel, err := repo.CheckInstalled(v.Release, installRoot, s.st.Revoked[in.Source])
	if err != nil {
		return "", err
	}
	a, ok := rel.Platforms[s.o.Platform]
	if !ok || rel.ID != in.ID {
		return "", errors.New("this release is not for this module and machine")
	}
	return a.Tree, nil
}

// installedModule is a module of the store in the catalogue.
type installedModule struct {
	Runner
	s  *Store
	id string
}

func (s *Store) wrap(in *install, r Runner) modules.Module {
	return &installedModule{Runner: r, s: s, id: in.ID}
}

// Notices of the program, when it has some.
func (m *installedModule) Notices() []modules.Notice {
	if n, ok := m.Runner.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Installation says where it comes from.
func (m *installedModule) Installation() modules.Installation {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	in := m.s.st.Install[m.id]
	if in == nil {
		return modules.Installation{}
	}
	out := modules.Installation{Version: in.Current.Text, Source: in.Source, SourceName: in.SourceName, Official: in.official()}
	if in.Previous != nil {
		out.PreviousVersion = in.Previous.Text
	}
	return out
}

// Purge removes the module altogether, keeping only what stops an older version
// from coming back.
func (m *installedModule) Purge(ctx context.Context) error {
	done, err := m.s.tryOp()
	if err != nil {
		return err
	}
	defer done()
	if err := m.Runner.Purge(ctx); err != nil {
		return err
	}
	m.s.mu.Lock()
	delete(m.s.st.Install, m.id)
	delete(m.s.running, m.id)
	if err := m.s.saveState(); err != nil {
		m.s.mu.Unlock()
		return err
	}
	err = external.RemoveData(m.s.moduleDir(m.id))
	m.s.mu.Unlock()
	if m.s.o.Purged != nil {
		if perr := m.s.o.Purged(ctx, m.id); perr != nil {
			return errors.Join(err, perr)
		}
	}
	return err
}

// broken is a module that cannot be read: the server keeps going, and the
// administrator sees it and can remove it.
type broken struct {
	in  *install
	why string
	dir string
}

func (b *broken) Manifest() modules.Manifest {
	return modules.Manifest{ID: b.in.ID, Name: b.in.ID, Description: b.in.SourceName, Category: "metadata", Support: "experimental"}
}
func (b *broken) Configure(context.Context, bool, map[string]any) {}
func (b *broken) Check(context.Context) error                     { return errors.New(b.why) }
func (b *broken) Unavailable() string                             { return b.why }
func (b *broken) Purge(context.Context) error                     { return nil }
func (b *broken) Close()                                          {}

// AddSource adds a repository of the administrator's choice. Nothing is fetched
// until asked for.
func (s *Store) AddSource(name, rawURL, key string) (Source, error) {
	name = strings.TrimSpace(name)
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		name == "" || len(name) > 80 || len(rawURL) > 500 {
		return Source{}, ErrBadSource
	}
	pub, err := repo.ParseKey(key)
	if err != nil {
		return Source{}, ErrBadSource
	}
	if len(s.o.OfficialKey) > 0 && pub.Equal(s.o.OfficialKey) {
		return Source{}, ErrBadSource // the official repository is not a third party
	}
	src := Source{ID: "src_" + repo.KeyID(pub), Name: name, URL: strings.TrimRight(u.String(), "/"), PublicKey: repo.FormatKey(pub)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.st.Sources) >= maxSources {
		return Source{}, ErrTooMany
	}
	if slices.ContainsFunc(s.st.Sources, func(o Source) bool { return o.ID == src.ID }) {
		return Source{}, ErrBadSource
	}
	s.st.Sources = append(s.st.Sources, src)
	if err := s.saveState(); err != nil {
		s.st.Sources = s.st.Sources[:len(s.st.Sources)-1]
		return Source{}, err
	}
	return src, nil
}

// RemoveSource forgets a repository. Its installed modules stay, and no longer
// get updates.
func (s *Store) RemoveSource(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.st.Sources, func(o Source) bool { return o.ID == id })
	if i < 0 {
		return ErrNotOffered
	}
	s.st.Sources = slices.Delete(s.st.Sources, i, i+1)
	delete(s.offers, id)
	return s.saveState()
}

// Confinement says what this machine can do, to show before an installation.
type Confinement struct {
	Files  bool   `json:"files"`
	Reason string `json:"reason,omitempty"`
}

func confinement() Confinement {
	c := sandbox.Current()
	return Confinement{Files: c.Files, Reason: c.Reason}
}

func randomName() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // crypto/rand does not fail
	return hex.EncodeToString(b)
}

// capabilityDigest sums what a module may do. The administrator's answer repeats
// it: what is installed is what was shown.
func capabilityDigest(d external.Definition) string {
	// Where its surfaces go and who sees them is part of what the administrator agrees to (audit V1, 5.2).
	type place struct {
		Name      string `json:"n"`
		Placement string `json:"p"`
		Audience  string `json:"a"`
	}
	places := make([]place, 0, len(d.Surfaces))
	for _, s := range d.Surfaces {
		places = append(places, place{s.Name, s.Placement, s.Audience})
	}
	b, _ := json.Marshal(struct {
		C      external.Capabilities `json:"c"`
		R      []string              `json:"r"`
		Roles  []string              `json:"roles,omitempty"`
		Places []place               `json:"places,omitempty"`
	}{d.Capabilities, d.Requires, d.Roles, places})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Described is an installed module made without code (ADR 0038): its name, and
// the folder of its current version, where its manifest, graph and images are.
type Described struct {
	ID          string
	Name        string
	Description string
	Dir         string
}

// DescribedModules lists the installed modules made without code, by name: the
// editor offers them as starting points, like its examples.
func (s *Store) DescribedModules() []Described {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Described
	for id, in := range s.st.Install {
		dir := filepath.Join(s.moduleDir(id), in.Current.Dir)
		d, err := readDefinition(dir)
		if err != nil || !d.IsDescribed() {
			continue
		}
		out = append(out, Described{ID: id, Name: d.Name, Description: d.Description, Dir: dir})
	}
	slices.SortFunc(out, func(a, b Described) int { return strings.Compare(a.Name, b.Name) })
	return out
}
