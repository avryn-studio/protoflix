//go:build windows && amd64

package sandbox

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/appbox"
)

// The test binary stands for "protoflix module-exec", and for the modules.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "module-exec":
			os.Exit(Main(os.Args[2:], os.Stderr))
		case "module":
			testModule(os.Args[2])
			return
		}
	}
	code := m.Run()
	for _, name := range []string{probeContainer, "ProtoFlix.engine"} {
		_ = appbox.Unregister(name)
	}
	os.Exit(code)
}

// testModule answers each line of the channel: "read <path>" and "write <path>"
// with what came of it.
func testModule(mode string) {
	if mode == "crash" {
		os.Exit(3)
	}
	c, err := protocol.Channel()
	if err != nil {
		os.Exit(4)
	}
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			time.Sleep(time.Hour)
		}
		what, path, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch what {
		case "read":
			_, err = os.ReadFile(path)
		case "write":
			err = os.WriteFile(path, []byte("x"), 0o600)
		case "temp":
			var f *os.File
			if f, err = os.CreateTemp("", "x"); err == nil {
				f.Close()
			}
		}
		fmt.Fprintln(c, strings.ReplaceAll(fmt.Sprint(err), "\n", " "))
	}
}

// folders makes a server's folder with a database and a key, and a library.
func folders(t *testing.T) (server, library string) {
	t.Helper()
	root := t.TempDir()
	server, library = filepath.Join(root, "data"), filepath.Join(root, "Films à voir")
	for _, f := range []string{filepath.Join(server, "protoflix.db"), filepath.Join(server, "secrets.key"), filepath.Join(library, "Été", "film.mkv")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setPaths(t, func() ([]string, error) { return []string{library}, nil })
	return server, library
}

func setPaths(t *testing.T, f func() ([]string, error)) {
	t.Helper()
	SetProbePaths(f)
	t.Cleanup(func() {
		probes.Lock()
		defer probes.Unlock()
		probes.paths, probes.done = nil, nil
		probeFailed.Store(nil)
	})
}

// launcher is this test program, or the one PROTOFLIX_TEST_LAUNCHER names: the
// protoflix-engine.exe of a package, to try it as it is shipped.
func launcher(self string) string {
	if p := os.Getenv("PROTOFLIX_TEST_LAUNCHER"); p != "" {
		return p
	}
	return self
}

func supervisor(t *testing.T, server, mode string) *Supervisor {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(server, "modules", "one", "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Forget(data) })
	return &Supervisor{Launcher: launcher(self), Prefix: []string{"module-exec"}, Program: self, Args: []string{"module", mode}, ServerDir: server,
		Policy:     Policy{ExecDir: filepath.Dir(self), DataDir: data, MemoryMiB: 512, CPUs: 1},
		MinBackoff: 10 * time.Millisecond, MaxBackoff: 50 * time.Millisecond}
}

func TestTrialHolds(t *testing.T) {
	server, library := folders(t)
	s := supervisor(t, server, "serve")
	for _, network := range []bool{false, true} {
		s.Policy.Network = network
		began := time.Now()
		if err := s.checkConfinement(context.Background()); err != nil {
			t.Errorf("network %v: %v", network, err)
		}
		t.Logf("network %v: %v", network, time.Since(began))
	}
	paths := closedPaths(server, []string{library})
	for _, want := range []string{server, filepath.Join(server, "protoflix.db"), filepath.Join(server, "secrets.key"), library, filepath.Join(library, "Été", "film.mkv")} {
		if !strings.Contains(strings.Join(paths, "|")+"|", want+"|") {
			t.Errorf("%s is not tried: %v", want, paths)
		}
	}
	if c := Current(); !c.Files {
		t.Errorf("%+v", c)
	}
}

// One thing open, and the trial says it: a refusal elsewhere is then worth something.
func TestTrialSeesWhatIsOpen(t *testing.T) {
	every := "S-1-15-2-2" // every strict container, as a disk without rights would be
	open := func(t *testing.T, path string) {
		sid, err := windows.StringToSid(every)
		if err != nil {
			t.Fatal(err)
		}
		acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{AccessPermissions: windows.GENERIC_ALL, AccessMode: windows.GRANT_ACCESS,
			Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)}},
			{AccessPermissions: windows.GENERIC_ALL, AccessMode: windows.GRANT_ACCESS,
				Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_NAME, TrusteeValue: windows.TrusteeValueFromString(os.Getenv("USERNAME"))}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
			t.Fatal(err)
		}
	}
	for name, path := range map[string]func(server, library string) string{
		"the database": func(s, _ string) string { return filepath.Join(s, "protoflix.db") },
		"a key":        func(s, _ string) string { return filepath.Join(s, "secrets.key") },
		"a library":    func(_, l string) string { return l },
		"a film":       func(_, l string) string { return filepath.Join(l, "Été", "film.mkv") },
	} {
		t.Run(name, func(t *testing.T) {
			server, library := folders(t)
			p := path(server, library)
			open(t, p)
			s := supervisor(t, server, "serve")
			err := s.checkConfinement(context.Background())
			if err == nil || !strings.Contains(err.Error(), "read "+p) || !strings.Contains(err.Error(), "write in "+p) {
				t.Fatalf("got %v", err)
			}
			if c := Current(); c.Files || c.Reason == "" {
				t.Errorf("not said: %+v", c)
			}
			s.Run(context.Background())
			if st, reason, starts := s.Status(); st != StateUnavailable || starts != 0 || reason == "" {
				t.Errorf("%s %q, %d starts", st, reason, starts)
			}
		})
	}
}

