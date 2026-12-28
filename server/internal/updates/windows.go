//go:build windows

package updates

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"protoflix/server/internal/platform/winapp"
)

// installedVersion is the version of this Windows installation whose folder
// holds exe, "" when exe is started from elsewhere.
func installedVersion(exe string) string {
	l, err := winapp.Installed()
	if err != nil {
		return ""
	}
	return l.VersionOf(exe)
}

// Asker gives what starts the updater of a layout, nil where a file is enough.
func Asker(layout string) func() error {
	if layout == LayoutWin {
		return winapp.AskUpdater
	}
	return nil
}

// notALink refuses a data folder that became a link: the server's account may
// empty its own and turn it into one, which SYSTEM would follow.
func notALink(path string, opened *os.Root) error {
	named, err := os.Lstat(path)
	if err != nil {
		return err
	}
	got, err := opened.Stat(".")
	if err != nil {
		return err
	}
	if !named.IsDir() || !os.SameFile(named, got) {
		return fmt.Errorf("updates: %s is a link", path)
	}
	return nil
}

// NewWindowsApplier returns the applier of an installation under Windows, for
// the ProtoFlixUpdate service.
func NewWindowsApplier(l winapp.Layout, dataDir, version string, keys []ed25519.PublicKey, addr string) *Applier {
	a := &Applier{Work: filepath.Join(l.UpdateDir(), "work"), State: filepath.Join(l.UpdateDir(), "keys-version"), Keep: l.UpdateDir(),
		DataDir: dataDir, Version: version, Keys: keys, Layout: LayoutWin, Arch: runtime.GOARCH, Now: time.Now}
	a.Place = func(file, version string) error {
		_, err := winapp.Place(l, file, version, func(dir string) error { return RunsAs(dir, version) })
		return err
	}
	a.Switch = func(version string) error { return winapp.Point(l.App(version)) }
	a.Installed = func(ctx context.Context) (string, error) {
		exe, err := winapp.ServiceExe(winapp.Service)
		if err != nil {
			return "", err
		}
		return binaryVersion(ctx, exe)
	}
	a.Stop = func(ctx context.Context) error {
		if err := winapp.Restarts(false); err != nil {
			return err
		}
		return winapp.Stop(ctx, winapp.Service)
	}
	a.Start = func(context.Context) error { return winapp.Start(winapp.Service) }
	a.Healthy = func(ctx context.Context, want string) error {
		// At Windows' start, the server may come after this service.
		if err := a.Start(ctx); err != nil {
			return err
		}
		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		go func() {
			for ctx.Err() == nil {
				if winapp.Stopped(winapp.Service) {
					cancel(errors.New("the server stopped by itself"))
				}
				time.Sleep(time.Second)
			}
		}()
		err := waitHealthy(ctx, addr, want)
		if err != nil && context.Cause(ctx) != nil {
			return fmt.Errorf("%w: %v", err, context.Cause(ctx))
		}
		return err
	}
	return a
}

// InstallFile installs the setup program its administrator runs, over a.Version:
// as an update does, with the way back. It says whether it went back.
func (a *Applier) InstallFile(ctx context.Context, file, version string) (bool, error) {
	if _, err := a.Recover(ctx); err != nil {
		return false, err
	}
	if err := errors.Join(os.RemoveAll(a.Work), os.MkdirAll(a.Work, 0o700)); err != nil {
		return false, err
	}
	var r Result
	err := a.put(ctx, file, version, &r)
	if _, pending, _ := a.readJournal(); !pending {
		_ = os.RemoveAll(a.Work)
	}
	return r.RolledBack, err
}

// RunsAs checks that the server in dir runs, in this version.
func RunsAs(dir, version string) error {
	v, err := binaryVersion(context.Background(), filepath.Join(dir, winapp.Binary))
	if err != nil {
		return fmt.Errorf("the new server does not run: %w", err)
	}
	if v != version {
		return fmt.Errorf("the archive holds version %s, not %s", v, version)
	}
	return nil
}

// Asked says whether a request waits.
func (a *Applier) Asked() bool {
	_, err := os.Lstat(filepath.Join(a.DataDir, FolderName, requestFile))
	return err == nil
}
