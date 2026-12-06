package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/modules/repo"
)

// A list of release keys alone reaches the root service: a key it revokes is refused there at once,
// even when the server's account, taken over, hands it the older list with the stolen key (audit V1, 8.1).
func TestTheRootServiceLearnsARevocationWithoutAnUpdate(t *testing.T) {
	rootPub, rootPriv := keys(t)
	stolen, stolenPriv := keys(t)
	fresh, _ := keys(t)
	body := []byte("un paquet")
	raw, _ := json.Marshal(Manifest{Version: "9.0.0", Expires: testExpiry, Artifacts: map[string]Artifact{}})
	f := newFixture(t, LayoutDeb, raw, Sign(raw, stolenPriv), body)
	f.a.Root = rootPub
	f.a.State = filepath.Join(t.TempDir(), "keys-version")
	reqPath := filepath.Join(f.data, FolderName, requestFile)

	// The newer list, alone, as the server passes it on: nothing installed, the floor moves.
	keysOnly, _ := json.Marshal(Request{Keys: signedList(t, rootPriv, 2, []ed25519.PublicKey{fresh}, []ed25519.PublicKey{stolen})})
	if err := os.WriteFile(reqPath, keysOnly, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.ran) != 0 {
		t.Fatalf("a list alone ran %v", f.ran)
	}
	// Then the older list, which still names the stolen key, with a release it signed: refused.
	old, _ := json.Marshal(Request{Manifest: raw, Signature: Sign(raw, stolenPriv), Keys: signedList(t, rootPriv, 1, []ed25519.PublicKey{stolen}, nil)})
	if err := os.WriteFile(reqPath, old, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := f.a.Main(context.Background()); !errors.Is(err, repo.ErrRollback) {
		t.Fatalf("the older list was taken: %v", err)
	}
	if got := read(t, f.a.Binary); got != "ancien binaire" {
		t.Fatalf("binary: %q", got)
	}
}