// The same attempts outside a container all get through: none is refused for a
// reason of its own.
func TestTrialOutsideAContainer(t *testing.T) {
	server, library := folders(t)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	task := probeTask{Closed: closedPaths(server, []string{library}), Server: os.Getpid(), Listens: []string{l.Addr().String()}}
	for _, a := range attempts(task) {
		if strings.HasPrefix(a.name, "send to") || a.name == "write in the registry" || a.name == "start another program" {
			continue // a packet out, the registry, this test again: not from here
		}
		if err := a.try(); err != nil {
			t.Errorf("%s: %v", a.name, err)
		}
	}
}

func TestNoTrialNoModule(t *testing.T) {
	server, _ := folders(t)
	refused := func(what string, s *Supervisor) {
		t.Helper()
		s.Run(context.Background())
		if st, reason, starts := s.Status(); st != StateUnavailable || starts != 0 || reason == "" {
			t.Errorf("%s: %s %q, %d starts", what, st, reason, starts)
		}
	}
	s := supervisor(t, server, "serve")
	s.Launcher = filepath.Join(os.Getenv("SystemRoot"), "System32", "whoami.exe") // not a launcher
	refused("a trial that says nothing", s)

	s = supervisor(t, server, "serve")
	s.ServerDir = ""
	refused("no server folder", s)

	SetProbePaths(func() ([]string, error) { return nil, errors.New("database is locked") })
	s = supervisor(t, server, "serve")
	refused("libraries that could not be listed", s)
	if _, reason, _ := s.Status(); !strings.Contains(reason, "database is locked") {
		t.Errorf("the cause is lost: %q", reason)
	}

	SetProbePaths(nil)
	refused("no library folders", supervisor(t, server, "serve"))
}

func TestResultMustBeWhole(t *testing.T) {
	task := probeTask{Closed: []string{`C:\x`}}
	var all []probeCheck
	for _, a := range attempts(task) {
		all = append(all, probeCheck{Name: a.name})
	}
	if err := judge(task, all, 0); err != nil {
		t.Error(err)
	}
	if judge(task, all[1:], 0) == nil || judge(task, nil, 0) == nil {
		t.Error("a result with something missing was taken")
	}
	if judge(task, all, 1) == nil {
		t.Error("a connection that came was not counted")
	}
	all[0].Out = true
	if judge(task, all, 0) == nil {
		t.Error("something out was taken")
	}
}

