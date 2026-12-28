package external

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/surfaces"
)

const (
	helloTimeout = 10 * time.Second
	callTimeout  = 10 * time.Second
	stopTimeout  = 15 * time.Second
)

// Options are the same for every module of a server.
type Options struct {
	// DataDir is the server's; a module's data go in DataDir/modules/<id>/data.
	DataDir string
	// Launcher runs "<Launcher> <LauncherArgs...> <policy> -- <program>".
	Launcher     string
	LauncherArgs []string
	// Development marks modules loaded from a developer's folder, unsigned.
	Development bool
	// Unofficial names where a module comes from when it is not the official
	// repository: the administrator sees it, and it cannot call itself validated.
	Unofficial string
	// BeforeStart runs before each process, and stops the module with its error:
	// the files are checked against what was signed or approved.
	BeforeStart func() error
	Log         *slog.Logger
	// Changed tells the catalogue a module's state changed on its own.
	Changed func(moduleID string)
	// FetchClient replaces the restricted client of net.fetch (tests only).
	FetchClient *outbound.Client
	// Engines finds the engine of a described module, at each start: one installed
	// later is used without restarting the server.
	Engines EngineResolver
	// Backoff of the supervisor (tests only).
	MinBackoff, MaxBackoff time.Duration
	// Surfaces is the clients' registry (ADR 0030): a module with surfaces is in
	// it while enabled. Nil: no surface is offered.
	Surfaces SurfaceHost
	// Forgets holds the pseudonyms of accounts gone, for this module to forget
	// (internal/modules/subject). Nil: nothing to forget.
	Forgets Forgets
	// Sealer seals the secrets a module keeps (secret.seal, secret.open), bound
	// to the module: another one cannot open them. Nil: it keeps none.
	Sealer Sealer
}

// Sealer encrypts secrets (secretbox.Box).
type Sealer interface {
	Seal(plaintext, ad []byte) ([]byte, error)
	Open(sealed, ad []byte) ([]byte, error)
}

// Forgets is the waiting list of pseudonyms a module must forget.
type Forgets interface {
	Pending(ctx context.Context, moduleID string) ([]string, error)
	Forgotten(ctx context.Context, moduleID string, done []string) error
	Round() uint64
}

// SurfaceHost holds the modules shown in the clients.
type SurfaceHost interface {
	Add(p surfaces.Provider)
	Remove(module string)
}

// Module is an external module in the catalogue (modules.Module). Enabling it
// starts the program; disabling it ends the program and everything it started.
type Module struct {
	def     Definition
	execDir string
	dir     string // the module's folder: its manifest, graph and assets
	dataDir string
	o       Options
	log     *slog.Logger
	client  *outbound.Client

	mu       sync.Mutex
	settings map[string]any
	stop     context.CancelFunc // set while it should run
	finished chan struct{}      // closed once the last run has ended
	peer     *protocol.Peer     // the running process, once it said hello
	failure  string             // why the last run ended for good
	refused  string             // why this program will not be run again
	closed   bool               // ended for good: an update starts a new Module
	halted   string             // why the disk guard stopped it (diskguard.go)

	local     *outbound.Client // for the addresses in a setting
	localFor  string           // the setting's text it was made for
	localLAN  bool             // and whether the local network was allowed
	localKeys []string
	public    *outbound.Client // any public address (network_public), nil without

	sendMu      sync.Mutex // settings go one at a time, so the last one wins
	forgetMu    sync.Mutex // one delivery of the waiting list at a time
	forgotRound atomic.Uint64

	offered bool // its surfaces are in the registry

	served map[string]protocol.Handler // the program's calls the server answers beyond the common ones
}

// New returns a module; execDir holds its program.
func New(d Definition, execDir string, o Options) *Module {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	m := &Module{def: d, execDir: execDir, dir: filepath.Dir(execDir), o: o,
		dataDir: filepath.Join(o.DataDir, "modules", d.ID, "data"),
		log:     o.Log.With(slog.String("module", d.ID))}
	live.Store(m, struct{}{})
	switch {
	case o.FetchClient != nil:
		m.client = o.FetchClient
	case len(d.Capabilities.NetworkHosts) > 0:
		m.client = outbound.New(outbound.Options{Hosts: d.hosts(), Suffixes: d.suffixes(), Timeout: fetchTimeout, MaxBody: protocol.MaxFetchBody,
			MaxHeaderBytes: maxHeaderBytes, UserAgent: "ProtoFlix-module/" + d.ID, KeepUserAgent: true})
	}
	// Any public address: redirects followed between public hosts only.
	if d.Capabilities.NetworkPublic != nil && o.FetchClient == nil {
		m.public = outbound.New(outbound.Options{AnyHost: true, Timeout: fetchTimeout, MaxBody: protocol.MaxFetchBody,
			MaxHeaderBytes: maxHeaderBytes, UserAgent: "ProtoFlix-module/" + d.ID, KeepUserAgent: true})
	}
	return m
}

