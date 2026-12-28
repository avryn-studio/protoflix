//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/winapp"
	"protoflix/server/internal/updates"
)

// What an installation is about to do, given what is there.
type action int

const (
	fresh   action = iota
	repair         // this version, put again
	upgrade        // an older one
)

// decide refuses to go back: an older server cannot read the database.
func decide(have, want string) (action, error) {
	switch {
	case have == "":
		return fresh, nil
	case have == want:
		return repair, nil
	case updates.Newer(have, want):
		return 0, refused{fmt.Sprintf(tr("ProtoFlix %s est installé, plus récent que cette version (%s). Rien n'a été changé.",
			"ProtoFlix %s is installed, later than this version (%s). Nothing was changed."), have, want)}
	}
	return upgrade, nil
}

// plan is what an installation will do.
type plan struct {
	what          action
	have, version string
}

// machine is this PC: the host of the pages.
type machine struct{ l winapp.Layout }

// look says what is there, and refuses what cannot be continued.
func (m machine) look() (plan, error) {
	p := plan{version: buildinfo.Version}
	if ok, err := winapp.Exists(winapp.Service); err != nil {
		return p, err
	} else if ok {
		exe, err := winapp.ServiceExe(winapp.Service)
		if err != nil {
			return p, err
		}
		if p.have = m.l.VersionOf(exe); p.have == "" {
			return p, refused{fmt.Sprintf(tr("Un service ProtoFlix qui ne vient pas de cet installateur est déjà là (%s). Retirez-le d'abord.",
				"A ProtoFlix service this setup did not make is already here (%s). Remove it first."), exe)}
		}
	}
	var err error
	p.what, err = decide(p.have, p.version)
	return p, err
}

func (m machine) install(p plan, begin func(int)) (outcome, error) {
	ctx, l := context.Background(), m.l
	var o outcome
	self, err := os.Executable()
	if err != nil {
		return o, err
	}
	begin(0)
	if err := winapp.MakeFolders(l); err != nil {
		return o, err
	}
	cfg, err := settings(l)
	if err != nil {
		return o, err
	}
	_, port, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		return o, refused{fmt.Sprintf("PROTOFLIX_HTTP_ADDR: %v", err)}
	}
	if p.what == fresh && taken(ctx, port) {
		return o, refused{fmt.Sprintf(tr("Un autre programme utilise déjà le port %s. Arrêtez-le, ou choisissez un autre port dans %s, puis recommencez.",
			"Another program already uses port %s. Stop it, or choose another port in %s, then start again."), port, l.EnvFile())}
	}
	if err := putVersion(ctx, l, cfg, p.what, self, p.have, p.version, begin); err != nil {
		if p.what == fresh {
			_ = remove(ctx, l) // half installed is worse than not
		}
		return o, err
	}
	begin(3)
	o.firewall = winapp.OpenFirewall(ctx, port)
	if err := belongings(l, p.version, port); err != nil {
		return o, err
	}
	o.code = setupCode(cfg)
	o.publicHere = public(ctx)
	return o, nil
}

func settings(l winapp.Layout) (config.Config, error) {
	vals, err := winapp.ReadEnv(l.EnvFile())
	if err != nil {
		return config.Config{}, err
	}
	cfg, err := config.Load(func(k string) (string, bool) { v, ok := vals[k]; return v, ok })
	if err != nil {
		return cfg, refused{l.EnvFile() + ": " + err.Error()}
	}
	return cfg, nil
}

