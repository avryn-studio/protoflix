package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
)

func TestResetPasswordWritesACodeForTheServer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROTOFLIX_DATA_DIR", dir)
	t.Setenv("PROTOFLIX_HTTP_ADDR", "192.168.1.5:8097")
	// On the machine itself: the tests may run in a container, where only the public address is said.
	was := inContainer
	inContainer = func() bool { return false }
	t.Cleanup(func() { inContainer = was })
	var out, errb bytes.Buffer

	// No database there: the wrong folder, said so.
	if code := run([]string{"account", "reset-password", "admin@example.test"}, &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "PROTOFLIX_DATA_DIR") {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "protoflix.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	errb.Reset()
	if code := run([]string{"account", "reset-password", "admin@example.test"}, &out, &errb); code != exitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	m := regexp.MustCompile(`http://192\.168\.1\.5:8097/mot-de-passe#([0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4})`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("output:\n%s", out.String())
	}
	b, err := os.ReadFile(filepath.Join(dir, identity.LocalResetFile))
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	if json.Unmarshal(b, &f) != nil || f["email"] != "admin@example.test" || strings.Contains(string(b), m[1]) {
		t.Fatalf("file: %s", b)
	}
	if code := run([]string{"account", "reset-password"}, &out, &errb); code != exitUsage {
		t.Fatalf("no email: exit %d", code)
	}
}

func TestTheServiceSettingsFileFillsWhatTheShellLacks(t *testing.T) {
	file := filepath.Join(t.TempDir(), "protoflix.env")
	os.WriteFile(file, []byte("# comment\nPROTOFLIX_DATA_DIR=/var/lib/protoflix\nPROTOFLIX_HTTP_ADDR=\"0.0.0.0:8097\"\n"), 0o600)
	env := map[string]string{"PROTOFLIX_HTTP_ADDR": "127.0.0.1:1"}
	look := envWithFile(func(k string) (string, bool) { v, ok := env[k]; return v, ok }, file)
	if v, _ := look("PROTOFLIX_DATA_DIR"); v != "/var/lib/protoflix" {
		t.Fatalf("data dir %q", v)
	}
	if v, _ := look("PROTOFLIX_HTTP_ADDR"); v != "127.0.0.1:1" {
		t.Fatalf("the shell's setting must win: %q", v)
	}
	if _, ok := look("PROTOFLIX_NOPE"); ok {
		t.Fatal("unknown key found")
	}
}

// In a container, the command gives no address of its own: they are the container's, not the machine's
// (V2, seen under Docker on 2026-12-10). The public address, when set, stays.
func TestResetURLsInAContainer(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	if got := resetURLs(":8097", none, true); len(got) != 0 {
		t.Fatalf("container: %v", got)
	}
	public := func(k string) (string, bool) { return "https://films.example/", k == "PROTOFLIX_PUBLIC_URL" }
	if got := resetURLs(":8097", public, true); len(got) != 1 || got[0] != "https://films.example" {
		t.Fatalf("public: %v", got)
	}
	if got := resetURLs(":8097", none, false); len(got) == 0 || got[len(got)-1] != "http://localhost:8097" {
		t.Fatalf("machine: %v", got)
	}
}
