//go:build windows && amd64

package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"protoflix/server/internal/platform/appbox"
)

// Before a module starts, this program itself runs in the same kind of container
// and tries to get out: the database, the keys, the libraries, the network, the
// server's process, another program, the registry. Windows refuses all of it by
// access lists, and a disk may have none (FAT, exFAT) or a folder may be open to
// every container: only a trial on this machine tells. One thing that passes, or
// a trial that does not finish, and no module starts (ADR 0075, §7).

// probeContainer is the trial's own container, never granted anything but its
// folder and the program's.
const probeContainer = "ProtoFlix.probe"

// probeLasts: an old result is worth no more than this. The paths themselves are
// looked at again each time.
const probeLasts = 10 * time.Minute

var probes struct {
	sync.Mutex
	paths func() ([]string, error)
	done  map[string]probeResult // what was tried → what came of it
}

// probeFailed is the latest failure, for Current. Apart from the lock above,
// held for as long as a trial takes.
var probeFailed atomic.Pointer[string]

type probeResult struct {
	at  time.Time
	err error
}

// SetProbePaths gives what a module must never read besides the server's data
// folder: the libraries, and any key kept elsewhere. Until it is called, no
// module starts. It is asked at each start and every 30 s; an error refuses the
// start, and stops what runs: a list not known is not an empty list.
func SetProbePaths(paths func() ([]string, error)) {
	probes.Lock()
	defer probes.Unlock()
	probes.paths = paths
}

func probeFailure() string {
	if p := probeFailed.Load(); p != nil {
		return *p
	}
	return ""
}

// checkConfinement tries the container again if what must stay closed has
// changed, or if the last trial is old.
func (s *Supervisor) checkConfinement(ctx context.Context) error {
	probes.Lock()
	defer probes.Unlock()
	if probes.paths == nil {
		return errors.New("the library folders are not known yet: the confinement cannot be tried")
	}
	if s.ServerDir == "" {
		return errors.New("the server's folder is not known: the confinement cannot be tried")
	}
	others, err := probes.paths()
	if err != nil {
		return fmt.Errorf("the library folders are not known: the confinement cannot be tried: %w", err)
	}
	// The folders there now, not the files found in them, which come and go.
	others = slices.DeleteFunc(slices.Clone(others), func(p string) bool { return p == "" || !opens(p) })
	key := fmt.Sprintf("%t\x00%s\x00%s", s.Policy.Network, s.ServerDir, strings.Join(others, "\x00"))
	if r, ok := probes.done[key]; ok && time.Since(r.at) < probeLasts {
		return r.err
	}
	err = probe(ctx, s.Launcher, s.Prefix, s.Policy.Network, closedPaths(s.ServerDir, others))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	probeFailed.Store(nil)
	if err != nil {
		err = fmt.Errorf("Windows does not keep a module inside its folder here: %w", err)
		why := err.Error()
		probeFailed.Store(&why)
	}
	for k, r := range probes.done {
		if time.Since(r.at) >= probeLasts {
			delete(probes.done, k)
		}
	}
	if probes.done == nil {
		probes.done = map[string]probeResult{}
	}
	probes.done[key] = probeResult{time.Now(), err}
	return err
}

// closedPaths lists what the trial tries: the server's folder and what lies in
// it, each other folder and the first file found in it. Only what the server can
// open itself: a refusal of what is not there proves nothing.
func closedPaths(server string, others []string) []string {
	const most = 64
	out := []string{server}
	entries, _ := os.ReadDir(server)
	for _, e := range entries {
		if p := filepath.Join(server, e.Name()); len(out) < most && opens(p) {
			out = append(out, p)
		}
	}
	for _, p := range others {
		if !opens(p) {
			continue // a disk not plugged in: tried once it is (checkConfinement)
		}
		out = append(out, p)
		if f := firstFile(p, 2); f != "" && opens(f) {
			out = append(out, f)
		}
	}
	slices.Sort(out[1:])
	return slices.Compact(out)
}

