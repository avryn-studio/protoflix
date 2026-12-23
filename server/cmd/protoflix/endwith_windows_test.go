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
	"strconv"
	"strings"
	"testing"
	"time"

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
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	switch filepath.Base(exe) {
	case fakeServer:
		main()
	case fakeEngine:
		if _, err := os.Stat(filepath.Join(dir, holdEngines)); err == nil && slices.Contains(os.Args, "-i") {
			// Known by its number, in a file beside it.
			_ = os.WriteFile(filepath.Join(dir, strconv.Itoa(os.Getpid())+".pid"), nil, 0o600)
			time.Sleep(time.Minute) // an end all the same, if the test fails
		}
		fmt.Println("ffmpeg version 9.0.2")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A server killed at once leaves no engine behind: they would run to the end of
// the film, their files held open. Started again in the same folders, as its
// supervisor or an update does, it answers.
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
	running := engineHandles(t, engines)
	if err := srv.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = srv.Wait()
	for pid, h := range running {
		if ev, err := windows.WaitForSingleObject(h, 3000); ev != windows.WAIT_OBJECT_0 {
			t.Errorf("engine %d still runs 3 s after the server was killed (%v)", pid, err)
		}
	}
	if t.Failed() {
		return
	}

	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	_, addr := startThrowaway(t, dir, server, engines)
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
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
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd, addr
}

// engineHandles waits for the engines the server starts, and takes hold of them.
func engineHandles(t *testing.T, engines string) map[int]windows.Handle {
	t.Helper()
	held := map[int]windows.Handle{}
	for deadline := time.Now().Add(20 * time.Second); len(held) == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the server started no engine: nothing to see")
		}
		files, _ := filepath.Glob(filepath.Join(engines, "*.pid"))
		for _, f := range files {
			pid, _ := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".pid"))
			_ = os.Remove(f)
			h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
			if err != nil {
				continue // ended already
			}
			held[pid] = h
			t.Cleanup(func() { _ = windows.TerminateProcess(h, 1); _ = windows.CloseHandle(h) })
		}
	}
	return held
}
