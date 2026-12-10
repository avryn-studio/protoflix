package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/updates"
)

func releaseKey(t *testing.T, dir string) (string, ed25519.PrivateKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "versions.key")
	if err := os.WriteFile(p, []byte(base64.StdEncoding.EncodeToString(priv.Seed())), 0o600); err != nil {
		t.Fatal(err)
	}
	return p, priv
}

// An APK that is not signed by the app's own certificate is never put on the channel.
func TestAppManifestRefusesAnotherSigner(t *testing.T) {
	dir := t.TempDir()
	key, _ := releaseKey(t, dir)
	meta := filepath.Join(dir, "output-metadata.json")
	if err := os.WriteFile(meta, []byte(`{"applicationId":"dev.protoflix.tv","elements":[{"versionCode":19,"versionName":"0.2.17"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	apk, _ := filepath.Abs(filepath.Join("..", "..", "internal", "updates", "testdata", "app-a.apk"))
	err := run([]string{"app-manifest", "-key", key, "-platform", "android-tv", "-apk", apk, "-metadata", meta,
		"-min-server", "1.1.0", "-base-url", "https://x/stable/apps/android-tv/19", "-o", filepath.Join(dir, "android-tv.json")}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not by the certificate") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "android-tv.json")); !os.IsNotExist(err) {
		t.Fatal("a manifest was written")
	}
	// Another app's build is refused before.
	if err := os.WriteFile(meta, []byte(`{"applicationId":"dev.protoflix.mobile","elements":[{"versionCode":19,"versionName":"0.2.17"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	err = run([]string{"app-manifest", "-key", key, "-platform", "android-tv", "-apk", apk, "-metadata", meta,
		"-min-server", "1.1.0", "-base-url", "https://x"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not of dev.protoflix.tv") {
		t.Fatalf("err = %v", err)
	}
}

func TestRenewApp(t *testing.T) {
	dir := t.TempDir()
	keyFile, priv := releaseKey(t, dir)
	m := updates.AppManifest{Platform: "android-tv", Package: "dev.protoflix.tv", VersionCode: 19, VersionName: "0.2.17", MinServer: "1.1.0",
		Expires: time.Now().Add(time.Hour), Signer: strings.Repeat("ab", 32),
		APK: updates.Artifact{URL: "https://x/a.apk", SHA256: strings.Repeat("cd", 32), Size: 10}}
	raw, _ := json.Marshal(m)
	p := filepath.Join(dir, "android-tv.json")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+".sig", updates.SignApp(raw, priv), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"renew", "-key", keyFile, "-app", "android-tv", "-i", p}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(p)
	sig, _ := os.ReadFile(p + ".sig")
	got, err := updates.VerifyApp(raw, sig, []ed25519.PublicKey{priv.Public().(ed25519.PublicKey)}, "android-tv")
	if err != nil || got.VersionCode != 19 || got.Expires.Before(time.Now().Add(updates.ManifestLife-time.Hour)) {
		t.Fatalf("%+v %v", got, err)
	}
	// The server's renew does not take an app's manifest.
	if err := run([]string{"renew", "-key", keyFile, "-i", p}, &bytes.Buffer{}); err == nil {
		t.Fatal("renewed as a server manifest")
	}
}
