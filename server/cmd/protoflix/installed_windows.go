//go:build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"

	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/winapp"
	"protoflix/server/internal/updates"
)

// packageEnvFile holds the service's settings (ADR 0075). "" when Windows does not say where.
var packageEnvFile = func() string {
	l, err := winapp.Installed()
	if err != nil {
		return ""
	}
	return l.EnvFile()
}()

// asService runs serve when Windows' service manager started this program.
func asService(args []string, stderr io.Writer) (int, bool) {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		return 0, false
	}
	return runService(winapp.Service, func(ctx context.Context, say *events) int {
		if err := serviceSettings(os.LookupEnv, os.Setenv, packageEnvFile, os.Executable); err != nil {
			say.error("The settings cannot be read: " + err.Error())
			return exitUsage
		}
		if l, err := winapp.Installed(); err == nil {
			// Before the libraries are looked at, and not for ever: a NAS that is off takes its time.
			first := make(chan struct{})
			go winapp.KeepShares(ctx, l, say.share, first)
			select {
			case <-first:
			case <-time.After(10 * time.Second):
			}
		}
		var last errorLines
		code := serveUntil(ctx, args, &last)
		if code != exitOK {
			say.error("ProtoFlix stopped. " + last.String())
		}
		return code
	}), true
}

// serviceSettings puts the settings file in the environment for what it lacks, as systemd does, and
// what the installation knows: a service is given no environment of its own.
func serviceSettings(get config.Lookup, set func(k, v string) error, file string, exe func() (string, error)) error {
	vals, err := winapp.ReadEnv(file)
	if err != nil {
		return err
	}
	program, err := exe()
	if err != nil {
		return err
	}
	for k, v := range map[string]string{"PROTOFLIX_WEB_DIR": filepath.Join(filepath.Dir(program), "web"), "PROTOFLIX_SELF_UPDATE": "1"} {
		if _, ok := vals[k]; !ok {
			vals[k] = v
		}
	}
	for k, v := range vals {
		if _, ok := get(k); ok {
			continue
		}
		if err := set(k, v); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// runService answers the service manager while work runs, and has it end when asked to stop or when
// Windows shuts down.
func runService(name string, work func(ctx context.Context, say *events) int) int {
	say := &events{}
	if l, err := eventlog.Open(winapp.Service); err == nil {
		say.log = l
		defer l.Close()
	}
	h := &handler{work: work, say: say}
	if err := svc.Run(name, h); err != nil {
		say.error(name + ": " + err.Error())
		return exitError
	}
	return h.code
}

type handler struct {
	work func(ctx context.Context, say *events) int
	say  *events
	code int
}

const accepted = svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPreShutdown

// Execute implements svc.Handler. Running is said at once: a migration may take longer than the
// service manager waits, and /livez says when the server answers.
func (h *handler) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- h.work(ctx, h.say) }()
	s <- svc.Status{State: svc.Running, Accepts: accepted}
	stopping, point := false, uint32(0)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case h.code = <-done:
			if stopping {
				h.code = exitOK
			}
			s <- svc.Status{State: svc.StopPending}
			// Not 0 unasked: Windows then starts it again.
			return h.code != exitOK, uint32(h.code)
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown, svc.PreShutdown:
				stopping = true
				cancel()
				s <- svc.Status{State: svc.StopPending, WaitHint: 10000}
			}
		case <-tick.C:
			if stopping { // still at it: without this, Windows takes it for hung
				point++
				s <- svc.Status{State: svc.StopPending, CheckPoint: point, WaitHint: 10000}
			}
		}
	}
}

// events writes in Windows' event log, what an administrator looks at when a service does not start.
// The server's own lines are in its files.
type events struct{ log *eventlog.Log }

func (e *events) error(s string) {
	if e.log != nil {
		_ = e.log.Error(1, s)
	}
}

func (e *events) share(path string, err error) {
	switch {
	case e.log == nil:
	case err != nil:
		_ = e.log.Warning(2, path+": "+err.Error())
	default:
		_ = e.log.Info(3, path+": open")
	}
}

// errorLines keeps the last errors a server writes, for the event log: it may be read by every account, and
// the lines hold more than errors, such as the code that creates the first administrator.
type errorLines struct {
	mu    sync.Mutex
	part  []byte
	lines []string
}

func (e *errorLines) Write(b []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.part = append(e.part, b...)
	for {
		line, rest, ok := bytes.Cut(e.part, []byte("\n"))
		if !ok {
			break
		}
		e.keep(string(line))
		e.part = rest
	}
	if len(e.part) > 64<<10 {
		e.part = nil
	}
	return len(b), nil
}

func (e *errorLines) keep(line string) {
	line = strings.TrimSpace(line)
	// What the server writes before it has a log (its settings are wrong) is plain text.
	isLog := strings.HasPrefix(line, "{") || strings.HasPrefix(line, "time=")
	isError := strings.Contains(line, `"level":"ERROR"`) || strings.Contains(line, "level=ERROR")
	if line == "" || (isLog && !isError) || strings.Contains(line, "setup_code") {
		return
	}
	if len(line) > 2000 {
		line = strings.ToValidUTF8(line[:2000], "")
	}
	if e.lines = append(e.lines, line); len(e.lines) > 5 {
		e.lines = e.lines[1:]
	}
}

func (e *errorLines) String() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return strings.Join(e.lines, "\r\n")
}

// updateService is what ProtoFlixUpdate runs, as SYSTEM: it finishes an update cut short, installs what the
// server asks for, tidies, and ends.
func updateService(stderr io.Writer) int {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		fmt.Fprintln(stderr, "update-service: started by Windows, as the service "+winapp.ServiceUpdate)
		return exitUsage
	}
	return runService(winapp.ServiceUpdate, func(ctx context.Context, say *events) int {
		if err := applyUpdates(ctx); err != nil {
			// Said in the administration too. Not a failure of this service.
			say.error("Update: " + err.Error())
		}
		return exitOK
	})
}

