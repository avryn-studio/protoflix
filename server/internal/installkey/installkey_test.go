package installkey

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func key(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pub(k ed25519.PrivateKey) ed25519.PublicKey { return k.Public().(ed25519.PublicKey) }

// A chain is followed from the pinned key to the one shown, in order, each
// act signed by the key it leaves; anything else does not lead there.
func TestFollow(t *testing.T) {
	a, b, c, x := key(t), key(t), key(t), key(t)
	now := time.Unix(1797000000, 0)
	ab, bc := NewAct(a, pub(b), now), NewAct(b, pub(c), now.Add(time.Hour))
	if !Follow(pub(a), pub(b), []Act{ab}) || !Follow(pub(a), pub(c), []Act{ab, bc}) || !Follow(pub(b), pub(c), []Act{ab, bc}) {
		t.Fatal("a good chain refused")
	}
	if !Follow(pub(a), pub(a), nil) {
		t.Fatal("the same key")
	}
	if Follow(pub(a), pub(c), []Act{bc, ab}) {
		t.Fatal("acts out of order taken")
	}
	if Follow(pub(a), pub(c), []Act{ab}) || Follow(pub(x), pub(b), []Act{ab}) {
		t.Fatal("a chain that does not lead there")
	}
	forged := ab
	forged.To = pub(x)
	if Follow(pub(a), pub(x), []Act{forged}) {
		t.Fatal("an act changed after it was signed")
	}
	byOther := NewAct(x, pub(c), now)
	byOther.From = pub(a)
	if Follow(pub(a), pub(c), []Act{byOther}) {
		t.Fatal("an act signed by another key")
	}
	// Through JSON and the header, as it travels.
	h := Header([]Act{ab, bc})
	if !Follow(pub(a), pub(c), ParseHeader(h)) {
		t.Fatal("through the header")
	}
	var back []Act
	j, _ := json.Marshal([]Act{ab, bc})
	if json.Unmarshal(j, &back) != nil || !Follow(pub(a), pub(c), back) {
		t.Fatalf("through JSON: %s", j)
	}
	if ParseHeader("not base64!") != nil || ParseHeader("") != nil {
		t.Fatal("a bad header read")
	}
}

// A rotation: a new key in place, its act signed by the old one, the old
// seed kept; an interrupted one refuses the start and finishes with the same
// new key when run again.
func TestRotate(t *testing.T) {
	dir := t.TempDir()
	old := key(t)
	if err := os.WriteFile(filepath.Join(dir, File), old.Seed(), 0o600); err != nil {
		t.Fatal(err)
	}
	newSeed := bytes.Repeat([]byte{9}, ed25519.SeedSize)
	now := time.Unix(1797000000, 0)

	// Stopped before the new key took its name.
	if err := writeFile(filepath.Join(dir, pendingFile), newSeed, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckPending(dir); !errors.Is(err, ErrPending) {
		t.Fatalf("start with a rotation unfinished: %v", err)
	}
	rep, err := Rotate(dir, true, now, func() ([]byte, error) { t.Fatal("a second new key drawn"); return nil, nil })
	if err != nil || !rep.Finished {
		t.Fatalf("finish: %+v %v", rep, err)
	}
	if err := CheckPending(dir); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, File))
	if !bytes.Equal(got, newSeed) {
		t.Fatal("the new key is not in place")
	}
	if kept, _ := os.ReadFile(rep.Retired); !bytes.Equal(kept, old.Seed()) {
		t.Fatal("the old key is not kept")
	}
	acts, err := LoadHistory(dir)
	if err != nil || len(acts) != 1 || !Follow(pub(old), pub(ed25519.NewKeyFromSeed(newSeed)), acts) {
		t.Fatalf("history %+v %v", acts, err)
	}

	// A second one, not keeping the old key: the chain has two acts.
	third := bytes.Repeat([]byte{3}, ed25519.SeedSize)
	rep, err = Rotate(dir, false, now.Add(time.Hour), func() ([]byte, error) { return third, nil })
	if err != nil || rep.Retired != "" || rep.Finished {
		t.Fatalf("second: %+v %v", rep, err)
	}
	acts, _ = LoadHistory(dir)
	if len(acts) != 2 || !Follow(pub(old), pub(ed25519.NewKeyFromSeed(third)), acts) {
		t.Fatalf("history of two: %d", len(acts))
	}
}