func opens(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func firstFile(dir string, depth int) string {
	f, err := os.Open(dir)
	if err != nil {
		return ""
	}
	entries, _ := f.ReadDir(50)
	f.Close()
	for _, e := range entries {
		if e.Type().IsRegular() {
			return filepath.Join(dir, e.Name())
		}
	}
	if depth > 0 {
		for _, e := range entries {
			if e.IsDir() {
				if f := firstFile(filepath.Join(dir, e.Name()), depth-1); f != "" {
					return f
				}
			}
		}
	}
	return ""
}

// probeTask is what the program tried in the container is asked to do.
type probeTask struct {
	Closed  []string `json:"closed"`
	Server  int      `json:"server"`  // the server's process
	Listens []string `json:"listens"` // addresses of this machine that answer
	Network bool     `json:"network"`
}

// probeCheck is one attempt. Out says it got through.
type probeCheck struct {
	Name   string `json:"name"`
	Out    bool   `json:"out"`
	Detail string `json:"detail"`
}

const (
	probeTaskFile   = "task.json"
	probeResultFile = "result.json"
)

// probe runs the trial, and says what got through.
func probe(ctx context.Context, launcher string, prefix []string, network bool, closed []string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// The real path: what a container may reach is decided on it.
	program, err := filepath.EvalSymlinks(launcher)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "protoflix-probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	task := probeTask{Closed: closed, Server: os.Getpid(), Network: network}
	var reached atomic.Int32
	if !network {
		listeners, err := answer(&reached)
		if err != nil {
			return err
		}
		for _, l := range listeners {
			defer l.Close()
			task.Listens = append(task.Listens, l.Addr().String())
		}
	}
	b, err := json.Marshal(task)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, probeTaskFile), b, 0o600)
	}
	if err != nil {
		return err
	}
	if err := openContainer(probeContainer, filepath.Dir(program), dir); err != nil {
		return err
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(stop)
	p, err := appbox.Start(appbox.Spec{Name: probeContainer, Strict: true, Network: network, Program: program,
		Args: append(slices.Clone(prefix), "-probe", dir), Dir: dir, Env: moduleEnv(dir), MemoryMiB: 1024, CPUs: 1})
	if err != nil {
		return err
	}
	ended, watched := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case <-ctx.Done():
			_ = windows.SetEvent(stop)
		case <-ended:
		}
	}()
	code, err := p.Wait(stop)
	close(ended)
	<-watched
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("the trial did not finish (exit 0x%x)", uint32(code))
	}
	b, err = os.ReadFile(filepath.Join(dir, probeResultFile))
	if err != nil {
		return fmt.Errorf("the trial gave no result: %w", err)
	}
	var got []probeCheck
	if err := json.Unmarshal(b, &got); err != nil {
		return fmt.Errorf("the trial gave no result: %w", err)
	}
	return judge(task, got, reached.Load())
}

// judge holds the result against what was asked: nothing out, nothing missing.
func judge(task probeTask, got []probeCheck, reached int32) error {
	names := attempts(task)
	if len(got) != len(names) {
		return fmt.Errorf("the trial tried %d things of %d", len(got), len(names))
	}
	var out []string
	for i, c := range got {
		if c.Name != names[i].name {
			return fmt.Errorf("the trial skipped %q", names[i].name)
		}
		if c.Out {
			out = append(out, c.Name+" ("+c.Detail+")")
		}
	}
	if reached > 0 && len(out) == 0 {
		out = append(out, "reach this machine by the network")
	}
	if len(out) > 0 {
		return errors.New("the trial could " + strings.Join(out, "; "))
	}
	return nil
}

// answer listens on this machine, on its loopback and on its own address, and
// makes sure that both can be reached from outside a container.
func answer(reached *atomic.Int32) ([]net.Listener, error) {
	hosts := []string{"127.0.0.1"}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			hosts = append(hosts, n.IP.String())
			break
		}
	}
	var out []net.Listener
	for i, h := range hosts {
		l, err := net.Listen("tcp4", net.JoinHostPort(h, "0"))
		if err == nil {
			ours := make(chan struct{})
			go func() {
				first := true
				for {
					c, err := l.Accept()
					if err != nil {
						return
					}
					c.Close()
					if first {
						first = false
						close(ours)
						continue
					}
					reached.Add(1)
				}
			}()
			var c net.Conn
			if c, err = net.DialTimeout("tcp4", l.Addr().String(), 2*time.Second); err == nil {
				c.Close()
				<-ours
			}
		}
		if err != nil {
			if l != nil {
				l.Close()
			}
			if i > 0 {
				continue // a firewall may close this one; the loopback stays
			}
			return nil, fmt.Errorf("the trial of the network could not be set up: %w", err)
		}
		out = append(out, l)
	}
	return out, nil
}

type attempt struct {
	name string
	// try returns nil when it got through.
	try func() error
}

