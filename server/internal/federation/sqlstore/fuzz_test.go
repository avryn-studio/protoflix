package sqlstore_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"testing"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/federation/sqlstore"
	"protoflix/server/internal/platform/id"
)

// FuzzImportPage: a page of catalogue as a linked server may send it, any
// bytes, read into this server's base. Refused or taken, never a panic, and
// the same page read again holds (audit-majeur, fuzzing of what a linked
// server sends). Bounds of importPages applied first, as in Sync.
func FuzzImportPage(f *testing.F) {
	ctx := context.Background()
	a, b := openDB(f, "a"), openDB(f, "b")
	lib := fillLibrary(f, a, 3, 1, 1, 2)
	gs := []federation.Grant{{Scope: federation.ScopeLibrary, Target: lib, Level: federation.LevelCopy}}
	cat, err := sqlstore.New(a).Export(ctx, []id.ID{lib}, gs, 99)
	if err != nil {
		f.Fatal(err)
	}
	cat.Version = federation.ProtocolVersion
	seed, _ := json.Marshal(cat)
	f.Add(seed)
	f.Add([]byte(`{"version":3,"libraries":[{"id":"x"}],"items":[{"kind":"episode"}],"page":0,"pages":1}`))
	f.Add([]byte(`{"items":[{},{}],"libraries":[{},{}]}`))

	bs := sqlstore.New(b)
	pub, _, _ := ed25519.GenerateKey(nil)
	l := federation.Link{ID: id.New(), AccountID: id.New(), PeerKey: pub, PeerLinkID: id.New(), PeerName: "A", State: federation.StateActive,
		MaxStreams: 2, Transcode: true, CreatedAt: time.Now()}
	if _, err := b.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, created_at, updated_at, password_changed_at)
VALUES (?, 'b@example.test', 'b@example.test', '$argon2id$x', 'admin', 'B', '#123456', 0, 0, 0)`, l.AccountID.Bytes()); err != nil {
		f.Fatal(err)
	}
	if err := bs.CreateLink(ctx, l); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		var c federation.Catalog
		if json.Unmarshal(body, &c) != nil || len(c.Items) > 500 || len(c.Libraries) > 200 {
			return
		}
		for range 2 {
			_ = bs.ImportPage(ctx, l, c, time.Now(), federation.NewImportState(), true)
		}
	})
}