// putVersion puts the version in this program in place, and waits for its server.
func putVersion(ctx context.Context, l winapp.Layout, cfg config.Config, what action, self, have, version string, begin func(int)) error {
	begin(1)
	if what != fresh {
		// It could be at work on an update.
		if ok, err := winapp.Exists(winapp.ServiceUpdate); err != nil {
			return err
		} else if ok {
			if err := winapp.Stop(ctx, winapp.ServiceUpdate); err != nil {
				return err
			}
		}
	}
	a := updates.NewWindowsApplier(l, cfg.DataDir, have, nil, cfg.HTTPAddr)
	if what == upgrade {
		healthy := a.Healthy
		a.Healthy = func(ctx context.Context, version string) error { begin(2); return healthy(ctx, version) }
		back, err := a.InstallFile(ctx, self, version)
		if back {
			_ = winapp.Restarts(true) // the version that is back keeps its restarts
			return fmt.Errorf(tr("La version %s n'a pas répondu ; %s est revenue, avec sa base. ", "Version %s did not answer; %s is back, with its database. ")+"%w", version, have, err)
		}
		if err != nil {
			return errors.Join(err, winapp.Restarts(true))
		}
		return winapp.MakeServices(l.App(version))
	}
	if what == repair {
		if err := winapp.Stop(ctx, winapp.Service); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(l.Programs, 0o755); err != nil {
		return err
	}
	if err := a.Place(self, version); err != nil {
		if what == repair { // it ran before: it runs after, if its folder still allows
			_ = winapp.Start(winapp.Service)
		}
		return err
	}
	if err := winapp.MakeServices(l.App(version)); err != nil {
		return err
	}
	if err := winapp.MakeEventSource(); err != nil {
		return err
	}
	begin(2)
	return a.Healthy(ctx, version)
}

// belongings are what goes around the version in service.
func belongings(l winapp.Layout, version, port string) error {
	winapp.CloseWindow(winapp.TrayClass, 2*time.Second)
	if err := winapp.CopyTools(l, version); err != nil {
		return err
	}
	winapp.Prune(l, l.App(version))
	return errors.Join(winapp.WriteCommand(l, version), winapp.WriteAddress(l, port), makeShortcuts(l), winapp.Announce(l, version), winapp.AnnounceTray(l),
		winapp.LetPersonControl())
}

// setupCode is asked to create the first account: only administrators read its
// file. "" once there is an account.
func setupCode(cfg config.Config) string {
	b, err := os.ReadFile(filepath.Join(cfg.DataDir, "setup-code"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// address is the page of the server on this PC.
func (m machine) address() string {
	port := winapp.DefaultPort
	if cfg, err := settings(m.l); err == nil {
		if _, p, err := net.SplitHostPort(cfg.HTTPAddr); err == nil {
			port = p
		}
	}
	return "http://localhost:" + port + "/"
}

func taken(ctx context.Context, port string) bool {
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// public says whether a network in use is one Windows calls public.
func public(ctx context.Context) bool {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(dir, `WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command",
		"(Get-NetConnectionProfile).NetworkCategory").Output()
	return err == nil && strings.Contains(string(out), "Public")
}

// desktop has the desktop open an address: from here, the browser would have the
// rights of an administrator.
func desktop(address string) {
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return
	}
	_ = exec.Command(filepath.Join(dir, "explorer.exe"), address).Start()
}

// showIcon starts the icon beside the clock, with the rights of the person and not
// of an administrator. The next sign-ins start it by themselves.
func (m machine) showIcon() { desktop(filepath.Join(m.l.Programs, winapp.Tray)) }

func (m machine) openPage()        { desktop(m.address()) }
func (m machine) networkSettings() { desktop("ms-settings:network-status") }

func (m machine) uninstall(purge bool, begin func(int)) error {
	ctx, l := context.Background(), m.l
	begin(0)
	if err := winapp.Stop(ctx, winapp.Service); err != nil {
		if ok, _ := winapp.Exists(winapp.Service); ok {
			return err
		}
	}
	begin(1)
	if err := remove(ctx, l); err != nil {
		return err
	}
	if !purge {
		return nil
	}
	begin(2)
	// The rights given on folders of films go with the rest; a disk that is not
	// plugged in keeps an entry that opens nothing.
	folders, _ := winapp.MediaFolders(l)
	for _, f := range folders {
		_ = winapp.CloseFolder(l, f.Path)
	}
	return os.RemoveAll(l.Data)
}

func (m machine) media() []medium {
	var out []medium
	folders, _ := winapp.MediaFolders(m.l)
	for _, f := range folders {
		out = append(out, medium{path: f.Path, write: f.Write})
	}
	shares, _ := winapp.Shares(m.l)
	for _, s := range shares {
		out = append(out, medium{path: s.Path, share: true})
	}
	return out
}

func (m machine) openFolder(path string, write bool) error {
	return winapp.OpenFolder(m.l, path, write)
}

func (m machine) openShare(path, user, password string) error {
	// Not tried when this session already talks to the NAS under another name:
	// the server, in its own, will.
	if err := winapp.TryShare(path, user, password); err != nil && !errors.Is(err, winapp.ErrNotTried) {
		return err
	}
	return winapp.AddShare(m.l, path, user, password)
}

func (m machine) forget(d medium) error {
	if d.share {
		_, err := winapp.RemoveShare(m.l, d.path)
		return err
	}
	return winapp.CloseFolder(m.l, d.path)
}

// control does what the icon beside the clock asks for.
func (m machine) control(what string) error {
	if what != winapp.SetupStart {
		if err := m.setRunning(false); err != nil || what == winapp.SetupStop {
			return err
		}
	}
	return m.setRunning(true)
}

func (m machine) running() bool { return winapp.Running(winapp.Service) }

func (m machine) setRunning(on bool) error {
	if on {
		return winapp.Start(winapp.Service)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return winapp.Stop(ctx, winapp.Service)
}

// remove undoes an installation, whole or not, but for its data.
func remove(ctx context.Context, l winapp.Layout) error {
	if err := winapp.RemoveServices(ctx); err != nil {
		return err
	}
	winapp.CloseWindow(winapp.TrayClass, 2*time.Second)
	winapp.CloseFirewall(ctx)
	winapp.RemoveEventSource()
	winapp.ForgetAccount()
	return errors.Join(winapp.UnannounceTray(), removeShortcuts(), winapp.RemovePrograms(l), winapp.Unannounce())
}
