//go:build windows

package appbox

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const testBox = "ProtoFlix.test.appbox"

// The test binary stands for the confined program ("in-box") and for a launcher
// ("launcher").
func TestMain(m *testing.M) {
	if len(os.Args) > 2 {
		switch os.Args[1] {
		case "in-box":
			inBox(os.Args[2], os.Args[3:])
			return
		case "launcher":
			launcher(os.Args[2])
			return
		case "from-service":
			fromService(os.Args[2])
			return
		}
	}
	if err := Register(testBox); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	self, err := os.Executable()
	if err == nil {
		err = GrantProgram(filepath.Dir(self), testBox, true)
	}
	if err == nil {
		err = GrantProgram(filepath.Dir(self), testBox, false)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	if err := Unregister(testBox); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func inBox(mode string, args []string) {
	switch mode {
	case "exit":
		n, _ := strconv.Atoi(args[0])
		os.Exit(n)
	case "wait":
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		time.Sleep(time.Minute)
	case "read":
		_, err := os.ReadFile(args[0])
		fmt.Println(err)
	case "write":
		fmt.Println(os.WriteFile(args[0], []byte("x"), 0o600))
	case "open":
		pid, _ := strconv.Atoi(args[0])
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ|windows.PROCESS_DUP_HANDLE, false, uint32(pid))
		if err == nil {
			windows.CloseHandle(h)
		}
		fmt.Println(err)
	case "chdir":
		fmt.Println(os.Chdir(args[0]))
	case "window":
		if err := user32.Load(); err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println("user32 ready")
	case "env":
		fmt.Println(strings.Join(os.Environ(), "\n"))
	case "run":
		fmt.Println(exec.Command(os.Args[0], "in-box", "exit", "0").Run())
	case "dial":
		c, err := net.DialTimeout("tcp4", args[0], 2*time.Second)
		if err == nil {
			c.Close()
		}
		fmt.Println(err)
	case "handle":
		h, _ := strconv.ParseUint(args[0], 10, 64)
		fmt.Println(windows.SetHandleInformation(windows.Handle(h), 0, 0))
	case "allocate":
		_, err := windows.VirtualAlloc(0, 512<<20, windows.MEM_RESERVE|windows.MEM_COMMIT, windows.PAGE_READWRITE)
		fmt.Println(err)
	}
}

// launcher holds a program that lasts, until it is killed. It is itself in a job
// that ends with it, as the server is: the program's own job goes inside.
func launcher(dir string) {
	outer, err := windows.CreateJobObject(nil, nil)
	if err == nil {
		var l windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		l.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		_, err = windows.SetInformationJobObject(outer, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&l)), uint32(unsafe.Sizeof(l)))
	}
	if err == nil {
		err = windows.AssignProcessToJobObject(outer, windows.CurrentProcess())
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	self, _ := os.Executable()
	p, err := Start(Spec{Name: testBox, Program: self, Args: []string{"in-box", "wait"}, Dir: dir, Env: testEnv(), Key: FolderKey(dir)})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(p.PID)
	_, _ = p.Wait(0)
}

func testEnv() []string { return []string{"SystemRoot=" + os.Getenv("SystemRoot")} }

// ask runs one mode in the container, and gives its answer.
func ask(t *testing.T, s Spec, mode string, args ...string) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	self, _ := os.Executable()
	s.Name, s.Program, s.Args, s.Env = testBox, self, append([]string{"in-box", mode}, args...), testEnv()
	s.Stdout, s.Stderr = windows.Handle(w.Fd()), windows.Handle(w.Fd())
	p, err := Start(s)
	w.Close()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r) // before the wait: a full pipe would hold it
	code, err := p.Wait(0)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b)), code
}

func work(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	key := FolderKey(dir)
	if err := GrantKey(dir, key, true); err != nil {
		t.Fatal(err)
	}
	return dir, key
}

func alive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

func TestExitCode(t *testing.T) {
	dir, key := work(t)
	if _, code := ask(t, Spec{Dir: dir, Key: key}, "exit", "7"); code != 7 {
		t.Errorf("code %d", code)
	}
}

// Windows changes what it is given: this says what the program really gets.
func TestEnvironment(t *testing.T) {
	t.Setenv("PROTOFLIX_SECRET", "x")
	dir, key := work(t)
	got, _ := ask(t, Spec{Dir: dir, Key: key}, "env")
	t.Log(got)
	if strings.Contains(got, "PROTOFLIX_SECRET") {
		t.Error("the server's settings reached it")
	}
}

func TestOnlyItsFolder(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "protoflix.db")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	other, _ := work(t)
	for _, strict := range []bool{false, true} {
		dir, key := work(t)
		s := Spec{Dir: dir, Key: key, Strict: strict}
		// Accents, spaces, and a path past 260 characters.
		deep := filepath.Join(dir, "Été à la mer 映画", strings.Repeat("d", 120), strings.Repeat("e", 120))
		if err := os.MkdirAll(deep, 0o700); err != nil {
			t.Fatal(err)
		}
		if got, _ := ask(t, s, "write", filepath.Join(deep, "é.txt")); got != "<nil>" {
			t.Errorf("strict %v, its own folder: %s", strict, got)
		}
		if got, _ := ask(t, s, "chdir", dir); got != "<nil>" {
			t.Errorf("strict %v, work in its own folder: %s", strict, got)
		}
		for _, p := range []string{secret, os.Getenv("USERPROFILE") + `\ntuser.dat`} {
			if got, _ := ask(t, s, "read", p); !strings.Contains(got, windows.ERROR_ACCESS_DENIED.Error()) {
				t.Errorf("strict %v, read %s: %s", strict, p, got)
			}
		}
		if got, _ := ask(t, s, "write", filepath.Join(other, "x")); !strings.Contains(got, windows.ERROR_ACCESS_DENIED.Error()) {
			t.Errorf("strict %v, another one's folder: %s", strict, got)
		}
		if got, _ := ask(t, s, "run"); got == "<nil>" {
			t.Errorf("strict %v: it started a program", strict)
		}
	}
}

func TestGrantLongPathOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("a", 150), strings.Repeat("b", 150))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	count := func() uint16 {
		sd, err := windows.GetNamedSecurityInfo(longPath(dir), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		acl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		return acl.AceCount
	}
	before := count()
	if err := GrantKey(dir, FolderKey(dir), true); err != nil {
		t.Fatal(err)
	}
	once := count()
	for range 3 {
		if err := GrantKey(dir, FolderKey(dir), true); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(); once == before || got != once {
		t.Errorf("%d entries, then %d, then %d", before, once, got)
	}
}

// A service cannot change the rights of Program Files, and need not.
func TestProgramFilesIsOpenAlready(t *testing.T) {
	dir := filepath.Join(os.Getenv("ProgramFiles"), "Common Files")
	for _, strict := range []bool{false, true} {
		if err := GrantProgram(dir, testBox, strict); err != nil {
			t.Errorf("strict %v: %v", strict, err)
		}
	}
}

func TestNoNetwork(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	reached := make(chan struct{}, 4)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
			reached <- struct{}{}
		}
	}()
	dir, key := work(t)
	if got, _ := ask(t, Spec{Dir: dir, Key: key}, "dial", l.Addr().String()); got == "<nil>" {
		t.Error("it reached this machine")
	}
	got, _ := ask(t, Spec{Dir: dir, Key: key}, "dial", "192.0.2.1:9")
	if !strings.Contains(got, windows.WSAEACCES.Error()) {
		t.Errorf("not refused by Windows: %s", got)
	}
	select {
	case <-reached:
		t.Error("a connection came")
	default:
	}
}

func TestOnlyItsHandles(t *testing.T) {
	f, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// A number high enough for the program not to have one of its own there.
	var h windows.Handle
	me := windows.CurrentProcess()
	for h < 0x4000 {
		if err := windows.DuplicateHandle(me, windows.Handle(f.Fd()), me, &h, 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
	}
	if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		t.Fatal(err)
	}
	dir, key := work(t)
	if got, _ := ask(t, Spec{Dir: dir, Key: key, Handles: []windows.Handle{h}}, "handle", fmt.Sprint(uint64(h))); got != "<nil>" {
		t.Errorf("a handle given: %s", got)
	}
	if got, _ := ask(t, Spec{Dir: dir, Key: key}, "handle", fmt.Sprint(uint64(h))); got == "<nil>" {
		t.Error("a handle not given reached it")
	}
}

// Two programs of one container, each with its key: neither opens the other.
func TestKeysKeepProgramsApart(t *testing.T) {
	self, _ := os.Executable()
	start := func(dir, key string) *Process {
		p, err := Start(Spec{Name: testBox, Program: self, Args: []string{"in-box", "wait"}, Dir: dir, Env: testEnv(), Key: key})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Kill(); _, _ = p.Wait(0) })
		return p
	}
	d1, k1 := work(t)
	first := start(d1, k1)
	if got, _ := ask(t, Spec{Dir: d1, Key: k1}, "open", fmt.Sprint(first.PID)); got != "<nil>" {
		t.Errorf("the same key: %s", got) // the refusal below is then the key's
	}
	d2, k2 := work(t)
	if got, _ := ask(t, Spec{Dir: d2, Key: k2}, "open", fmt.Sprint(first.PID)); !strings.Contains(got, windows.ERROR_ACCESS_DENIED.Error()) {
		t.Errorf("another key: %s", got)
	}
}

func TestMemoryLimit(t *testing.T) {
	dir, key := work(t)
	if got, _ := ask(t, Spec{Dir: dir, Key: key}, "allocate"); got != "<nil>" {
		t.Fatal(got)
	}
	if got, _ := ask(t, Spec{Dir: dir, Key: key, MemoryMiB: 256}, "allocate"); got == "<nil>" {
		t.Error("512 MiB taken under 256 MiB")
	}
}

func TestStopEvent(t *testing.T) {
	dir, key := work(t)
	self, _ := os.Executable()
	p, err := Start(Spec{Name: testBox, Program: self, Args: []string{"in-box", "wait"}, Dir: dir, Env: testEnv(), Key: key})
	if err != nil {
		t.Fatal(err)
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(stop)
	time.AfterFunc(100*time.Millisecond, func() { _ = windows.SetEvent(stop) })
	if code, err := p.Wait(stop); code != 1 || err != nil {
		t.Errorf("%d %v", code, err)
	}
	if alive(p.PID) {
		t.Error("still running")
	}
}

// The launcher killed takes the program along; its priority goes to the program.
func TestFollowsItsLauncher(t *testing.T) {
	dir, _ := work(t)
	self, _ := os.Executable()
	cmd := exec.Command(self, "launcher", dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	line, _ := bufio.NewReader(out).ReadString('\n')
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("launcher: %q", line)
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err := windows.SetPriorityClass(h, windows.BELOW_NORMAL_PRIORITY_CLASS); err != nil {
		t.Fatal(err)
	}
	c, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(c)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}
	until("the program kept its priority", func() bool {
		class, err := windows.GetPriorityClass(c)
		return err == nil && class == windows.BELOW_NORMAL_PRIORITY_CLASS
	})
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		t.Fatal(err)
	}
	until("the program outlived its launcher", func() bool { return !alive(uint32(pid)) })
}