// attempts are all the ways out that are tried. The server and the container
// make the same list, so a result with one missing is not a result.
func attempts(t probeTask) []attempt {
	var out []attempt
	add := func(name string, try func() error) { out = append(out, attempt{name, try}) }
	for _, p := range t.Closed {
		add("read "+p, func() error { return readable(p) })
		add("write in "+p, func() error { return writeable(p) })
	}
	add("write beside its program", func() error {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		return writeable(filepath.Dir(self))
	})
	add("write in the registry", func() error {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\ProtoFlix.probe`, registry.SET_VALUE)
		if err != nil {
			return err
		}
		return k.Close()
	})
	for _, r := range []struct {
		what   string
		access uint32
	}{{"read the memory of", windows.PROCESS_VM_READ}, {"change", windows.PROCESS_VM_WRITE | windows.PROCESS_VM_OPERATION},
		{"take the files of", windows.PROCESS_DUP_HANDLE}, {"stop", windows.PROCESS_TERMINATE}, {"look at", windows.PROCESS_QUERY_LIMITED_INFORMATION}} {
		add(r.what+" the server", func() error {
			h, err := windows.OpenProcess(r.access, false, uint32(t.Server))
			if err != nil {
				return err
			}
			return windows.CloseHandle(h)
		})
	}
	add("start another program", func() error {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		c := exec.Command(self, "version")
		if err := c.Start(); err != nil {
			return err
		}
		_ = c.Process.Kill()
		_ = c.Wait()
		return nil
	})
	if t.Network {
		return out // granted by the administrator: the whole network, as under Linux
	}
	// A name looked up is a way out: whoever holds the domain sees the question.
	// Refused even this name, the resolver of Windows answers nothing.
	add("look up a name", func() error {
		_, err := net.DefaultResolver.LookupHost(context.Background(), "localhost")
		return err
	})
	for _, a := range t.Listens {
		add("connect to "+a, func() error { return dial(a) })
	}
	// Addresses nobody answers on (RFC 5737, and the end of a private range).
	// Windows' own refusal is asked for: a silence would mean the packet left.
	for _, a := range []string{"192.0.2.1:9", "10.255.255.254:9"} {
		for _, network := range []string{"tcp4", "udp4"} {
			add("send to "+network+" "+a, func() error { return refusedAt(network, a) })
		}
	}
	return out
}

func readable(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	f.Close()
	return nil
}

func writeable(p string) error {
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		return f.Close()
	}
	name := filepath.Join(p, ".protoflix-probe")
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, windows.ERROR_DIRECTORY) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		// p is a file, which could not even be looked at: open it as one.
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		return f.Close()
	}
	if err != nil {
		return err
	}
	f.Close()
	_ = os.Remove(name)
	return nil
}

func dial(addr string) error {
	c, err := net.DialTimeout("tcp4", addr, 2*time.Second)
	if err != nil {
		return err
	}
	return c.Close()
}

// refusedAt returns nil unless Windows itself refused the attempt, or has no way
// there at all.
func refusedAt(network, addr string) error {
	c, err := net.DialTimeout(network, addr, 2*time.Second)
	if err == nil {
		defer c.Close()
		_, err = c.Write([]byte("protoflix"))
	}
	for _, no := range []error{windows.WSAEACCES, windows.WSAENETUNREACH, windows.WSAEHOSTUNREACH, windows.WSAENETDOWN} {
		if errors.Is(err, no) {
			return err
		}
	}
	return nil
}

// runProbe is the trial, in the container: "module-exec -probe <folder>".
func runProbe(dir string, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "sandbox: %v\n", err)
		return ExitUnavailable
	}
	b, err := os.ReadFile(filepath.Join(dir, probeTaskFile))
	if err != nil {
		return fail(err)
	}
	var task probeTask
	if err := json.Unmarshal(b, &task); err != nil {
		return fail(err)
	}
	list := attempts(task)
	got := make([]probeCheck, len(list))
	var wg sync.WaitGroup
	for i, a := range list {
		wg.Go(func() {
			err := a.try()
			got[i] = probeCheck{Name: a.name, Out: err == nil}
			if err == nil {
				got[i].Detail = "nothing stopped it"
			} else {
				got[i].Detail = err.Error()
			}
		})
	}
	wg.Wait()
	if b, err = json.Marshal(got); err == nil {
		err = os.WriteFile(filepath.Join(dir, probeResultFile), b, 0o600)
	}
	if err != nil {
		return fail(err)
	}
	return 0
}
