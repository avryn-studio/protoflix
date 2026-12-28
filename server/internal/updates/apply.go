package updates

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"protoflix/server/internal/platform/mediaexec"
)

// Request is what the server leaves for the root service. Everything in it
// is untrusted until checked: the server could have been taken over.
type Request struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
	// Keys is the root-signed list of release keys (trust.go), checked here
	// again against this binary's own root key.
	Keys []byte `json:"keys,omitempty"`
}

// Installed files of each layout.
var layouts = map[string]struct{ Binary, Web, FFmpeg string }{
	LayoutDeb: {"/usr/bin/protoflix", "/usr/share/protoflix/web", "/usr/lib/protoflix/ffmpeg"},
	LayoutTar: {"/usr/local/bin/protoflix", "/usr/local/share/protoflix/web", "/usr/local/lib/protoflix/ffmpeg"},
}

// engineBeside is where the server looks for its engine launcher.
func engineBeside(binary string) string {
	if binary == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(binary), mediaexec.EngineLauncher)
}

// LayoutOf says how the running binary was installed, "" when by neither way.
func LayoutOf(exe string) string {
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	for name, l := range layouts {
		if exe == l.Binary {
			return name
		}
	}
	if installedVersion(exe) != "" {
		return LayoutWin
	}
	return ""
}

const (
	serviceName  = "protoflix.service"
	workerName   = "protoflix-worker.service" // ADR 0020: a machine that works for another server
	maxExtracted = 4 << 30
	healthWait   = 5 * time.Minute
)

// Applier installs a release, as root. Its fields are what tests replace.
type Applier struct {
	Work    string // root's own folder
	DataDir string
	Version string
	Keys    []ed25519.PublicKey
	// Root signs the list of release keys; State keeps, out of the server's
	// reach, the highest list version seen.
	Root  ed25519.PublicKey
	State string
	// Keep is root's folder that outlives an update: the journal of the one
	// under way and the .deb of the version in place (journal.go). "" for none.
	Keep   string
	Layout string
	Arch   string
	Binary string
	// Engine is the small launcher of the engines beside Binary
	// (mediaexec.EngineLauncher). It comes and goes with the server: the
	// server ignores one of another build.
	Engine string
	Web    string
	// FFmpeg is ProtoFlix's own, shipped with the server (ADR 0041).
	FFmpeg string
	// Run runs a command; Healthy waits for the server to answer in a version.
	Run     func(ctx context.Context, name string, args ...string) error
	Healthy func(ctx context.Context, version string) error
	// Installed reports the version of the server binary now in place, nil
	// to skip the check: a replace that left the old binary fails at once
	// instead of after the whole health wait, server down.
	Installed func(ctx context.Context) (string, error)
	// Owner gives the server's account, nil to leave files as they are.
	Owner func() (uid, gid int, err error)
	Now   func() time.Time
	// Stop and Start the server: systemd when nil, the app volume's hold
	// file in a container (docker.go).
	Stop, Start func(ctx context.Context) error
	// Place puts a release beside the one in service, and Switch has the
	// services run a version: Windows only (windows.go), where a program that
	// runs cannot be replaced.
	Place  func(file, version string) error
	Switch func(version string) error
	// Units are the services stopped and started around the installation:
	// those enabled here, the server, a remote worker, or both. nil: the server.
	Units []string
	// installing is the version being put in place; imageVersion, in a
	// container, the image's own.
	installing, imageVersion string
	// docker, in the updater container given the socket: it replaces the
	// image (image.go). self is this container.
	docker *dockerAPI
	self   string
	// setAside keeps the database a rollback replaces (asideSuffix): after an
	// interruption, nobody can say how old the copy is.
	setAside bool
}

