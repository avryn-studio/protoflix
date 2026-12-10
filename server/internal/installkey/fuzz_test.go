package installkey

import (
	"crypto/ed25519"
	"testing"
	"time"
)

// FuzzSuccession: the header of the acts of succession, as another server,
// a client or the relay receives it, any text. Never a panic, and a chain
// that leads to another key than its acts' never follows.
func FuzzSuccession(f *testing.F) {
	a := ed25519.NewKeyFromSeed(make([]byte, 32))
	b := ed25519.NewKeyFromSeed(append(make([]byte, 31), 1))
	f.Add(Header([]Act{NewAct(a, b.Public().(ed25519.PublicKey), time.Unix(1797000000, 0))}))
	f.Add("W10")
	f.Add("")
	pinned := a.Public().(ed25519.PublicKey)
	f.Fuzz(func(t *testing.T, v string) {
		acts := ParseHeader(v)
		for _, x := range acts {
			_ = x.Valid()
		}
		served := ed25519.NewKeyFromSeed(append(make([]byte, 31), 9)).Public().(ed25519.PublicKey)
		if Follow(pinned, served, acts) {
			t.Fatal("followed to a key no act of the old one named")
		}
	})
}
