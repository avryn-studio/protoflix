//go:build windows

package updates_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/winapp"
	"protoflix/server/internal/updates"
)

// Two real setup programs (deploy/package/build-windows.sh), read as archives and
// never run, and the real server inside, in a temporary folder: everything of an
// installation and an update but the service manager and the rights. Asked for by
// hand:
//
//	PF_SETUP_OLD=1.5.0=C:\…\setup.exe PF_SETUP_NEW=1.5.1=C:\…\setup.exe go test -v -run RealSetup ./internal/updates
func TestRealSetupPrograms(t *testing.T) {
	oldVersion, oldFile, ok1 := strings.Cut(os.Getenv("PF_SETUP_OLD"), "=")
	newVersion, newFile, ok2 := strings.Cut(os.Getenv("PF_SETUP_NEW"), "=")
	if !ok1 || !ok2 {
		t.Skip("PF_SETUP_OLD and PF_SETUP_NEW are not set")
	}
	base := t.TempDir()
	l := winapp.Layout{Programs: filepath.Join(base, "Programmes é", "ProtoFlix"), Data: filepath.Join(base, "Données", "ProtoFlix")}
	for _, d := range []string{l.Programs, l.DataDir(), l.UpdateDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	free.Close()
	get := func(path string) string {
		c := http.Client{Timeout: 2 * time.Second}
		r, err := c.Get("http://" + addr + path)
		if err != nil {
			return err.Error()
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		return r.Status + " " + string(b)
	}

	// A process in the place of the service.
	logFile := filepath.Join(base, "server.log")
	service := oldVersion
	var running *exec.Cmd
	var ended chan error
	start := func(context.Context) error {
		if running != nil {
			return nil
		}
		c := exec.Command(filepath.Join(l.App(service), winapp.Binary), "serve")
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(kv), "PROTOFLIX_") {
				c.Env = append(c.Env, kv)
			}
		}
		c.Env = append(c.Env, "PROTOFLIX_HTTP_ADDR="+addr, "PROTOFLIX_DATA_DIR="+l.DataDir(),
			"PROTOFLIX_WEB_DIR="+filepath.Join(l.App(service), "web"), "PROTOFLIX_CHECK_UPDATES=0", "PROTOFLIX_DISCOVERY=off")
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
		out, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		c.Stdout, c.Stderr = out, out
		if err := c.Start(); err != nil {
			return err
		}
		running, ended = c, make(chan error, 1)
		go func(end chan error) { end <- c.Wait() }(ended)
		return nil
	}
	stop := func(context.Context) error {
		if running == nil {
			return nil
		}
		c := running
		running = nil
		if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(c.Process.Pid)); err != nil {
			_ = c.Process.Kill()
			return err
		}
		select {
		case err := <-ended:
			return err
		case <-time.After(30 * time.Second):
			_ = c.Process.Kill()
			return errors.New("does not stop")
		}
	}
	t.Cleanup(func() {
		_ = stop(context.Background())
		if t.Failed() {
			b, _ := os.ReadFile(logFile)
			t.Logf("%s", b)
		}
	})

	broken := false
	a := updates.NewWindowsApplier(l, l.DataDir(), oldVersion, nil, addr)
	a.Start, a.Stop = start, stop
	a.Switch = func(v string) error { service = v; return nil }
	a.Installed = func(context.Context) (string, error) { return service, updates.RunsAs(l.App(service), service) }
	a.Healthy = func(ctx context.Context, want string) error {
		if err := start(ctx); err != nil {
			return err
		}
		for range 120 {
			if strings.Contains(get("/api/v1/server/info"), `"`+want+`"`) {
				if broken && want == newVersion {
					return errors.New("said broken, once it migrated")
				}
				return nil
			}
			time.Sleep(500 * time.Millisecond)
		}
		return errors.New("does not answer in " + want)
	}

	ctx := context.Background()
	began := time.Now()
	if err := a.Place(oldFile, oldVersion); err != nil {
		t.Fatal(err)
	}
	t.Logf("placed in %v", time.Since(began).Round(time.Millisecond))
	if err := a.Healthy(ctx, oldVersion); err != nil {
		t.Fatal(err)
	}
	if page := get("/"); !strings.HasPrefix(page, "200") || !strings.Contains(page, "<html") {
		t.Errorf("web page: %.200s", page)
	}

	broken = true
	if back, err := a.InstallFile(ctx, newFile, newVersion); !back || err == nil || service != oldVersion {
		t.Fatalf("a version that does not answer: back %v, service %s, %v", back, service, err)
	}
	if s := get("/api/v1/server/info"); !strings.Contains(s, `"`+oldVersion+`"`) {
		t.Fatalf("after going back: %s", s)
	}

	broken = false
	began = time.Now()
	if back, err := a.InstallFile(ctx, newFile, newVersion); back || err != nil || service != newVersion {
		t.Fatalf("back %v, service %s, %v", back, service, err)
	}
	t.Logf("updated in %v", time.Since(began).Round(time.Millisecond))
	winapp.Prune(l, l.App(newVersion))
	if _, err := os.Stat(l.App(oldVersion)); err == nil {
		t.Error("the former version stays")
	}
	b, _ := os.ReadFile(logFile)
	for line := range strings.Lines(string(b)) {
		if strings.Contains(line, `"level":"WARN"`) || strings.Contains(line, `"level":"ERROR"`) {
			if !strings.Contains(line, "setup_code") && !strings.Contains(line, "release left out") {
				t.Logf("%.300s", line)
			}
		}
	}
}