// NewApplier returns the applier of this machine.
func NewApplier(dataDir, version string, keys []ed25519.PublicKey, exe, addr string) *Applier {
	layout := LayoutOf(exe)
	a := &Applier{Work: "/var/cache/protoflix-update", State: "/var/lib/protoflix-update/keys-version", Keep: "/var/lib/protoflix-update", DataDir: dataDir, Version: version, Keys: keys,
		Layout: layout, Arch: runtime.GOARCH, Now: time.Now,
		Binary: layouts[layout].Binary, Web: layouts[layout].Web, FFmpeg: layouts[layout].FFmpeg,
		Engine: engineBeside(layouts[layout].Binary),
		Run: func(ctx context.Context, name string, args ...string) error {
			c := exec.CommandContext(ctx, name, args...)
			c.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
			out, err := c.CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s: %w: %s", name, err, lastLine(out))
			}
			return nil
		},
		Owner: serverAccount,
	}
	a.Units = enabledUnits()
	a.Healthy = func(ctx context.Context, want string) error {
		// The server answers in its version; a worker has no address: it must
		// stay up, and the binary's version is checked beside (Installed).
		if slices.Contains(a.Units, serviceName) {
			if err := waitHealthy(ctx, addr, want); err != nil {
				return err
			}
		}
		if slices.Contains(a.Units, workerName) {
			return waitActive(ctx, a.Run, workerName)
		}
		return nil
	}
	if layout != LayoutDocker {
		a.Installed = func(ctx context.Context) (string, error) { return binaryVersion(ctx, a.Binary) }
	}
	return a
}

func (a *Applier) stop(ctx context.Context) error {
	if a.Stop != nil {
		return a.Stop(ctx)
	}
	return a.Run(ctx, "systemctl", append([]string{"stop"}, a.units()...)...)
}

func (a *Applier) start(ctx context.Context) error {
	if a.Start != nil {
		return a.Start(ctx)
	}
	return a.Run(ctx, "systemctl", append([]string{"start"}, a.units()...)...)
}

func (a *Applier) units() []string {
	if len(a.Units) == 0 {
		return []string{serviceName}
	}
	return a.Units
}

// enabledUnits are the package's services enabled on this machine: the
// server, unless only a remote worker is (a machine that works for another).
func enabledUnits() []string {
	var out []string
	for _, u := range []string{serviceName, workerName} {
		if exec.Command("systemctl", "is-enabled", "--quiet", u).Run() == nil {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return []string{serviceName}
	}
	return out
}

// workerSteady is how long a worker must stay up to be taken as healthy: one
// that cannot start is restarted by systemd and falls back within seconds.
var workerSteady = 15 * time.Second

// waitActive waits for unit to stay active workerSteady in a row.
func waitActive(ctx context.Context, run func(ctx context.Context, name string, args ...string) error, unit string) error {
	ctx, cancel := context.WithTimeout(ctx, healthWait)
	defer cancel()
	var since time.Time
	for {
		if err := run(ctx, "systemctl", "is-active", "--quiet", unit); err != nil {
			since = time.Time{}
		} else if since.IsZero() {
			since = time.Now()
		} else if time.Since(since) >= workerSteady {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s not running steadily", unit)
		case <-time.After(time.Second):
		}
	}
}

func lastLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func serverAccount() (int, int, error) {
	u, err := user.Lookup("protoflix")
	if err != nil {
		return 0, 0, err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, err
	}
	gid, err := strconv.Atoi(u.Gid)
	return uid, gid, err
}

// openDir opens the server's folders so that nothing planted there leads out:
// this runs as root, in places the server's account can write to.
func (a *Applier) openDir() (data, updates *os.Root, err error) {
	if data, err = os.OpenRoot(a.DataDir); err != nil {
		return nil, nil, err
	}
	if a.Layout == LayoutWin {
		if err := notALink(a.DataDir, data); err != nil {
			data.Close()
			return nil, nil, err
		}
	}
	if updates, err = data.OpenRoot(FolderName); err != nil {
		data.Close()
		return nil, nil, err
	}
	return data, updates, nil
}

func (a *Applier) chown(root *os.Root, name string) error {
	if a.Owner == nil {
		return nil
	}
	uid, gid, err := a.Owner()
	if err != nil {
		return err
	}
	return root.Lchown(name, uid, gid)
}

// openRegular opens a plain file: a pipe would block, a link would lead out.
func openRegular(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	st, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("updates: %s is not a plain file", name)
	}
	// Opened without waiting, then checked again on what was opened: the server's account can swap the
	// name for a pipe between the two looks, and root's open would hang (audit V1, 8.1).
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	if st, err = f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, nil, fmt.Errorf("updates: %s is not a plain file", name)
	}
	return f, st, nil
}

func waitHealthy(ctx context.Context, addr, want string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	// The address it listens on, unless it listens on all of them (audit V1, 8.1): a server bound to one
	// address never answers on 127.0.0.1, and every update would be undone.
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return waitHealthyURL(ctx, "http://"+net.JoinHostPort(host, port)+"/api/v1/server/info", want)
}

