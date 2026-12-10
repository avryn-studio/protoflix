package sqlstore_test

import (
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/federation/sqlstore"
	"protoflix/server/internal/platform/id"
)

// The tag of the last whole reading of a link is kept in the base (audit V1 13.1): a
// restart reads it back and asks the other server only for what changed. A library the
// link brought, removed here, drops it: the next reading is a whole one.
func TestCatalogTagKeptUntilALibraryGoes(t *testing.T) {
	ctx := context.Background()
	db := openDB(t, "tag")
	st := sqlstore.New(db)
	pub, _, _ := ed25519.GenerateKey(nil)
	l := federation.Link{ID: id.New(), AccountID: id.New(), PeerKey: pub, PeerLinkID: id.New(), PeerName: "A", State: federation.StateActive,
		MaxStreams: 2, CreatedAt: time.Now()}
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, created_at, updated_at, password_changed_at)
VALUES (?, 'b@example.test', 'b@example.test', '$argon2id$x', 'admin', 'B', '#123456', 0, 0, 0)`, l.AccountID.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	if tag, err := st.CatalogTag(ctx, l.ID); err != nil || tag != "" {
		t.Fatalf("new link: tag %q, %v", tag, err)
	}

	// A reading brings one library, then its tag is kept.
	lib := id.New()
	for _, q := range []string{
		`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?1, 'x', 'movies', 0, 0)`,
		`INSERT INTO federation_libraries (library_id, link_id, remote_id, name, level) VALUES (?1, ?2, ?3, 'Films', 'view')`,
	} {
		if _, err := db.Writer().ExecContext(ctx, q, lib.Bytes(), l.ID.Bytes(), id.New().Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetCatalogTag(ctx, l.ID, `1:"abc"`); err != nil {
		t.Fatal(err)
	}
	if tag, _ := st.CatalogTag(ctx, l.ID); tag != `1:"abc"` {
		t.Fatalf("tag %q after a reading", tag)
	}

	// An administrator deletes that library here: the tag goes with it.
	if _, err := db.Writer().ExecContext(ctx, `DELETE FROM libraries WHERE id = ?`, lib.Bytes()); err != nil {
		t.Fatal(err)
	}
	if tag, _ := st.CatalogTag(ctx, l.ID); tag != "" {
		t.Fatalf("tag %q kept after a library it brought was removed", tag)
	}
	if _, err := st.CatalogTag(ctx, id.New()); err != federation.ErrNotFound {
		t.Fatalf("unknown link: %v", err)
	}
}
