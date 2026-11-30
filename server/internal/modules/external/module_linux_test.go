//go:build linux && (amd64 || arm64)

package external

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/sandbox"
)

// The test binary stands for "protoflix module-exec".
func TestMain(m *testing.M) {
	if os.Getenv("EXTERNAL_TEST_LAUNCHER") == "1" {
		os.Exit(sandbox.Main(os.Args[1:], os.Stderr))
	}
	os.Exit(m.Run())
}

func buildTestmod(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("EXTERNAL_TESTMOD"); p != "" {
		return p
	}
	out := filepath.Join(t.TempDir(), "testmod")
	cmd := exec.Command("go", "build", "-o", out, "./testdata/testmod")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	return out
}

// running makes a module whose program is a copy of testmod under the given name.
func running(t *testing.T, program string, o Options) (*Module, string) {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(buildTestmod(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, program), b, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := ParseDefinition(strings.NewReader(strings.Replace(goodManifest, `"program": "testmod"`, `"program": "`+program+`"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The supervisor clears the environment: a script tells the binary its role.
	wrap := filepath.Join(root, "launcher.sh")
	body := fmt.Sprintf("#!/bin/sh\nEXTERNAL_TEST_LAUNCHER=1 exec %q \"$@\"\n", self)
	if err := os.WriteFile(wrap, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	o.DataDir, o.Launcher = filepath.Join(root, "data"), wrap
	o.MinBackoff, o.MaxBackoff = 10*time.Millisecond, 40*time.Millisecond
	m := New(d, bin, o)
	t.Cleanup(m.Close)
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

func alive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	_, after, ok := strings.Cut(string(b), ") ")
	return ok && !strings.HasPrefix(after, "Z")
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

func TestStateFollowsTheProgram(t *testing.T) {
	m, _ := running(t, "testmod", Options{})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m.Configure(ctx, true, map[string]any{})
	var setup modules.SetupNeeded
	if err := m.Check(ctx); !errors.As(err, &setup) || string(setup) != "no key" {
		t.Fatalf("without key: %v", err)
	}
	m.Configure(ctx, true, map[string]any{"key": "s3cr3t"})
	waitUntil(t, "the key to arrive", func() bool { return m.Check(ctx) == nil })
}

func TestConfinedModuleReachesOnlyItsBroker(t *testing.T) {
	if !sandbox.Current().Files {
		t.Skip("no Landlock here")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("through")) }))
	defer srv.Close()
	m, root := running(t, "testmod", Options{FetchClient: testClient(srv)})
	secret := filepath.Join(root, "protoflix.db")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := report(t, m, map[string]any{"key": "s3cr3t", "fetch": srv.URL + "/a", "read": secret})
	if got["key"] != "s3cr3t" {
		t.Errorf("settings: %v", got)
	}
	if got["fetch"] != "200 through <nil>" {
		t.Errorf("fetch through the broker: %q", got["fetch"])
	}
	if got["read"] == "<nil>" {
		t.Error("the module read the server's file")
	}
	if got["socket"] == "<nil>" {
		t.Error("the module opened a socket by itself")
	}
	if got["write"] != "<nil>" {
		t.Errorf("writing in its data: %s", got["write"])
	}
	if _, err := os.Stat(filepath.Join(m.dataDir, "note")); err != nil {
		t.Errorf("its data folder: %v", err)
	}
}

func TestKilledModuleComesBackWithItsSettings(t *testing.T) {
	m, _ := running(t, "testmod", Options{})
	got := report(t, m, map[string]any{"key": "before"})
	pid, _ := strconv.Atoi(got["pid"])
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a new process with its settings", func() bool {
		next := report(t, m, map[string]any{"key": "before"})
		n, _ := strconv.Atoi(next["pid"])
		return n != pid && next["key"] == "before"
	})
}

func TestDisablingEndsTheProgram(t *testing.T) {
	m, _ := running(t, "testmod", Options{})
	got := report(t, m, map[string]any{})
	pid, _ := strconv.Atoi(got["pid"])
	if !alive(pid) {
		t.Fatal("not running")
	}
	m.Configure(context.Background(), false, map[string]any{})
	waitUntil(t, "the process to end", func() bool { return !alive(pid) })
	if err := m.Check(context.Background()); err == nil {
		t.Error("a stopped module checks fine")
	}
}

func TestPurgeRemovesTheDataAndOnlyThem(t *testing.T) {
	m, root := running(t, "testmod", Options{})
	report(t, m, map[string]any{})
	note := filepath.Join(m.dataDir, "note")
	if _, err := os.Stat(note); err != nil {
		t.Fatal(err)
	}
	if err := m.Purge(context.Background()); err == nil {
		t.Error("purged while enabled")
	}
	m.Configure(context.Background(), false, map[string]any{})
	if err := m.Purge(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(note); !os.IsNotExist(err) {
		t.Errorf("data kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "bin", "testmod")); err != nil {
		t.Errorf("program touched: %v", err)
	}
}

func TestCrashingProgramIsGivenUpAndSaysSo(t *testing.T) {
	m, _ := running(t, "crash", Options{})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m.Configure(ctx, true, map[string]any{})
	err := m.Check(ctx)
	if err == nil || !strings.Contains(err.Error(), "s'arrête sans cesse") {
		t.Errorf("got %v", err)
	}
}

func TestProgramPosingAsAnotherModuleIsRefused(t *testing.T) {
	changed := make(chan string, 8)
	m, _ := running(t, "wrongid", Options{Changed: func(id string) { changed <- id }})
	m.Configure(context.Background(), true, map[string]any{})
	waitUntil(t, "the refusal", func() bool { return m.Unavailable() != "" })
	select {
	case id := <-changed:
		if id != "test.good" {
			t.Errorf("changed: %s", id)
		}
	case <-time.After(5 * time.Second):
		t.Error("the catalogue was not told")
	}
}

func TestOtherProtocolIsRefused(t *testing.T) {
	m, _ := running(t, "oldproto", Options{})
	m.Configure(context.Background(), true, map[string]any{})
	waitUntil(t, "the refusal", func() bool { return m.Unavailable() != "" })
}

func TestNoticesSayWhatIsMissing(t *testing.T) {
	m, _ := running(t, "testmod", Options{Development: true})
	codes := map[string]string{}
	for _, n := range m.Notices() {
		codes[n.Code] = n.Detail
	}
	if _, ok := codes["development"]; !ok {
		t.Error("development not said")
	}
	reason, ok := codes["no_confinement"]
	if sandbox.Current().Files == ok {
		t.Errorf("no_confinement %v with Landlock %v", ok, sandbox.Current().Files)
	}
	if ok && reason == "" {
		t.Error("no reason given")
	}
}
