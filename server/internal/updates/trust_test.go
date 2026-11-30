package updates

import (
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"testing"

	"protoflix/server/internal/modules/repo"
)

func signedList(t *testing.T, root ed25519.PrivateKey, version uint64, keys, revoked []ed25519.PublicKey) []byte {
	t.Helper()
	l := repo.ServerKeys{Version: version}
	for _, k := range keys {
		l.Keys = append(l.Keys, repo.FormatKey(k))
	}
	for _, k := range revoked {
		l.Revoked = append(l.Revoked, repo.FormatKey(k))
	}
	b, err := repo.SignServerKeys(l, root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTrustFollowsTheRootList(t *testing.T) {
	rootPub, rootPriv := keys(t)
	built, builtPriv := keys(t)
	rel, relPriv := keys(t)
	raw := []byte(`{"version":"1.2.0","released_at":"2026-11-28T00:00:00Z","artifacts":{}}`)
	tr := Trust{Keys: []ed25519.PublicKey{built}, Root: rootPub, State: filepath.Join(t.TempDir(), "seen")}

	// A release key named by the root: accepted, beside the built-in one.
	k, err := tr.Resolve(signedList(t, rootPriv, 2, []ed25519.PublicKey{rel}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(raw, Sign(raw, relPriv), k); err != nil {
		t.Fatalf("named key: %v", err)
	}
	if _, err := Verify(raw, Sign(raw, builtPriv), k); err != nil {
		t.Fatalf("built-in key: %v", err)
	}
	// An older list is refused once a newer one was seen.
	if _, err := tr.Resolve(signedList(t, rootPriv, 1, []ed25519.PublicKey{rel}, nil)); !errors.Is(err, repo.ErrRollback) {
		t.Fatalf("older list: %v", err)
	}
	// A list not signed by the root.
	_, other := keys(t)
	if _, err := tr.Resolve(signedList(t, other, 3, []ed25519.PublicKey{rel}, nil)); !errors.Is(err, repo.ErrSignature) {
		t.Fatalf("foreign list: %v", err)
	}
	// Revoked: even the built-in key no longer signs.
	k, err = tr.Resolve(signedList(t, rootPriv, 3, []ed25519.PublicKey{rel}, []ed25519.PublicKey{built}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(raw, Sign(raw, builtPriv), k); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("revoked built-in key: %v", err)
	}
	// Once a list was seen, leaving it out is refused.
	if _, err := tr.Resolve(nil); err == nil {
		t.Fatal("list left out")
	}
	// Never seen one: the built-in keys alone.
	k, _ = Trust{Keys: []ed25519.PublicKey{built}, Root: rootPub}.Resolve(nil)
	if _, err := Verify(raw, Sign(raw, relPriv), k); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("without the list: %v", err)
	}
	if !(Trust{Root: rootPub}).Usable() || (Trust{}).Usable() {
		t.Fatal("usable")
	}
}

func TestKeysURL(t *testing.T) {
	if got := keysURL("https://u.example/stable/latest.json"); got != "https://u.example/stable/keys.json" {
		t.Fatal(got)
	}
}
