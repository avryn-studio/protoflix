package main

import (
	"context"
	"errors"
	"fmt"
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
	"golang.org/x/sys/windows/svc"
)

func TestServiceSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "protoflix.env")
	text := "\ufeffPROTOFLIX_HTTP_ADDR=0.0.0.0:8097\r\n# note\r\nPROTOFLIX_DATA_DIR=C:\\ProgramData\\ProtoFlix\\data\r\nPROTOFLIX_DNS=1.1.1.1\r\n"
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"PROTOFLIX_DNS": "9.9.9.9"}
	get := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	set := func(k, v string) error { env[k] = v; return nil }
	exe := func() (string, error) { return `C:\Program Files\ProtoFlix\app-1.5.0\protoflix.exe`, nil }
	if err := serviceSettings(get, set, file, exe); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"PROTOFLIX_HTTP_ADDR": "0.0.0.0:8097", "PROTOFLIX_DATA_DIR": `C:\ProgramData\ProtoFlix\data`,
		"PROTOFLIX_DNS": "9.9.9.9", "PROTOFLIX_WEB_DIR": `C:\Program Files\ProtoFlix\app-1.5.0\web`, "PROTOFLIX_SELF_UPDATE": "1"} {
		if env[k] != want {
			t.Errorf("%s=%q, want %q", k, env[k], want)
		}
	}
	// Without its settings, the server would make a new library in System32.
	if err := serviceSettings(get, set, file+".absent", exe); err == nil {
		t.Error("started without its settings")
	}
}

// Every account may read the event log: the code that makes the first administrator is not for it.
func TestEventLogHoldsNoSetupCode(t *testing.T) {
	var e errorLines
	fmt.Fprint(&e, `{"level":"WARN","msg":"no account yet","setup_code":"ABCD-EFGH"}`+"\n"+`{"level":"ERR`)
	fmt.Fprint(&e, `OR","msg":"port in use"}`+"\n"+`time=x level=INFO msg=ok`+"\n"+`time=x level=ERROR msg="disk full" setup_code=ABCD`+"\n")
	if got := e.String(); got != `{"level":"ERROR","msg":"port in use"}` {
		t.Errorf("%q", got)
	}
	e = errorLines{}
	fmt.Fprint(&e, "invalid configuration:\nPROTOFLIX_HTTP_ADDR: bad\n")
	if got := e.String(); !strings.Contains(got, "PROTOFLIX_HTTP_ADDR: bad") {
		t.Errorf("%q", got)
	}
}

// The service manager's side, without it.
func TestHandler(t *testing.T) {
	run := func(work func(ctx context.Context, say *events) int, ask ...svc.Cmd) ([]svc.State, bool, uint32) {
		r, s := make(chan svc.ChangeRequest), make(chan svc.Status)
		type end struct {
			specific bool
			code     uint32
		}
		done := make(chan end, 1)
		go func() {
			sp, code := (&handler{work: work, say: &events{}}).Execute(nil, r, s)
			done <- end{sp, code}
		}()
		var states []svc.State
		for {
			select {
			case st := <-s:
				if len(states) == 0 || states[len(states)-1] != st.State {
					states = append(states, st.State)
				}
				if st.State == svc.Running && len(ask) > 0 {
					r <- svc.ChangeRequest{Cmd: ask[0]}
					ask = ask[1:]
				}
			case e := <-done:
				return states, e.specific, e.code
			case <-time.After(20 * time.Second):
				t.Fatal("does not end")
			}
		}
	}
	slow := func(ctx context.Context, _ *events) int {
		<-ctx.Done()
		time.Sleep(1500 * time.Millisecond) // past one checkpoint
		return exitError                    // what ends badly because it was stopped is not a failure
	}
	for _, c := range []svc.Cmd{svc.Stop, svc.Shutdown, svc.PreShutdown} {
		if states, _, code := run(slow, c); code != 0 || len(states) != 2 || states[1] != svc.StopPending {
			t.Errorf("%v: %v, %d", c, states, code)
		}
	}
	// Nobody asked: Windows must see a failure, to start it again.
	if _, specific, code := run(func(context.Context, *events) int { return exitError }); !specific || code != exitError {
		t.Errorf("a failure: %v %d", specific, code)
	}
}

const serveAsChild = "PF_TEST_SERVE"

// TestServeAsChild is the server TestServeStopsOnCtrlBreak starts.
func TestServeAsChild(t *testing.T) {
	if os.Getenv(serveAsChild) != "1" {
		t.Skip("the child of another test")
	}
	os.Exit(run([]string{"serve"}, os.Stdout, os.Stderr))
}

// A real server, stopped by hand: it closes its database and says all went well.
func TestServeStopsOnCtrlBreak(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	data := filepath.Join(t.TempDir(), "données")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(exe, "-test.run=^TestServeAsChild$")
	out, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	c.Stdout, c.Stderr = out, out
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "PROTOFLIX_") {
			c.Env = append(c.Env, kv)
		}
	}
	c.Env = append(c.Env, serveAsChild+"=1", "PROTOFLIX_HTTP_ADDR="+addr, "PROTOFLIX_DATA_DIR="+data, "PROTOFLIX_CHECK_UPDATES=0", "PROTOFLIX_DISCOVERY=off")
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()
	defer c.Process.Kill()
	said := func() string { b, _ := os.ReadFile(out.Name()); return string(b) }
	client := http.Client{Timeout: time.Second}
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if r, err := client.Get("http://" + addr + "/livez"); err == nil {
			_, _ = io.Copy(io.Discard, r.Body)
			r.Body.Close()
			if r.StatusCode == http.StatusOK {
				break
			}
		}
		select {
		case err := <-ended:
			t.Fatalf("ended by itself: %v\n%s", err, said())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("does not answer\n%s", said())
		}
	}
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(c.Process.Pid)); err != nil {
		if errors.Is(err, windows.ERROR_INVALID_HANDLE) {
			t.Skip("no console here")
		}
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("%v\n%s", err, said())
		}
	case <-time.After(40 * time.Second):
		t.Fatalf("does not stop\n%s", said())
	}
	// Closed well: the journal of the database is gone.
	if _, err := os.Stat(filepath.Join(data, "protoflix.db-wal")); err == nil {
		t.Error("the database was not closed")
	}
}