func applyUpdates(ctx context.Context) error {
	l, err := winapp.Installed()
	if err != nil {
		return err
	}
	cfg, err := config.Load(envWithFile(os.LookupEnv, l.EnvFile()))
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	keys, err := updates.ParseKeys(buildinfo.UpdateKeys)
	if err != nil {
		return err
	}
	a := updates.NewWindowsApplier(l, cfg.DataDir, buildinfo.Version, keys, cfg.HTTPAddr)
	a.Root = releaseRoot()
	before, err := winapp.ServiceExe(winapp.Service)
	if err != nil {
		return err
	}
	for {
		merr := a.Main(ctx)
		now, err := winapp.ServiceExe(winapp.Service)
		if err != nil {
			return errors.Join(merr, err)
		}
		if merr != nil || ctx.Err() != nil || now != before || !a.Asked() {
			// Both services in the same version, whatever was cut short, and Windows
			// looking after the server again.
			if own, err := winapp.ServiceExe(winapp.ServiceUpdate); err == nil && own != now {
				merr = errors.Join(merr, winapp.Point(filepath.Dir(now)))
			}
			merr = errors.Join(merr, winapp.Restarts(true))
			if merr == nil {
				merr = tidy(l, filepath.Dir(now))
			}
			return merr
		}
	}
}

// tidy removes the versions left, but for the one in service and this one, and
// has what names the version follow it.
func tidy(l winapp.Layout, dir string) error {
	own, err := os.Executable()
	if err != nil {
		return err
	}
	winapp.Prune(l, dir, filepath.Dir(own))
	v := l.VersionOf(filepath.Join(dir, winapp.Binary))
	if v == "" {
		return nil
	}
	return errors.Join(winapp.CopyTools(l, v), winapp.WriteCommand(l, v), winapp.Announce(l, v))
}

// shareCmd: protoflix share add <address> | list | remove <address>
func shareCmd(args []string, stdout, stderr io.Writer) int {
	l, err := winapp.Installed()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	fail := func(err error) int {
		if errors.Is(err, fs.ErrPermission) {
			fmt.Fprintln(stderr, "accès refusé : lancez la commande dans un PowerShell ouvert en administrateur")
			return exitUsage
		}
		fmt.Fprintln(stderr, "share:", err)
		return exitError
	}
	switch {
	case len(args) == 1 && args[0] == "list":
		all, err := winapp.Shares(l)
		if err != nil {
			return fail(err)
		}
		if len(all) == 0 {
			fmt.Fprintln(stdout, "Aucun partage. Pour en ajouter un : protoflix share add \\\\nas\\films")
		}
		for _, s := range all {
			fmt.Fprintf(stdout, "%s  (compte : %s)\n", s.Path, s.User)
		}
		return exitOK
	case len(args) == 2 && (args[0] == "add" || args[0] == "remove"):
	default:
		fmt.Fprintln(stderr, `usage: protoflix share add \\nas\films | list | remove \\nas\films`)
		return exitUsage
	}
	path, err := winapp.ShareRoot(args[1])
	if err != nil {
		fmt.Fprintln(stderr, "share:", err)
		return exitUsage
	}
	if _, err := os.Stat(l.Data); err != nil {
		return fail(fmt.Errorf("ProtoFlix n'est pas installé ici : %w", err))
	}
	if args[0] == "remove" {
		switch had, err := winapp.RemoveShare(l, path); {
		case err != nil:
			return fail(err)
		case !had:
			fmt.Fprintln(stderr, "ce partage n'est pas dans la liste")
			return exitUsage
		}
		fmt.Fprintf(stdout, "%s est oublié. ProtoFlix le ferme à son prochain démarrage.\n", path)
		return exitOK
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Fprintf(stdout, "Compte du NAS pour %s : ", path)
	user, err := line(in)
	if err != nil {
		return fail(err)
	}
	fmt.Fprint(stdout, "Mot de passe (il ne s'affiche pas) : ")
	password, err := hidden(in)
	fmt.Fprintln(stdout)
	if err != nil {
		return fail(err)
	}
	switch err := winapp.TryShare(path, user, password); {
	case errors.Is(err, winapp.ErrNotTried):
		fmt.Fprintln(stdout, "Non essayé : cette session est déjà connectée à cette machine sous un autre compte. Le journal d'événements de Windows (ProtoFlix) dira si le serveur y arrive.")
	case err != nil:
		fmt.Fprintf(stderr, "%s ne s'ouvre pas avec ce compte, rien n'est enregistré : %v\n", path, err)
		return exitError
	}
	if err := winapp.AddShare(l, path, user, password); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "Enregistré. Le serveur l'ouvre dans la minute. Dans l'administration, donnez %s comme dossier de la bibliothèque.\n", path)
	return exitOK
}

func line(in *bufio.Reader) (string, error) {
	s, err := in.ReadString('\n')
	if s = strings.TrimRight(s, "\r\n"); s != "" && errors.Is(err, io.EOF) {
		err = nil
	}
	return s, err
}

// hidden reads a line without showing it, when a person types it.
func hidden(in *bufio.Reader) (string, error) {
	h := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		if err := windows.SetConsoleMode(h, mode&^windows.ENABLE_ECHO_INPUT|windows.ENABLE_LINE_INPUT|windows.ENABLE_PROCESSED_INPUT); err != nil {
			return "", err
		}
		defer windows.SetConsoleMode(h, mode)
	}
	return line(in)
}
