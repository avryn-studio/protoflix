package external

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/secretbox"
)

// A secret a module keeps is sealed by the server, bound to the module: another
// module cannot open it, and a server without the key seals nothing.
func TestSecretsAreSealedForTheirModule(t *testing.T) {
	box, _ := secretbox.New(bytes.Repeat([]byte{7}, 32))
	of := func(id string, sealer Sealer) *broker {
		d, err := ParseDefinition(strings.NewReader(strings.Replace(publicManifest, "x.covers", id, 1)))
		if err != nil {
			t.Fatal(err)
		}
		return &broker{m: New(d, t.TempDir(), Options{DataDir: t.TempDir(), Sealer: sealer}), greeted: true}
	}
	call := func(b *broker, method string, data []byte) ([]byte, error) {
		raw, _ := json.Marshal(protocol.Sealed{Data: data})
		out, err := b.handle(context.Background(), method, raw)
		if err != nil {
			return nil, err
		}
		return out.(protocol.Sealed).Data, nil
	}
	a, other := of("x.box", box), of("x.other", box)
	sealed, err := call(a, protocol.MethodSeal, []byte("app-token"))
	if err != nil || bytes.Contains(sealed, []byte("app-token")) {
		t.Fatalf("sealed %q %v", sealed, err)
	}
	if plain, err := call(a, protocol.MethodOpen, sealed); err != nil || string(plain) != "app-token" {
		t.Fatalf("opened %q %v", plain, err)
	}
	if _, err := call(other, protocol.MethodOpen, sealed); err == nil {
		t.Fatal("another module opened it")
	}
	if _, err := call(a, protocol.MethodSeal, bytes.Repeat([]byte{1}, protocol.MaxSealed+1)); err == nil {
		t.Fatal("too long a secret sealed")
	}
	if _, err := call(of("x.none", nil), protocol.MethodSeal, []byte("t")); err == nil {
		t.Fatal("sealed without a key")
	}
}