func waitHealthyURL(ctx context.Context, url, want string) error {
	ctx, cancel := context.WithTimeout(ctx, healthWait)
	defer cancel()
	var last error
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if resp, err := http.DefaultClient.Do(req); err != nil {
			last = err
		} else {
			var info struct {
				Version string `json:"version"`
			}
			err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&info)
			resp.Body.Close()
			switch {
			case err != nil:
				last = err
			case info.Version != want:
				last = fmt.Errorf("answers in version %s", info.Version)
			default:
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("server not healthy: %w", last)
		case <-time.After(time.Second):
		}
	}
}

// Main handles a request, if there is one, and always leaves a result behind.
func (a *Applier) Main(ctx context.Context) error {
	if a.Layout == "" {
		return errors.New("updates: this installation is not one this service can replace")
	}
	// An update cut short is finished first, whatever was asked since.
	if _, err := a.Recover(ctx); err != nil {
		return err
	}
	if err := a.recoverImage(ctx); err != nil {
		return err
	}
	req, err := a.takeRequest()
	if errors.Is(err, fs.ErrNotExist) {
		return nil // already handled: the trigger fires on existence
	}
	// A new list of release keys alone: read here too, so that a key it revokes is refused by this
	// service at once, and not only after its next update. Otherwise the server's account, taken over,
	// could hand it the older list with a stolen key (audit V1, 8.1).
	if err == nil && len(req.Manifest) == 0 {
		if len(req.Keys) == 0 {
			return nil
		}
		_, err := Trust{Keys: a.Keys, Root: a.Root, State: a.State}.Resolve(req.Keys)
		return err
	}
	r := Result{From: a.Version}
	defer func() {
		r.FinishedAt = a.Now().UTC()
		if werr := a.writeResult(r); werr != nil {
			fmt.Fprintln(os.Stderr, "updates: result:", werr)
		}
	}()
	if err != nil {
		r.Error = err.Error()
		return err
	}
	keys, err := Trust{Keys: a.Keys, Root: a.Root, State: a.State}.Resolve(req.Keys)
	var m Manifest
	if err == nil {
		m, err = Verify(req.Manifest, req.Signature, keys)
	}
	if err == nil && !Newer(m.Version, a.Version) {
		err = fmt.Errorf("updates: version %s is not newer than %s", m.Version, a.Version)
	}
	if err == nil {
		// Checked again here: the server's account could hand over a manifest kept from before.
		err = m.Fresh(a.Now())
	}
	if err != nil {
		r.Error = err.Error()
		return err
	}
	r.To = m.Version
	if im, ok := m.Images[a.Arch]; ok && a.docker != nil && a.Layout == LayoutDocker {
		err = a.installImage(ctx, m, im, &r)
	} else {
		err = a.install(ctx, m, &r)
	}
	// Tried, well or not: neither the download nor the copies stay. The copies
	// hold the database, and a retry only costs a new download.
	if data, root, oerr := a.openDir(); oerr == nil {
		_ = root.Remove(downloadFile)
		root.Close()
		data.Close()
	}
	// The copies stay while a journal does: they are what going back needs.
	if _, pending, _ := a.readJournal(); !pending && !a.imagePending() {
		_ = os.RemoveAll(a.Work)
	}
	if err != nil {
		r.Error = err.Error()
		return err
	}
	r.OK = true
	return nil
}

// takeRequest reads and removes the request, through the folder's own root: a
// link planted there leads nowhere.
func (a *Applier) takeRequest() (Request, error) {
	var req Request
	data, root, err := a.openDir()
	if err != nil {
		return req, err
	}
	defer data.Close()
	defer root.Close()
	f, _, err := openRegular(root, requestFile)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			_ = root.Remove(requestFile)
		}
		return req, err
	}
	b, err := io.ReadAll(io.LimitReader(f, 2<<20))
	f.Close()
	if rerr := root.Remove(requestFile); err == nil {
		err = rerr
	}
	if err != nil {
		return req, err
	}
	return req, json.Unmarshal(b, &req)
}

