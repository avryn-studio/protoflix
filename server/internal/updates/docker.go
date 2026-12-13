package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"protoflix/server/internal/platform/mediaexec"
)

// In a container (ADR 0027, Docker), the two actors are two containers of the
// same image, and neither reaches the Docker socket, which is root on the host:
//
//   - the server runs unprivileged, with the app volume read-only. Its
//     launcher (Launch) starts the newest of the image's version and the
//     volume's, and stops it while the hold file is in the volume;
//   - the updater (update-agent) is the root installer: it writes the hold
//     file, waits for the launcher to say the server stopped, saves, installs
//     the release into the volume, lifts the hold, and goes back if the server
//     does not answer in the new version.
//
// An image newer than the volume wins, so pulling a new image still updates.
const (
	// AppDir is the volume, in both containers.
	AppDir = "/opt/protoflix/app"
	// ReleaseDir holds the installed release: the binary, web, clients and
	// ProtoFlix's FFmpeg.
	ReleaseDir   = "release"
	releaseFile  = "release.json"
	holdFile     = "hold"
	heldFile     = "held" // in the server's updates folder: the launcher says so
	holdWait     = 2 * time.Minute
	pollInterval = time.Second
)

// installedRelease describes what the volume holds.
type installedRelease struct {
	Version string `json:"version"`
}

// ReadRelease gives the version installed in the app volume, "" when none.
func ReadRelease(app string) string {
	b, err := os.ReadFile(filepath.Join(app, ReleaseDir, releaseFile))
	if err != nil {
		return ""
	}
	var r installedRelease
	if json.Unmarshal(b, &r) != nil {
		return ""
	}
	return r.Version
}

func writeRelease(dir, version string) error {
	b, err := json.Marshal(installedRelease{Version: version})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, releaseFile), b, 0o644)
}

// NewContainerApplier returns the applier of the updater container. version is
// the one the server runs: the newer of the image's and the volume's.
func NewContainerApplier(dataDir, imageVersion string, keys []ed25519.PublicKey, healthURL string) *Applier {
	a := newContainerApplier(AppDir, dataDir, imageVersion, keys)
	a.Healthy = func(ctx context.Context, want string) error { return waitHealthyURL(ctx, healthURL, want) }
	return a
}

func newContainerApplier(app, dataDir, imageVersion string, keys []ed25519.PublicKey) *Applier {
	version := imageVersion
	if v := ReadRelease(app); v != "" && Newer(v, version) {
		version = v
	}
	a := NewApplier(dataDir, version, keys, "", "")
	a.Layout, a.imageVersion = LayoutDocker, imageVersion
	a.Work = "/var/cache/protoflix-update"
	// The volume the server only reads keeps what the updater has seen.
	a.State = filepath.Join(app, "keys-version")
	a.Binary = filepath.Join(app, ReleaseDir, "protoflix")
	a.Web = filepath.Join(app, ReleaseDir, "web")
	a.Owner = func() (int, int, error) { return ContainerUID, ContainerUID, nil }
	a.Stop = func(ctx context.Context) error { return a.hold(ctx) }
	a.Start = func(context.Context) error { return a.lift() }
	return a
}

// ContainerUID is the server's account in the image.
const ContainerUID = 1000

func (a *Applier) appDir() string { return filepath.Dir(filepath.Dir(a.Binary)) }

// hold asks the launcher to stop the server, and waits until it says it did.
func (a *Applier) hold(ctx context.Context) error {
	data, root, err := a.openDir()
	if err != nil {
		return err
	}
	defer data.Close()
	defer root.Close()
	_ = root.Remove(heldFile)
	if err := os.WriteFile(filepath.Join(a.appDir(), holdFile), nil, 0o644); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, holdWait)
	defer cancel()
	for {
		if st, err := root.Lstat(heldFile); err == nil && st.Mode().IsRegular() {
			return nil
		}
		select {
		case <-ctx.Done():
			_ = a.lift()
			return errors.New("updates: the server did not stop")
		case <-time.After(pollInterval):
		}
	}
}