// Manifest declares the module. A module in development or from elsewhere cannot
// call itself validated: nobody here has validated it.
func (m *Module) Manifest() modules.Manifest {
	man := m.def.Manifest(m.dataDir)
	if m.o.Development || m.o.Unofficial != "" {
		man.Support = "experimental"
	}
	return man
}

// DataDir is the module's own folder. What the server finds there came from the
// module: it is no more trusted than the module.
func (m *Module) DataDir() string { return m.dataDir }

// fetchClient returns who may make this call. The addresses the administrator set
// have their own client, which may use plain HTTP (and the local network if he said
// the service is there: Sur mon réseau local), on those
// schemes, machines and ports only, without following a redirect: he named a service,
// not whatever it points to. restricted: the common rules on ports apply.
func (m *Module) fetchClient(u *url.URL) (client *outbound.Client, restricted bool) {
	if m.o.FetchClient != nil {
		return m.o.FetchClient, false
	}
	if c := m.def.Capabilities.NetworkConfigured; c != nil {
		m.mu.Lock()
		text, _ := m.settings[c.Setting].(string)
		lan, _ := m.settings[LocalNetworkKey].(bool)
		if text != m.localFor || lan != m.localLAN || m.local == nil {
			m.localFor, m.localLAN = text, lan
			m.localKeys, m.local = nil, nil
			var hosts []string
			for _, f := range strings.Fields(text) {
				if a, err := url.Parse(f); err == nil && a.Host != "" {
					if k := addressKey(a); k != "" {
						m.localKeys = append(m.localKeys, k)
						hosts = append(hosts, strings.ToLower(a.Host))
					}
				}
			}
			// Public addresses only, unless the administrator said the service is
			// on his local network; cloud metadata and this server, never.
			m.local = outbound.New(outbound.Options{Hosts: hosts, LocalNetwork: lan, AllowHTTP: true, NoRedirects: true, Timeout: fetchTimeout,
				MaxBody: protocol.MaxFetchBody, MaxHeaderBytes: maxHeaderBytes, UserAgent: "ProtoFlix-module/" + m.def.ID})
		}
		local, keys := m.local, m.localKeys
		m.mu.Unlock()
		if slices.Contains(keys, addressKey(u)) {
			return local, false
		}
	}
	if m.public != nil && !m.def.declares(u.Hostname()) {
		return m.public, true
	}
	return m.client, true
}