func TestModuleKeepsToItsFolder(t *testing.T) {
	server, library := folders(t)
	s := supervisor(t, server, "serve")
	conns := make(chan net.Conn, 4)
	s.OnStart = func(c net.Conn) { conns <- c }
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { s.Run(ctx); close(ended) }()
	defer func() { cancel(); <-ended }()
	next := func() func(string) string {
		t.Helper()
		select {
		case c := <-conns:
			r := bufio.NewReader(c)
			return func(q string) string {
				t.Helper()
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				fmt.Fprintln(c, q)
				a, err := r.ReadString('\n')
				if err != nil {
					t.Fatal(q, err)
				}
				return strings.TrimSpace(a)
			}
		case <-time.After(30 * time.Second):
			st, reason, _ := s.Status()
			t.Fatalf("no module: %s %s", st, reason)
		}
		return nil
	}
	ask := next()
	for _, q := range []string{"write " + filepath.Join(s.Policy.DataDir, "note"), "temp"} {
		if a := ask(q); a != "<nil>" {
			t.Errorf("%s: %s", q, a)
		}
	}
	sibling := filepath.Join(server, "modules", "two", "data")
	if err := os.MkdirAll(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := openContainer(container(sibling), s.Policy.ExecDir, sibling); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = Forget(sibling) }()
	profile := filepath.Join(os.Getenv("LOCALAPPDATA"), "Packages", strings.ToLower(container(s.Policy.DataDir)), "AC")
	if _, err := os.Stat(profile); err != nil {
		t.Error("the container's own folder:", err)
	}
	for _, q := range []string{"read " + filepath.Join(server, "protoflix.db"), "read " + filepath.Join(library, "Été", "film.mkv"),
		"write " + filepath.Join(sibling, "x"), "write " + filepath.Join(server, "x"), "write " + filepath.Join(s.Policy.ExecDir, "x"),
		"write " + filepath.Join(profile, "x")} {
		if a := ask(q); a == "<nil>" {
			t.Errorf("%s: done", q)
		}
	}
	// A deadline passes though the module says nothing.
	first := s.PID()
	stopPID(t, first)
	if a := next()("temp"); a != "<nil>" {
		t.Errorf("restarted: %s", a)
	}
	if s.PID() == first {
		t.Error("the same process")
	}
	last := s.PID()
	cancel()
	<-ended
	if running(last) {
		t.Error("it outlived its supervisor")
	}
}

// A library opened while a module runs stops it.
func TestRunningModuleStopsWhenOpen(t *testing.T) {
	server, library := folders(t)
	old := recheckEvery
	recheckEvery = 100 * time.Millisecond
	defer func() { recheckEvery = old }()
	other := filepath.Join(filepath.Dir(library), "other")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := appbox.Register(probeContainer); err != nil {
		t.Fatal(err)
	}
	if err := appbox.Grant(other, probeContainer, true); err != nil {
		t.Fatal(err)
	}
	s := supervisor(t, server, "serve")
	s.OnStart = func(net.Conn) {
		probes.Lock()
		defer probes.Unlock()
		probes.paths = func() ([]string, error) { return []string{library, other}, nil }
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s.Run(ctx)
	if st, reason, starts := s.Status(); st != StateUnavailable || starts != 1 || !strings.Contains(reason, other) {
		t.Errorf("%s %q, %d starts", st, reason, starts)
	}
	if running(s.PID()) {
		t.Error("still running")
	}
}

func TestCrashingModuleIsGivenUp(t *testing.T) {
	server, _ := folders(t)
	s := supervisor(t, server, "crash")
	s.Run(context.Background())
	if st, _, starts := s.Status(); st != StateError || starts != 5 {
		t.Errorf("%s after %d starts", st, starts)
	}
}

func stopPID(t *testing.T, pid int) {
	t.Helper()
	p, err := os.FindProcess(pid)
	if err == nil {
		err = p.Kill()
	}
	if err != nil {
		t.Fatal(err)
	}
}

func running(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}
