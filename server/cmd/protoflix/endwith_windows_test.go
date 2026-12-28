//go:build windows

package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The test program is copied under two names, which say what the copy does: a
// throwaway server, and an engine. By name and not by
// environment: engines get none of the server's.
const (
	fakeServer = "protoflix-essai.exe"
	fakeEngine = "ffmpeg.exe"
	// holdEngines, beside the engine: a job given to it does not end by itself.
	holdEngines = "hold"
)

func TestMain(m *testing.M) {
	// A server run from this program starts its engines through it (mediaexec):
	// taken for a run of the tests, each would start them all again.
	if len(os.Args) > 1 && os.Args[1] == "module-exec" {
		main()
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	switch filepath.Base(exe) {
	case fakeServer:
		main()
	case fakeEngine:
		if _, err := os.Stat(filepath.Join(dir, holdEngines)); err == nil && slices.Contains(os.Args, "-i") {
			time.Sleep(3 * time.Minute) // an end all the same, if the test fails
		}
		fmt.Println("ffmpeg version 9.0.2")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A server killed at once leaves no engine behind: they would run to the end of
// the film, their files held open. Started again in the same folders, as its
// supervisor or an update does, it answers.
//
// The engines are in their container, whose job must fit in the server's: Windows
// refuses some jobs inside others, and they would then run plainly.
func TestKilledServerLeavesNoEngine(t *testing.T) {
	dir := t.TempDir()
	server, engines := filepath.Join(dir, fakeServer), filepath.Join(dir, "engine")
	copySelf(t, server)
	copySelf(t, filepath.Join(engines, fakeEngine))
	hold := filepath.Join(engines, holdEngines)
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	srv, _ := startThrowaway(t, dir, server, engines)
	// Handles taken while they run: a number alone could be given to another program.
	engs := engineHandles(t, engines)
	if err := srv.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = srv.Wait()
	for pid, h := range engs {
		if ev, err := windows.WaitForSingleObject(h, 30000); ev != windows.WAIT_OBJECT_0 {
			t.Errorf("engine %d still runs 30 s after the server was killed (%v)", pid, err)
		}
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "server.log")); strings.Contains(string(log), "not confined") {
		t.Errorf("engines not confined under the server's job:\n%s", log)
	}
	if t.Failed() {
		return
	}

	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	_, addr := startThrowaway(t, dir, server, engines)
	// Seconds, but for a machine busy with all the other tests.
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if resp, err := http.Get("http://" + addr + "/livez"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			log, _ := os.ReadFile(filepath.Join(dir, "server.log"))
			t.Fatalf("started again, the server does not answer:\n%s", log)
		}
	}
}

func copySelf(t *testing.T, to string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(to), 0o700)
	}
	if err == nil {
		err = os.WriteFile(to, b, 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func startThrowaway(t *testing.T, dir, server, engines string) (*exec.Cmd, string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cmd := exec.Command(server, "serve")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "PROTOFLIX_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	engine := filepath.Join(engines, fakeEngine)
	cmd.Env = append(cmd.Env, "PROTOFLIX_HTTP_ADDR="+addr, "PROTOFLIX_DATA_DIR="+filepath.Join(dir, "data"),
		"PROTOFLIX_CACHE_DIR="+filepath.Join(dir, "cache"), "PROTOFLIX_TRANSCODE_DIR="+filepath.Join(dir, "transcode"),
		"PROTOFLIX_FFMPEG_PATH="+engine, "PROTOFLIX_FFPROBE_PATH="+engine, "PROTOFLIX_DISCOVERY=off")
	// A file, not a pipe: engines left behind would hold a pipe, and Wait with it.
	out, err := os.OpenFile(filepath.Join(dir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		// Its engines go just after it, and hold their folder until then.
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && len(running(t, engine)) > 0; {
			time.Sleep(50 * time.Millisecond)
		}
	})
	return cmd, addr
}

// engineHandles waits for the engines the server starts, and takes hold of
// them. By their program: confined, they can write nothing down beside it.
func engineHandles(t *testing.T, engines string) map[int]windows.Handle {
	t.Helper()
	program, err := filepath.EvalSymlinks(filepath.Join(engines, fakeEngine))
	if err != nil {
		t.Fatal(err)
	}
	held := map[int]windows.Handle{}
	for deadline := time.Now().Add(40 * time.Second); len(held) == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the server started no engine: nothing to see")
		}
		for _, pid := range running(t, program) {
			h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, pid)
			if err != nil {
				continue // ended already
			}
			// One that only says its version ends by itself.
			if ev, _ := windows.WaitForSingleObject(h, 3000); ev != uint32(windows.WAIT_TIMEOUT) {
				_ = windows.CloseHandle(h)
				continue
			}
			held[int(pid)] = h
			t.Cleanup(func() { _ = windows.TerminateProcess(h, 1); _ = windows.CloseHandle(h) })
		}
	}
	return held
}

// running lists the processes of a program.
func running(t *testing.T, program string) []uint32 {
	t.Helper()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snap)
	var out []uint32
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), filepath.Base(program)) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue
		}
		name := make([]uint16, windows.MAX_LONG_PATH)
		n := uint32(len(name))
		if windows.QueryFullProcessImageName(h, 0, &name[0], &n) == nil && strings.EqualFold(windows.UTF16ToString(name[:n]), program) {
			out = append(out, e.ProcessID)
		}
		_ = windows.CloseHandle(h)
	}
	return out
}