// addressKey is what makes two addresses the same service, "" for anything but
// plain HTTP and HTTPS.
func addressKey(u *url.URL) string {
	scheme, port := strings.ToLower(u.Scheme), u.Port()
	switch {
	case scheme != "http" && scheme != "https":
		return ""
	case port == "" && scheme == "http":
		port = "80"
	case port == "":
		port = "443"
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

// Unavailable says why this program cannot run here.
func (m *Module) Unavailable() string {
	if r := unsupported(); r != "" {
		return r
	}
	if m.def.IsDescribed() && m.engine() == nil {
		return noEngine
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refused
}

// Notices tell the administrator what stands apart about this module.
func (m *Module) Notices() []modules.Notice {
	var out []modules.Notice
	if m.o.Development {
		out = append(out, modules.Notice{Code: "development"})
	}
	if m.o.Unofficial != "" {
		out = append(out, modules.Notice{Code: "unofficial", Detail: m.o.Unofficial})
	}
	if c := sandbox.Current(); !c.Files {
		out = append(out, modules.Notice{Code: "no_confinement", Detail: c.Reason})
	}
	if r := sandbox.CgroupState(); r != "" && runtime.GOOS == "linux" {
		out = append(out, modules.Notice{Code: "no_limits", Detail: r})
	}
	return out
}

// Configure starts or stops the program, and gives it its settings. It returns
// at once: nothing here waits for a process.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.def.IsEngine() {
		return
	}
	m.settings = settings
	m.offer(enabled && m.refused == "" && unsupported() == "")
	switch {
	case enabled && m.stop == nil && m.refused == "" && unsupported() == "":
		m.begin()
	case !enabled && m.stop != nil:
		m.stop()
		m.stop = nil
		m.peer = nil // it is ending: switched on again at once, nobody must ask it
	case enabled && m.peer != nil:
		go m.sendSettings(m.peer)
	}
}

// begin starts a run, after the previous one has ended. m.mu is held.
func (m *Module) begin() {
	ctx, cancel := context.WithCancel(context.Background())
	previous := m.finished
	finished := make(chan struct{})
	m.stop, m.finished, m.failure, m.halted = cancel, finished, "", ""
	go func() {
		defer close(finished)
		if previous != nil {
			<-previous
		}
		if ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		m.failure = "" // what the previous run left, if it ended after this began
		m.mu.Unlock()
		failure := m.run(ctx)
		m.mu.Lock()
		if m.halted != "" && m.stop == nil {
			failure = "" // said already, by halt
		} else {
			m.failure = failure
		}
		m.mu.Unlock()
		if failure != "" {
			m.log.Warn("module stopped", slog.String("reason", failure))
			m.changed()
		}
	}()
}

func (m *Module) changed() {
	if m.o.Changed != nil {
		m.o.Changed(m.def.ID)
	}
}

// attach takes a new process's channel.
func (m *Module) attach(ctx context.Context, conn net.Conn) {
	greeted := make(chan struct{})
	var peer *protocol.Peer
	b := &broker{m: m, onHello: func() {
		close(greeted)
		m.mu.Lock()
		select {
		case <-peer.Done(): // gone already: its end has been handled
			m.mu.Unlock()
			return
		default:
			m.peer = peer
		}
		m.mu.Unlock()
		go func() {
			m.sendSettings(peer)
			m.forget(peer)
		}()
		go m.changed()
	}}
	peer = protocol.NewServerPeer(conn, b.handle)
	b.binary = peer.AllowBinary
	go func() {
		// A program that says nothing is not left holding a slot.
		select {
		case <-greeted:
		case <-peer.Done():
		case <-time.After(helloTimeout):
			m.log.WarnContext(ctx, "module did not say hello")
			peer.Close()
		}
	}()
	go func() {
		if err := peer.Run(ctx); err != nil {
			m.log.WarnContext(ctx, "module broke the protocol", slog.Any("error", err))
		}
		m.mu.Lock()
		if m.peer == peer {
			m.peer = nil
		}
		m.mu.Unlock()
	}()
}

// sendSettings gives the running process the latest settings.
func (m *Module) sendSettings(p *protocol.Peer) {
	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	m.mu.Lock()
	settings := m.settings
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if err := p.Call(ctx, protocol.MethodConfigure, protocol.Configure{Settings: settings}, nil); err != nil {
		m.log.Warn("module refused its settings", slog.String("code", errorCode(err)))
	}
}

func errorCode(err error) string {
	var e *protocol.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "connection"
}

// refuse marks this program as not to be run again, and ends it.
func (m *Module) refuse(why string) {
	m.mu.Lock()
	m.refused = why
	if m.stop != nil {
		m.stop()
		m.stop = nil
	}
	m.mu.Unlock()
	m.changed()
}

// Check asks the running program how it is. An enabled module that has not said
// hello after a while is in error, with what is known of why.
func (m *Module) Check(ctx context.Context) error {
	if m.def.IsEngine() {
		return nil // it runs on behalf of the described modules, never alone
	}
	ctx, cancel := context.WithTimeout(ctx, helloTimeout+callTimeout)
	defer cancel()
	p, err := m.waitReady(ctx)
	if err != nil {
		return err
	}
	// The settings just changed go first: the answer must be about them.
	m.sendSettings(p)
	cctx, ccancel := context.WithTimeout(ctx, callTimeout)
	defer ccancel()
	var r protocol.CheckResult
	if err := p.Call(cctx, protocol.MethodCheck, struct{}{}, &r); err != nil {
		return errors.New("le module ne répond pas")
	}
	// An empty text would read as healthy in the catalogue.
	text := protocol.Text(r.Message)
	switch r.State {
	case protocol.CheckOK:
		return nil
	case protocol.CheckSetup:
		if text == "" {
			text = "Ce module attend un réglage"
		}
		return modules.SetupNeeded(text)
	}
	if text == "" {
		text = "Le module signale une erreur"
	}
	return errors.New(text)
}

func (m *Module) waitReady(ctx context.Context) (*protocol.Peer, error) {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		m.mu.Lock()
		p, failure, refused, on := m.peer, m.failure, m.refused, m.stop != nil
		m.mu.Unlock()
		switch {
		case !on && refused == "" && failure == "":
			return nil, errors.New("le module est désactivé")
		case p != nil:
			return p, nil
		case refused != "":
			return nil, errors.New(refused)
		case failure != "":
			return nil, errors.New(failure)
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return nil, errors.New("le module ne démarre pas")
		}
	}
}

