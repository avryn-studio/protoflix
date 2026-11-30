package mediaexec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"protoflix/server/internal/platform/buildinfo"
)

func TestEngineLauncher(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands for the launcher")
	}
	dir := t.TempDir()
	self := filepath.Join(dir, "protoflix")
	small := filepath.Join(dir, EngineLauncher)
	same, _ := json.Marshal(buildinfo.Get())
	write := func(answer string, mode os.FileMode) {
		t.Helper()
		_ = os.Remove(small) // a mode is only given to a new file
		if err := os.WriteFile(small, []byte("#!/bin/sh\necho '"+answer+"'\n"), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(small, mode); err != nil { // past the umask
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(self, []byte("server"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := engineLauncher(self); got != self {
		t.Errorf("none beside it: %s", got)
	}
	write(string(same), 0o755)
	if got := engineLauncher(self); got != small {
		t.Errorf("of the same build: %s", got)
	}
	write(`{"version":"0.0.1","go_version":"go1.20"}`, 0o755)
	if got := engineLauncher(self); got != self {
		t.Errorf("of another build: %s", got)
	}
	write(string(same), 0o644)
	if got := engineLauncher(self); got != self {
		t.Errorf("not executable: %s", got)
	}
	write(string(same), 0o775)
	if got := engineLauncher(self); got != self {
		t.Errorf("writable by its group: %s", got)
	}
	write(string(same), 0o757)
	if got := engineLauncher(self); got != self {
		t.Errorf("writable by others: %s", got)
	}
}
