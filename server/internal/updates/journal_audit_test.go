package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// interrupted leaves a fixture as a power cut would during the update to
// 1.1.0: copies made, journal written, the new binary and a migrated base in
// place, nothing finished. The applier then is the one of the next start: the
// new binary's.
func interrupted(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, LayoutDeb, nil, nil, nil)
	f.a.Keep = filepath.Join(t.TempDir(), "keep")
	f.a.Installed = func(context.Context) (string, error) {
		switch read(t, f.a.Binary) {
		case "nouveau binaire":
			return "1.1.0", nil
		case "ancien binaire":
			return "1.0.0", nil
		}
		return "", errors.New("not a server")
	}
	if err := f.a.saveCurrent(); err != nil {
		t.Fatal(err)
	}
	if err := f.a.writeJournal("1.1.0"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f.a.Binary, []byte("nouveau binaire"), 0o755)
	os.WriteFile(filepath.Join(f.data, "protoflix.db"), []byte("base migrée"), 0o600)
	f.a.Version = "1.1.0"
	return f
}

func pending(f *fixture) bool {
	_, ok, _ := f.a.readJournal()
	return ok
}

// Cut short with the new version whole and answering: it stays (audit V1, 8.1).
func TestAnInterruptedUpdateThatLandedStays(t *testing.T) {
	f := interrupted(t)
	if did, err := f.a.Recover(context.Background()); !did || err != nil {
		t.Fatal(did, err)
	}
	if read(t, f.a.Binary) != "nouveau binaire" || read(t, filepath.Join(f.data, "protoflix.db")) != "base migrée" || pending(f) {
		t.Fatal("the landed update was undone")
	}
	if !slices.Contains(f.ran, "dpkg --configure -a") {
		t.Errorf("dpkg not settled: %v", f.ran)
	}
	res, err := ReadResult(filepath.Join(f.data, FolderName))
	if err != nil || !res.OK || res.To != "1.1.0" {
		t.Fatalf("%+v %v", res, err)
	}
}

// Cut short with a new version that does not answer (or half there): the old
// one comes back, base included, and the result says so.
func TestAnInterruptedUpdateGoesBack(t *testing.T) {
	f := interrupted(t)
	f.healthy["1.1.0"] = false
	did, err := f.a.Recover(context.Background())
	if !did || err != nil {
		t.Fatal(did, err)
	}
	if read(t, f.a.Binary) != "ancien binaire" || read(t, filepath.Join(f.data, "protoflix.db")) != "ancienne base" || pending(f) {
		t.Fatal("not back to 1.0.0")
	}
	res, _ := ReadResult(filepath.Join(f.data, FolderName))
	if !res.RolledBack || !strings.Contains(res.Error, "interrupted") {
		t.Fatalf("%+v", res)
	}
	// Once only.
	f.ran = nil
	if did, _ := f.a.Recover(context.Background()); did || len(f.ran) != 0 {
		t.Fatal("recovered twice")
	}
}

// The copies lost with root's cache: the base in place is never removed.
func TestNoCopyNoBaseRemoved(t *testing.T) {
	f := interrupted(t)
	f.healthy["1.1.0"] = false
	os.RemoveAll(f.a.Work)
	if _, err := f.a.Recover(context.Background()); err == nil {
		t.Fatal("a rollback without copies said it worked")
	}
	if read(t, filepath.Join(f.data, "protoflix.db")) != "base migrée" {
		t.Fatal("the base went")
	}
}

// A .deb installed well is kept; the next rollback goes through it, so dpkg's
// records follow the files.
func TestARollbackGoesThroughTheKeptPackage(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	f := newFixture(t, LayoutDeb, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	f.a.Keep = filepath.Join(t.TempDir(), "keep")
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.a.keptDebOf("1.1.0") == "" || read(t, f.a.keptDebOf("1.1.0")) != "un paquet" || pending(f) {
		t.Fatal("the installed package was not kept")
	}
	// Now 1.1.0 is the version in place; 1.2.0 fails.
	f.a.Version = "1.1.0"
	body2 := []byte("un autre paquet")
	pub2, raw2, sig2 := signedRelease(t, "1.2.0", LayoutDeb, body2)
	f.a.Keys = []ed25519.PublicKey{pub2}
	dirs := filepath.Join(f.data, FolderName)
	r, _ := json.Marshal(Request{Manifest: raw2, Signature: sig2})
	os.WriteFile(filepath.Join(dirs, requestFile), r, 0o644)
	os.WriteFile(filepath.Join(dirs, downloadFile), body2, 0o644)
	f.ran = nil
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("1.2.0 does not answer, yet it went through")
	}
	back := ""
	for _, c := range f.ran {
		if strings.Contains(c, "--allow-downgrades") {
			back = c
		}
	}
	if !strings.HasSuffix(back, keptDeb) {
		t.Fatalf("the rollback did not reinstall the kept package: %v", f.ran)
	}
	if pending(f) {
		t.Error("journal left after a finished rollback")
	}
}