func (a *Applier) lift() error {
	err := os.Remove(filepath.Join(a.appDir(), holdFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// installApp puts the unpacked release in the volume: copied beside the
// current one, then swapped by renames.
func (a *Applier) installApp(dir string) error {
	if st, err := os.Lstat(filepath.Join(dir, "protoflix")); err != nil || !st.Mode().IsRegular() {
		return errors.New("updates: the archive holds no server")
	}
	app := a.appDir()
	next := filepath.Join(app, ReleaseDir+".next")
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	if err := os.MkdirAll(next, 0o755); err != nil {
		return err
	}
	if err := copyFile(filepath.Join(dir, "protoflix"), filepath.Join(next, "protoflix"), 0o755); err != nil {
		return err
	}
	// The engine launcher beside the server, of the same build. An archive from
	// before it has none: next starts empty, so none of the release replaced
	// is left beside the new server.
	engine := filepath.Join(dir, mediaexec.EngineLauncher)
	if st, err := os.Lstat(engine); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("updates: the archive's engine launcher is not a plain file")
		}
		if err := installExecutable(engine, filepath.Join(next, mediaexec.EngineLauncher)); err != nil {
			return err
		}
	}
	for _, sub := range []string{"web", "clients", "ffmpeg"} {
		if _, err := os.Stat(filepath.Join(dir, sub)); err == nil {
			if err := copyTree(filepath.Join(dir, sub), filepath.Join(next, sub)); err != nil {
				return err
			}
		}
	}
	if err := writeRelease(next, a.installing); err != nil {
		return err
	}
	return a.swapIn(next)
}

// swapIn makes next the release, the old one gone.
func (a *Applier) swapIn(next string) error {
	app := a.appDir()
	cur := filepath.Join(app, ReleaseDir)
	old := filepath.Join(app, ReleaseDir+".old")
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(cur, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(next, cur); err != nil {
		_ = os.Rename(old, cur)
		return err
	}
	return os.RemoveAll(old)
}

// saveApp copies the volume's release, or notes that the image's own runs.
func (a *Applier) saveApp() error {
	if ReadRelease(a.appDir()) != a.Version {
		// None, or older than the image: going back is emptying the volume.
		return os.WriteFile(a.saved("image"), nil, 0o600)
	}
	return copyTree(filepath.Join(a.appDir(), ReleaseDir), a.saved("app"))
}

// restoreApp puts back what saveApp kept.
func (a *Applier) restoreApp() error {
	if _, err := os.Stat(a.saved("image")); err == nil {
		return a.emptyApp()
	}
	next := filepath.Join(a.appDir(), ReleaseDir+".next")
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	if err := copyTree(a.saved("app"), next); err != nil {
		return err
	}
	// copyTree keeps the engine launcher with the release, executable.
	for _, exe := range []string{"protoflix", mediaexec.EngineLauncher} {
		if err := os.Chmod(filepath.Join(next, exe), 0o755); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return a.swapIn(next)
}

// emptyApp removes the volume's release: the image's own version runs again.
func (a *Applier) emptyApp() error {
	app := a.appDir()
	for _, d := range []string{ReleaseDir, ReleaseDir + ".next", ReleaseDir + ".old"} {
		if err := os.RemoveAll(filepath.Join(app, d)); err != nil {
			return err
		}
	}
	return nil
}

// Agent is the updater container's loop: a request is handled as the path
// unit would have it handled, then the loop waits for the next one.
func (a *Applier) Agent(ctx context.Context, logf func(format string, args ...any)) error {
	// A hold left by an updater that died mid-way would keep the server down.
	if err := a.lift(); err != nil {
		return err
	}
	a.takeOver(ctx, logf)
	if a.imagePending() {
		logf("update-agent: an update was cut short, finishing it")
		if err := a.recoverImage(ctx); err != nil {
			logf("update-agent: %v", err)
		}
		a.Version = a.current()
	}
	// An image pulled by hand may run the server as another account than the
	// one that wrote its folder (audit V1, 10.2).
	uid, gid := a.serverAccountNow(ctx)
	if n, err := a.giveFolders(uid, gid); err != nil {
		logf("update-agent: the server's folder could not be given to its account %d:%d: %v", uid, gid, err)
	} else if n > 0 {
		logf("update-agent: the server's folder is given to its account %d:%d (%d entries)", uid, gid, n)
	}
	// The reason the socket is not used is logged when it changes, not every
	// time it is tried again.
	lastWhy := ""
	ready := func() {
		ok, why := a.imagesReady(ctx)
		now := ""
		if why != nil {
			now = why.Error()
		}
		switch {
		case ok && lastWhy != "ok":
			logf("update-agent: the Docker socket answers: releases replace the image")
			now = "ok"
		case ok:
			now = "ok"
		case now != "" && now != lastWhy:
			logf("update-agent: the Docker socket is given but not usable, releases go into the app volume: %v", why)
		}
		lastWhy = now
	}
	ready()
	said := time.Now()
	for {
		// Said again now and then: the server makes the folder only once it
		// runs, and a socket can come and go.
		if time.Since(said) > time.Minute || !ImagesByAgent(filepath.Join(a.DataDir, FolderName)) && a.docker != nil && time.Since(said) > 5*time.Second {
			ready()
			said = time.Now()
		}
		if _, err := os.Lstat(filepath.Join(a.DataDir, FolderName, requestFile)); err == nil {
			if err := a.Main(ctx); err != nil {
				logf("update: %v", err)
			} else {
				logf("update: done")
			}
			a.Version = a.current()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(5 * time.Second):
		}
	}
}

// current is the version that runs once a request was handled.
func (a *Applier) current() string {
	if a.imageVersion == "" {
		return a.Version
	}
	if v := ReadRelease(a.appDir()); v != "" && Newer(v, a.imageVersion) {
		return v
	}
	return a.imageVersion
}