// takeArtifact copies the download into root's folder, and checks that copy.
func (a *Applier) takeArtifact(art Artifact, dst string) error {
	data, root, err := a.openDir()
	if err != nil {
		return err
	}
	defer data.Close()
	defer root.Close()
	in, st, err := openRegular(root, downloadFile)
	if err != nil {
		return err
	}
	defer in.Close()
	if st.Size() != art.Size {
		return errors.New("updates: the download is not the announced file")
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), io.LimitReader(in, art.Size+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if !sumIs(h, art.SHA256) {
		return errors.New("updates: the download does not match the signed release")
	}
	return nil
}

func (a *Applier) install(ctx context.Context, m Manifest, r *Result) error {
	art, ok := m.Artifacts[ArtifactKind(a.Layout)+"-"+a.Arch]
	if !ok {
		return ErrNoArtifact
	}
	if a.Layout == LayoutWin && a.Installed != nil { // its folder cannot be replaced
		if v, err := a.Installed(ctx); err == nil && v == m.Version {
			return fmt.Errorf("updates: version %s is already in place", v)
		}
	}
	if err := os.RemoveAll(a.Work); err != nil {
		return err
	}
	if err := os.MkdirAll(a.Work, 0o700); err != nil {
		return err
	}
	name := "release.tar.gz"
	if a.Layout == LayoutDeb {
		name = "release.deb"
	}
	file := filepath.Join(a.Work, name)
	if err := a.takeArtifact(art, file); err != nil {
		return err
	}
	return a.put(ctx, file, m.Version, r)
}

// put installs the release in file, a.Version being in place, and goes back to
// it when the new one does not answer.
func (a *Applier) put(ctx context.Context, file, version string, r *Result) error {
	a.installing = version
	if a.Layout == LayoutDeb {
		// Asked before the server is stopped: an apt that another package broke
		// would refuse this one, and the way back too.
		if err := a.Run(ctx, "apt-get", append([]string{"-s"}, aptInstall(file)...)...); err != nil {
			return fmt.Errorf("updates: nothing changed, apt refuses the package: %w", err)
		}
	}
	if a.Layout == LayoutWin {
		// Beside the version in service, and tried, while the server runs.
		if err := a.Place(file, version); err != nil {
			return fmt.Errorf("updates: nothing changed, the release cannot be put in place: %w", err)
		}
	}
	// From here the server is stopped: any failure goes back to what was.
	if err := a.stop(ctx); err != nil {
		return err
	}
	if err := a.saveCurrent(); err != nil {
		_ = a.start(ctx)
		return fmt.Errorf("updates: nothing changed, the copy of the current state failed: %w", err)
	}
	if err := a.writeJournal(version); err != nil {
		_ = a.start(ctx)
		return fmt.Errorf("updates: nothing changed, the journal could not be written: %w", err)
	}
	err := a.replace(ctx, file)
	if err == nil && a.Installed != nil && a.Layout != LayoutDocker {
		if v, verr := a.Installed(ctx); verr != nil {
			err = fmt.Errorf("updates: the new server does not run: %w", verr)
		} else if v != version {
			err = fmt.Errorf("updates: %s still in place after installing %s", v, version)
		}
	}
	if err == nil {
		err = a.Healthy(ctx, version)
	}
	if err == nil {
		// The new package is the one to go back to next time; a failure to keep
		// it only costs dpkg's records on a later rollback.
		if kerr := a.keepDeb(file, version); kerr != nil {
			fmt.Fprintln(os.Stderr, "updates: keeping the package:", kerr)
		}
		return a.clearJournal()
	}
	if rerr := a.rollBack(ctx); rerr != nil {
		// The journal stays: the next start tries again.
		return fmt.Errorf("%w; going back also failed: %v", err, rerr)
	}
	r.RolledBack = true
	if cerr := a.clearJournal(); cerr != nil {
		fmt.Fprintln(os.Stderr, "updates: journal:", cerr)
	}
	return err
}

// aptInstall are the arguments that install a package file, waiting for another
// apt (the system's own updates) to end rather than failing at once.
func aptInstall(file string, more ...string) []string {
	args := append([]string{"install", "-y", "--reinstall"}, more...)
	return append(args, "-o", "Dpkg::Options::=--force-confold", "-o", "DPkg::Lock::Timeout=300", file)
}

func (a *Applier) replace(ctx context.Context, file string) error {
	if a.Layout == LayoutDeb {
		// --reinstall: after a rollback, dpkg still records the version that
		// failed (the old files were copied back by hand), and without it apt
		// would see that version as installed and do nothing (laptop,
		// 2026-12-01).
		return a.Run(ctx, "apt-get", aptInstall(file)...)
	}
	if a.Layout == LayoutWin {
		if err := a.Switch(a.installing); err != nil {
			return err
		}
		return a.start(ctx)
	}
	dir := filepath.Join(a.Work, "release")
	if err := extractTar(file, dir); err != nil {
		return err
	}
	if a.Layout == LayoutDocker {
		// Nothing restarts the server for us here, as apt and install.sh do.
		if err := a.installApp(dir); err != nil {
			return err
		}
		return a.start(ctx)
	}
	if err := a.Run(ctx, "sh", filepath.Join(dir, "install.sh")); err != nil {
		return err
	}
	// install.sh puts the archive's engine launcher beside the server. An
	// archive without one leaves the launcher of the build replaced, which the
	// server would ignore from now on: it goes.
	if _, err := os.Lstat(filepath.Join(dir, mediaexec.EngineLauncher)); errors.Is(err, fs.ErrNotExist) && a.Engine != "" {
		if err := os.Remove(a.Engine); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (a *Applier) saved(name string) string { return filepath.Join(a.Work, "previous", name) }

var dbFiles = []string{"protoflix.db", "protoflix.db-wal", "protoflix.db-shm"}

// saveCurrent copies what an installation replaces and a migration changes.
func (a *Applier) saveCurrent() error {
	if err := os.MkdirAll(a.saved("db"), 0o700); err != nil {
		return err
	}
	if a.Layout == LayoutWin {
		// The files of the version in service are not touched.
	} else if a.Layout == LayoutDocker {
		if err := a.saveApp(); err != nil {
			return err
		}
	} else {
		if err := copyFile(a.Binary, a.saved("protoflix"), 0o755); err != nil {
			return err
		}
		if a.Engine != "" {
			if st, err := os.Lstat(a.Engine); err == nil && st.Mode().IsRegular() {
				if err := copyFile(a.Engine, a.saved(mediaexec.EngineLauncher), 0o755); err != nil {
					return err
				}
			}
		}
		if err := copyTree(a.Web, a.saved("web")); err != nil {
			return err
		}
		if _, err := os.Stat(a.FFmpeg); a.FFmpeg != "" && err == nil {
			if err := copyTree(a.FFmpeg, a.saved("ffmpeg")); err != nil {
				return err
			}
		}
	}
	return a.saveDB()
}

// saveDB copies the database, which a migration changes.
func (a *Applier) saveDB() error {
	if err := os.MkdirAll(a.saved("db"), 0o700); err != nil {
		return err
	}
	data, err := os.OpenRoot(a.DataDir)
	if err != nil {
		return err
	}
	defer data.Close()
	for _, f := range dbFiles {
		in, _, err := openRegular(data, f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		err = writeFrom(in, a.saved("db/"+f), 0o600)
		in.Close()
		if err == nil {
			// Before the journal, which promises this copy after a power cut.
			err = syncFile(a.saved("db/" + f))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *Applier) rollBack(ctx context.Context) error {
	err := a.putFilesBack(ctx)
	if err == nil {
		err = a.restoreDB()
	}
	if err != nil {
		// A server that can still run is better than none: the journal stays, and
		// the base was not touched, or not lost.
		_ = a.start(ctx)
		return err
	}
	if err := a.start(ctx); err != nil {
		return err
	}
	return a.Healthy(ctx, a.Version)
}

// putFilesBack stops the server and puts the files of a.Version back.
func (a *Applier) putFilesBack(ctx context.Context) error {
	if err := a.stop(ctx); err != nil {
		return err
	}
	if a.Layout == LayoutWin {
		return a.Switch(a.Version)
	}
	if kept := a.keptDebOf(a.Version); kept != "" {
		// Through dpkg: the files of the old version, and its records with them.
		err := a.Run(ctx, "apt-get", aptInstall(kept, "--allow-downgrades")...)
		if err == nil {
			return a.stop(ctx) // apt started the old server on the new base
		}
		// apt refused before replacing anything: the old version is still there.
		if a.Installed != nil {
			if v, verr := a.Installed(ctx); verr == nil && v == a.Version {
				return a.stop(ctx)
			}
		}
		fmt.Fprintln(os.Stderr, "updates: the kept package does not install, its files are copied back:", err)
	}
	if a.Layout == LayoutDocker {
		if err := a.restoreApp(); err != nil {
			return err
		}
	} else {
		if err := installExecutable(a.saved("protoflix"), a.Binary); err != nil {
			return err
		}
		if err := a.restoreEngine(); err != nil {
			return err
		}
		if err := os.RemoveAll(a.Web); err != nil {
			return err
		}
		if err := copyTree(a.saved("web"), a.Web); err != nil {
			return err
		}
		// The FFmpeg that came with the old server, or none, as it was.
		if a.FFmpeg != "" {
			if err := os.RemoveAll(a.FFmpeg); err != nil {
				return err
			}
			if _, err := os.Stat(a.saved("ffmpeg")); err == nil {
				if err := copyTree(a.saved("ffmpeg"), a.FFmpeg); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// restoreEngine puts back the engine launcher of the old server, or removes
// the new one when the old server came without it.
func (a *Applier) restoreEngine() error {
	if a.Engine == "" {
		return nil
	}
	saved := a.saved(mediaexec.EngineLauncher)
	if _, err := os.Stat(saved); errors.Is(err, fs.ErrNotExist) {
		if err := os.Remove(a.Engine); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return installExecutable(saved, a.Engine)
}

// installExecutable copies src over dst by a rename, so that dst is whole at
// any time, in the mode the server checks of its engine launcher: 0755,
// whatever the umask.
func installExecutable(src, dst string) error {
	tmp := dst + ".previous"
	if err := copyFile(src, tmp, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// asideSuffix names the database replaced after an interruption: the one before
// it goes, a second one is never needed.
const asideSuffix = ".before-rollback"

// restoreDB puts back the database saveDB copied.
func (a *Applier) restoreDB() error {
	// Without the copy (lost with root's cache), the base in place stays: an
	// old server refuses a newer schema, which says so, but nothing is lost.
	if st, err := os.Stat(a.saved("db")); err != nil || !st.IsDir() {
		return errors.New("updates: no copy of the database to go back to")
	}
	if _, err := os.Stat(a.saved("db/" + dbFiles[0])); err != nil {
		return fmt.Errorf("updates: no copy of the database to go back to: %w", err)
	}
	data, err := os.OpenRoot(a.DataDir)
	if err != nil {
		return err
	}
	defer data.Close()
	for _, f := range dbFiles {
		if a.setAside {
			_ = data.Remove(f + asideSuffix)
			if err := data.Rename(f, f+asideSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		if err := data.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		in, err := os.Open(a.saved("db/" + f))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		out, err := data.OpenFile(f, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, err = io.Copy(out, in)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
		}
		in.Close()
		if err != nil {
			return err
		}
		if err := a.chown(data, f); err != nil {
			return err
		}
	}
	return nil
}

func (a *Applier) writeResult(r Result) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	data, root, err := a.openDir()
	if err != nil {
		return err
	}
	defer data.Close()
	defer root.Close()
	tmp := resultFile + ".tmp"
	_ = root.Remove(tmp) // a link planted there is not followed
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := a.chown(root, tmp); err != nil {
		return err
	}
	return root.Rename(tmp, resultFile)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeFrom(in, dst, mode)
}

func writeFrom(in io.Reader, dst string, mode os.FileMode) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if info.Mode()&0o111 != 0 { // ffmpeg, ffprobe, the server
				mode = 0o755
			}
			return copyFile(p, to, mode)
		}
		return nil // links and the like are not part of a release
	})
}

// extractTar unpacks a signed archive without its top folder: plain files and
// folders only, and nothing outside dst.
func extractTar(file, dst string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer root.Close()
	var total int64
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		_, rel, found := strings.Cut(strings.TrimPrefix(filepath.ToSlash(h.Name), "./"), "/")
		if !found || strings.TrimSuffix(rel, "/") == "" {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(strings.TrimSuffix(rel, "/"), 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if total += h.Size; total > maxExtracted {
				return errors.New("updates: archive too large")
			}
			if i := strings.LastIndexByte(rel, '/'); i > 0 {
				if err := root.MkdirAll(rel[:i], 0o755); err != nil {
					return err
				}
			}
			out, err := root.OpenFile(rel, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, h.FileInfo().Mode().Perm())
			if err != nil {
				return err
			}
			_, err = io.CopyN(out, tr, h.Size)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("updates: archive holds %q, neither a file nor a folder", h.Name)
		}
	}
}

// binaryVersion runs "<binary> version" and returns the version it reports.
func binaryVersion(ctx context.Context, binary string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").Output()
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("%s version: %w", binary, err)
	}
	return v.Version, nil
}
