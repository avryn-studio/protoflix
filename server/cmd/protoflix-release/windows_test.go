package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/updates"
)

func TestWindowsSetupIsWholeAndAnnounced(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "app")
	put := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("MZ "+filepath.Base(p)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stub := filepath.Join(dir, "stub.exe")
	put(stub)
	for _, f := range []string{"protoflix.exe", "protoflix-engine.exe", "uninstall.exe", "protoflix-tray.exe", "protoflix.ico", "web/index.html", "ffmpeg/bin/ffmpeg.exe"} {
		put(filepath.Join(app, filepath.FromSlash(f)))
	}
	const name = "protoflix-1.5.0-windows-amd64-setup.exe"
	args := []string{"windows-setup", "-stub", stub, "-dir", app, "-o", filepath.Join(dir, name)}
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "ffprobe.exe") {
		t.Fatalf("without ffprobe: %v", err)
	}
	put(filepath.Join(app, "ffmpeg", "bin", "ffprobe.exe"))
	if err := run(args, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(z.File); n != 8 {
		t.Errorf("%d files", n)
	}
	z.Close()

	key, priv := releaseKey(t, dir)
	out := filepath.Join(dir, "latest.json")
	if err := run([]string{"manifest", "-key", key, "-version", "1.5.0", "-base-url", "https://x.test/1.5.0", "-dist", dir, "-o", out}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	sig, _ := os.ReadFile(out + ".sig")
	m, err := updates.Verify(raw, sig, []ed25519.PublicKey{priv.Public().(ed25519.PublicKey)})
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := m.Artifacts["win-amd64"]; !ok || a.URL != "https://x.test/1.5.0/"+name || len(m.Artifacts) != 1 {
		t.Errorf("%+v", m.Artifacts)
	}
}
