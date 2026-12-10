package updates

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// What the update site sends is read only once its signature holds, but whoever holds the
// release key, or a bug of the publisher, can still sign anything: the reading of a signed
// manifest, server or app, must refuse it cleanly, never panic, and never let through an
// artifact it could not fetch (audit majeur, fuzz targets).
func FuzzManifest(f *testing.F) {
	for _, s := range []string{
		`{"version":"1.2.3","artifacts":{}}`,
		`{"version":"1.1.1","released_at":"2026-12-10T00:00:00Z","expires":"2027-03-10T00:00:00Z","notes":"x",
		  "artifacts":{"linux-amd64.deb":{"url":"https://updates.example/p.deb","sha256":"` + hex64 + `","size":42}},
		  "images":{"amd64":{"ref":"updates.example/protoflix","digest":"sha256:` + hex64 + `"}}}`,
		`{"platform":"android-tv","package":"dev.protoflix.tv","version_code":7,"version_name":"1.1.1","min_server":"1.1.0",
		  "released_at":"2026-12-10T00:00:00Z","expires":"2027-03-10T00:00:00Z",
		  "apk":{"url":"https://updates.example/tv.apk","sha256":"` + hex64 + `","size":9000000},"signer_sha256":"` + hex64 + `"}`,
		`{"version":"1.0.0-rc.1+x","artifacts":{"a":{"url":"http","sha256":"","size":-1}}}`,
	} {
		f.Add([]byte(s))
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		f.Fatal(err)
	}
	keys := []ed25519.PublicKey{pub}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if m, err := Verify(raw, Sign(raw, priv), keys); err == nil {
			for name, a := range m.Artifacts {
				if len(a.SHA256) != 64 || a.Size <= 0 || a.Size > maxArtifact {
					t.Fatalf("artifact %q let through: %+v", name, a)
				}
			}
			if _, err := parseVersion(m.Version); err != nil {
				t.Fatalf("version %q let through", m.Version)
			}
		}
		if _, err := Verify(raw, raw, keys); err == nil {
			t.Fatal("a manifest passed with its own bytes as signature")
		}
		for _, platform := range []string{"android-tv", "android-mobile", ""} {
			if m, err := VerifyApp(raw, SignApp(raw, priv), keys, platform); err == nil {
				if m.Platform != platform || len(m.APK.SHA256) != 64 || m.APK.Size <= 0 || m.APK.Size > maxAPK || len(m.Signer) != 64 {
					t.Fatalf("app manifest let through for %q: %+v", platform, m)
				}
			}
		}
		// A server manifest's signature is no app manifest's, and back.
		if _, err := VerifyApp(raw, Sign(raw, priv), keys, "android-tv"); err == nil {
			t.Fatal("a server signature passed for an app")
		}
	})
}

const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// The APK the server hands to the TV and the phone is checked against its known signer
// (ADR 0063): its ZIP layout, signing block and certificates come from the update site, so
// reading them must refuse cleanly, never panic, and only ever name a certificate it verified.
func FuzzAPKSigners(f *testing.F) {
	for _, name := range []string{"app-a.apk", "app-a-v2.apk", "app-ec.apk", "app-unsigned.apk"} {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, apk []byte) {
		certs, err := signersOf(bytes.NewReader(apk), int64(len(apk)))
		if err != nil {
			return
		}
		if len(certs) == 0 {
			t.Fatal("no error and no signer")
		}
		for _, c := range certs {
			if _, err := hex.DecodeString(c); err != nil || len(c) != 64 {
				t.Fatalf("signer %q", c)
			}
		}
	})
}
