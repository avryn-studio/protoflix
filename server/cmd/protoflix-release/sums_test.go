package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// SHA256SUMS lists the files as sha256sum does, and its signature checks with the release
// key's public half, with Go and with openssl where it is installed (audit V1, 8.1).
func TestSignedSums(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "release.key")
	var out bytes.Buffer
	if err := run([]string{"keygen", "-o", keyFile}, &out); err != nil {
		t.Fatal(err)
	}
	b := filepath.Join(dir, "protoflix_1.2.0_amd64.deb")
	a := filepath.Join(dir, "compose.yaml")
	_ = os.WriteFile(b, []byte("deb"), 0o644)
	_ = os.WriteFile(a, []byte("compose"), 0o644)
	sumsFile := filepath.Join(dir, "SHA256SUMS")
	if err := run([]string{"sums", "-key", keyFile, "-o", sumsFile, b, a}, &out); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(sumsFile)
	h1, h2 := sha256.Sum256([]byte("compose")), sha256.Sum256([]byte("deb"))
	want := hex.EncodeToString(h1[:]) + "  compose.yaml\n" + hex.EncodeToString(h2[:]) + "  protoflix_1.2.0_amd64.deb\n"
	if string(body) != want {
		t.Fatalf("SHA256SUMS:\n%s\nwant:\n%s", body, want)
	}
	sig, _ := os.ReadFile(sumsFile + ".sig")
	key, err := readKey(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(sig) != ed25519.SignatureSize || !ed25519.Verify(key.Public().(ed25519.PublicKey), body, sig) {
		t.Fatal("signature does not verify")
	}
	out.Reset()
	if err := run([]string{"pubkey", "-key", keyFile}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "BEGIN PUBLIC KEY") {
		t.Fatalf("pubkey: %s", out.String())
	}
	pemFile := filepath.Join(dir, "release-key.pem")
	_ = os.WriteFile(pemFile, out.Bytes(), 0o644)
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Log("no openssl here: the Go check stands")
		return
	}
	cmd := exec.Command("openssl", "pkeyutl", "-verify", "-pubin", "-inkey", pemFile, "-rawin", "-in", sumsFile, "-sigfile", sumsFile+".sig")
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("openssl: %v\n%s", err, msg)
	}
}