// Serve answers a call the program makes beyond the common ones, for a point of
// extension the server knows: the archives module reads its archive this way
// (ADR 0035, §6). The common calls cannot be taken over. The handler sees what
// the program sent and nothing else; the program is no more trusted for it.
func (m *Module) Serve(method string, h protocol.Handler) {
	switch method {
	case protocol.MethodHello, protocol.MethodLog, protocol.MethodFetch:
		panic("external: " + method + " is the broker's")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.served == nil {
		m.served = map[string]protocol.Handler{}
	}
	m.served[method] = h
}

func (m *Module) handler(method string) protocol.Handler {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.served[method]
}

// Call asks the running program, for a point of extension the server knows. The
// caller gives the time limit: some answers come from a slow service.
func (m *Module) Call(ctx context.Context, method string, params, result any) error {
	wait, cancel := context.WithTimeout(ctx, helloTimeout+callTimeout)
	defer cancel()
	p, err := m.waitReady(wait)
	if err != nil {
		return err
	}
	return p.Call(ctx, method, params, result)
}

// Purge erases the module's data. The program has stopped: the catalogue only
// purges a disabled module, and this waits for the end of the run.
func (m *Module) Purge(ctx context.Context) error {
	m.mu.Lock()
	running, finished := m.stop != nil, m.finished
	m.mu.Unlock()
	if running {
		return errors.New("external: the module is still enabled")
	}
	m.mu.Lock()
	m.offer(false)
	m.mu.Unlock()
	if finished != nil {
		select {
		case <-finished:
		case <-time.After(stopTimeout):
			return errors.New("external: the module did not stop")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := RemoveData(m.dataDir); err != nil {
		return fmt.Errorf("external: %w", err)
	}
	if err := sandbox.Forget(m.dataDir); err != nil {
		m.log.WarnContext(ctx, "module container kept", slog.Any("error", err))
	}
	return nil
}

// RemoveData erases a module's folder. The module wrote it and may be hostile: it
// can create a folder nobody can list, which alone would stop os.RemoveAll. The
// module has stopped, and links are never followed.
func RemoveData(dir string) error {
	if err := os.RemoveAll(dir); err == nil {
		return nil
	}
	openDirs(dir)
	return os.RemoveAll(dir)
}

func openDirs(dir string) {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return
	}
	_ = os.Chmod(dir, 0o700)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			openDirs(filepath.Join(dir, e.Name()))
		}
	}
}

// Close ends the program for good, at server shutdown or before an update, and
// waits for it to be gone.
func (m *Module) Close() {
	live.Delete(m)
	m.mu.Lock()
	m.closed = true
	m.offer(false)
	if m.stop != nil {
		m.stop()
		m.stop = nil
	}
	finished := m.finished
	m.mu.Unlock()
	if finished != nil {
		select {
		case <-finished:
		case <-time.After(stopTimeout):
		}
	}
}

// offer puts the module's surfaces in the clients, or takes them out. m.mu is held.
func (m *Module) offer(on bool) {
	if m.o.Surfaces == nil || len(m.def.Surfaces) == 0 || on == m.offered {
		return
	}
	m.offered = on
	if on {
		m.o.Surfaces.Add(m)
	} else {
		m.o.Surfaces.Remove(m.def.ID)
	}
}

// forget asks the program to drop what it keeps for accounts gone. A program that
// does not know the call keeps nothing per person: the list is cleared all the same.
func (m *Module) forget(p *protocol.Peer) {
	if m.o.Forgets == nil {
		return
	}
	m.forgetMu.Lock()
	defer m.forgetMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	round := m.o.Forgets.Round()
	pending, err := m.o.Forgets.Pending(ctx, m.def.ID)
	if err != nil {
		return
	}
	if len(pending) == 0 {
		m.forgotRound.Store(round)
		return
	}
	var done []string
	for _, s := range pending {
		err := p.Call(ctx, protocol.MethodSubjectForget, protocol.SubjectForget{Subject: s}, nil)
		if err != nil && !protocol.IsCode(err, protocol.CodeUnknown) {
			m.log.Warn("module did not forget an account", slog.String("code", errorCode(err)))
			break
		}
		done = append(done, s)
	}
	if len(done) == len(pending) {
		m.forgotRound.Store(round)
	}
	if len(done) > 0 {
		if err := m.o.Forgets.Forgotten(context.WithoutCancel(ctx), m.def.ID, done); err != nil {
			m.log.Warn("forgotten accounts not recorded", slog.Any("error", err))
		}
	}
}

// forgetIfNew delivers the waiting list when an account went since the last time.
func (m *Module) forgetIfNew() {
	if m.o.Forgets == nil || m.o.Forgets.Round() == m.forgotRound.Load() {
		return
	}
	m.mu.Lock()
	p := m.peer
	m.mu.Unlock()
	if p != nil {
		go m.forget(p)
	}
}
