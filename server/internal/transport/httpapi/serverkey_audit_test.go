package httpapi

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"protoflix/server/internal/discovery"
)

// /server/info gives the installation key and signs the client's nonce with it: a phone or TV
// pins the key, then knows whether the server at a saved address is still the same one before
// it sends a password or a token there (audit V1, 6.6).
func TestServerInfoProvesTheKey(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	h := NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), ServerKey: priv})
	nonce := []byte("a fresh nonce of the phone")
	rec := do(h, "GET", "/api/v1/server/info?nonce="+base64.RawURLEncoding.EncodeToString(nonce), nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	var info serverInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(info.Key, "ed25519:"))
	if err != nil || !ed25519.PublicKey(key).Equal(pub) || info.Fingerprint != discovery.Fingerprint(pub) {
		t.Fatalf("key %q, fingerprint %q", info.Key, info.Fingerprint)
	}
	proof, err := base64.RawURLEncoding.DecodeString(info.Proof)
	if err != nil || !discovery.VerifyProof(pub, nonce, proof) {
		t.Fatalf("proof %q does not verify", info.Proof)
	}
	for _, bad := range []string{"short", "!!!", base64.RawURLEncoding.EncodeToString(make([]byte, 65))} {
		if rec := do(h, "GET", "/api/v1/server/info?nonce="+bad, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("nonce %q: %d", bad, rec.Code)
		}
	}
	// Without a nonce: the key, no proof.
	rec = do(h, "GET", "/api/v1/server/info", nil)
	if strings.Contains(rec.Body.String(), `"proof"`) || !strings.Contains(rec.Body.String(), info.Key) {
		t.Fatalf("without nonce: %s", rec.Body)
	}
}
