package sqlstore_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/federation/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

// The secrets of invitations and links kept clear before 00072 are sealed at
// the next start, and read back the same (review of links v2, B4): the
// invitation is still accepted with its secret, and with no other.
func TestLinkSecretsSealed(t *testing.T) {
	ctx := context.Background()
	db := openDB(t, "b")
	account := id.New()
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, created_at, updated_at, password_changed_at)
VALUES (?, 'b@example.test', 'b@example.test', '$argon2id$x', 'admin', 'B', '#123456', 0, 0, 0)`, account.Bytes()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	hash, seed := bytes.Repeat([]byte{7}, 32), bytes.Repeat([]byte{8}, 32)
	inv := federation.Invite{ID: id.New(), AccountID: account, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	pub, _, _ := ed25519.GenerateKey(nil)
	l := federation.Link{ID: id.New(), AccountID: account, PeerKey: pub, PeerLinkID: id.New(), PeerName: "A", State: federation.StateActive, MaxStreams: 2, CreatedAt: now, MeetSeed: seed}

	clear := sqlstore.New(db) // a server of before 00072
	if err := clear.CreateInvite(ctx, inv, hash); err != nil {
		t.Fatal(err)
	}
	if err := clear.CreateLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	box, _ := secretbox.New(bytes.Repeat([]byte{1}, 32))
	st := sqlstore.New(db).Sealed(box)
	if n, k, err := st.SealExisting(ctx); err != nil || n != 1 || k != 1 {
		t.Fatalf("sealed %d invitations, %d links: %v", n, k, err)
	}
	var clearHash, clearSeed []byte
	_ = db.Reader().QueryRowContext(ctx, `SELECT secret_sha256 FROM federation_invites`).Scan(&clearHash)
	_ = db.Reader().QueryRowContext(ctx, `SELECT meet_seed FROM federation_links`).Scan(&clearSeed)
	if bytes.Equal(clearHash, hash) || clearSeed != nil {
		t.Fatal("a secret left clear")
	}
	if got, err := st.Invite(ctx, inv.ID); err != nil || !bytes.Equal(got.SecretHash, hash) {
		t.Fatalf("invitation read back: %v", err)
	}
	if got, err := st.Link(ctx, l.ID); err != nil || !bytes.Equal(got.MeetSeed, seed) {
		t.Fatalf("seed read back: %v", err)
	}
	other := federation.Link{ID: id.New(), PeerKey: pub, PeerLinkID: id.New(), PeerName: "C", State: federation.StateActive, MaxStreams: 2, CreatedAt: now}
	if _, err := st.UseInvite(ctx, inv.ID, bytes.Repeat([]byte{9}, 32), other, now); err != federation.ErrInviteUsed {
		t.Fatalf("another secret: %v", err)
	}
	other.PeerKey, _, _ = ed25519.GenerateKey(nil)
	if _, err := st.UseInvite(ctx, inv.ID, hash, other, now); err != nil {
		t.Fatalf("its secret: %v", err)
	}
	// Without the key (lost), nothing opens: the invitation is refused.
	if got, _ := sqlstore.New(db).Invite(ctx, inv.ID); got.SecretHash != nil {
		t.Fatal("opened without the key")
	}
}
