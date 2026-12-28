//go:build windows && amd64

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/appbox"
	"protoflix/server/internal/platform/mediaexec"
)

// Supported says this build can confine at all.
const Supported = true

// Current says whether Windows gives this account containers, and, once modules
// have been tried (probe_windows.go), whether the trial held.
func Current() Confinement {
	if why := probeFailure(); why != "" {
		return Confinement{Reason: why}
	}
	if err := engineContainer(); err != nil {
		return Confinement{Reason: err.Error()}
	}
	return Confinement{Files: true}
}

var engineContainer = sync.OnceValue(func() error { return appbox.Register(mediaexec.EngineContainer) })

// enter starts the engine in its container, waits for it and leaves with its
// code. Modules do not come this way: the server holds their container itself
// (supervisor_windows.go).
func enter(p Policy, argv []string) error {
	if !p.Engine {
		return errors.New("on Windows only the server starts a module")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	if !within(argv[0], p.ExecDir) {
		return fmt.Errorf("%s is not in %s", argv[0], p.ExecDir)
	}
	key := appbox.FolderKey(p.DataDir)
	if err := appbox.GrantKey(p.DataDir, key, true); err != nil {
		return err
	}
	s := appbox.Spec{Name: mediaexec.EngineContainer, Program: argv[0], Args: argv[1:], Dir: p.DataDir, Env: engineEnv(os.Environ(), p.DataDir),
		Key: key, Network: p.Network, MemoryMiB: p.MemoryMiB, CPUs: p.CPUs,
		Stdin: std(windows.STD_INPUT_HANDLE), Stdout: std(windows.STD_OUTPUT_HANDLE), Stderr: std(windows.STD_ERROR_HANDLE)}
	for _, h := range p.Handles {
		s.Files = append(s.Files, windows.Handle(h))
	}
	child, err := appbox.Start(s)
	if err != nil {
		return err
	}
	// The film and the pipes are the engine's: held here too, they would outlive
	// what the engine closes.
	for _, h := range append([]windows.Handle{s.Stdin, s.Stdout}, s.Files...) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
	code, err := child.Wait(0)
	if err != nil {
		return err
	}
	os.Exit(code)
	return nil
}

func std(which uint32) windows.Handle {
	h, err := windows.GetStdHandle(which)
	if err != nil || h == windows.InvalidHandle {
		return 0
	}
	return h
}

// engineEnv is what the server gave the engine, with its own folder for home and
// for temporary files, which Windows places under LOCALAPPDATA: those of the
// account are closed to it.
func engineEnv(given []string, dir string) []string {
	var out []string
	for _, kv := range given {
		switch name, _, _ := strings.Cut(strings.ToUpper(kv), "="); name {
		case "TEMP", "TMP", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA":
		default:
			out = append(out, kv)
		}
	}
	dir = filepath.Clean(dir)
	return append(out, "HOME="+dir, "USERPROFILE="+dir, "LOCALAPPDATA="+dir, "APPDATA="+dir)
}
