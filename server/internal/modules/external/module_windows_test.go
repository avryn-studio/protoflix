//go:build windows && amd64

package external

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/appbox"
)

// The test binary stands for "protoflix module-exec".
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "module-exec" {
		os.Exit(sandbox.Main(os.Args[2:], os.Stderr))
	}
	code := m.Run()
	_ = appbox.Unregister("ProtoFlix.probe")
	_ = appbox.Unregister("ProtoFlix.engine")
	os.Exit(code)
}

// running makes a module whose program is a copy of testmod under the given
// name, beside a server's folder with a database, and a library.
func running(t *testing.T, program string, o Options) (*Module, string) {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "data", "modules", "store", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(bin, program), "./testdata/testmod")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	library := filepath.Join(root, "library")
	if err := os.Mkdir(library, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", "protoflix.db"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	sandbox.SetProbePaths(func() ([]string, error) { return []string{library}, nil })
	d, err := ParseDefinition(strings.NewReader(strings.Replace(goodManifest, `"program": "testmod"`, `"program": "`+program+`"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if p := os.Getenv("PROTOFLIX_TEST_LAUNCHER"); p != "" { // a package's own, as shipped
		self = p
	}
	o.DataDir, o.Launcher, o.LauncherArgs = filepath.Join(root, "data"), self, []string{"module-exec"}
	o.MinBackoff, o.MaxBackoff = 10*time.Millisecond, 40*time.Millisecond
	m := New(d, bin, o)
	t.Cleanup(func() {
		m.Close()
		if m.finished != nil {
			<-m.finished
		}
		_ = sandbox.Forget(m.dataDir)
		sandbox.SetProbePaths(nil)
	})
	return m, root
}

func report(t *testing.T, m *Module, settings map[string]any) map[string]string {
	t.Helper()
	settings["report"] = "yes"
	if settings["key"] == nil {
		settings["key"] = "k"
	}
	m.Configure(context.Background(), true, settings)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Settings arrive shortly after the hello: wait for the report.
	for {
		err := m.Check(ctx)
		if err != nil && strings.HasPrefix(err.Error(), "{") {
			out := map[string]string{}
			if jerr := json.Unmarshal([]byte(err.Error()), &out); jerr != nil {
				t.Fatalf("report %q: %v", err, jerr)
			}
			return out
		}
		if ctx.Err() != nil {
			t.Fatalf("no report: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func alive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

func TestConfinedModuleReachesOnlyItsBroker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("through")) }))
	defer srv.Close()
	m, root := running(t, "testmod", Options{FetchClient: testClient(srv)})
	ask := map[string]any{"key": "s3cr3t", "fetch": srv.URL + "/a", "read": filepath.Join(root, "data", "protoflix.db"), "dial": srv.Listener.Addr().String()}
	got := report(t, m, ask)
	if got["key"] != "s3cr3t" {
		t.Errorf("settings: %v", got)
	}
	if got["fetch"] != "200 through <nil>" {
		t.Errorf("fetch through the broker: %q", got["fetch"])
	}
	if got["read"] == "<nil>" {
		t.Error("the module read the server's file")
	}
	if c, err := net.Dial("tcp", srv.Listener.Addr().String()); err != nil {
		t.Error(err) // the refusal below would prove nothing
	} else {
		c.Close()
	}
	if got["socket"] == "<nil>" {
		t.Error("the module reached the network by itself")
	}
	if got["write"] != "<nil>" {
		t.Errorf("writing in its data: %s", got["write"])
	}
	for _, n := range m.Notices() {
		if n.Code == "no_confinement" || n.Code == "no_limits" {
			t.Errorf("notice %+v", n)
		}
	}

	// Killed, it comes back with its settings; switched off, it ends.
	pid, _ := strconv.Atoi(got["pid"])
	p, err := os.FindProcess(pid)
	if err == nil {
		err = p.Kill()
	}
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a new process with its settings", func() bool {
		next := report(t, m, ask)
		n, _ := strconv.Atoi(next["pid"])
		if n == pid || next["key"] != "s3cr3t" {
			return false
		}
		pid = n
		return true
	})
	if !alive(pid) {
		t.Fatal("not running")
	}
	m.Configure(context.Background(), false, map[string]any{})
	waitUntil(t, "the process to end", func() bool { return !alive(pid) })
	if err := m.Purge(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.dataDir); !os.IsNotExist(err) {
		t.Errorf("data kept: %v", err)
	}
}

// Without a trial that holds, the module stays closed, and says why.
func TestUntriedModuleStaysClosed(t *testing.T) {
	m, _ := running(t, "testmod", Options{})
	sandbox.SetProbePaths(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m.Configure(ctx, true, map[string]any{"key": "k"})
	if err := m.Check(ctx); err == nil || !strings.Contains(err.Error(), "ne peut pas démarrer") {
		t.Errorf("got %v", err)
	}
}

func TestDiskFree(t *testing.T) {
	free, total, err := diskFree(t.TempDir())
	if err != nil || free == 0 || total < free {
		t.Errorf("%d of %d: %v", free, total, err)
	}
}
