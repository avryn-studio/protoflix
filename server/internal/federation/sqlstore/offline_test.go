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

// The works of a server that does not answer are said to be offline, and come
// back with it; its images are listed posters first, without the stills.
func TestOriginsOfASilentServerAreOffline(t *testing.T) {
	ctx := context.Background()
	db := openDB(t, "offline")
	st := sqlstore.New(db)
	pub, _, _ := ed25519.GenerateKey(nil)
	l := federation.Link{ID: id.New(), AccountID: id.New(), PeerKey: pub, PeerLinkID: id.New(), PeerName: "A", State: federation.StateActive,
		MaxStreams: 2, CreatedAt: time.Now()}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Writer().ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, created_at, updated_at, password_changed_at)
VALUES (?, 'b@example.test', 'b@example.test', '$argon2id$x', 'admin', 'B', '#123456', 0, 0, 0)`, l.AccountID.Bytes())
	if err := st.CreateLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	lib := id.New()
	exec(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'x', 'movies', 0, 0)`, lib.Bytes())
	exec(`INSERT INTO federation_libraries (library_id, link_id, remote_id, name, level) VALUES (?, ?, ?, 'Films', 'view')`, lib.Bytes(), l.ID.Bytes(), id.New().Bytes())

	offline := func() bool {
		t.Helper()
		m, err := st.Origins(ctx)
		if err != nil || len(m) != 1 {
			t.Fatalf("origins %v, %v", m, err)
		}
		return m[lib].Offline
	}
	if offline() {
		t.Fatal("offline before anything failed")
	}
	for _, c := range []struct {
		err  string
		want bool
	}{{federation.ErrUnreachable.Code, true}, {"", false}, {federation.ErrRateLimited.Code, false}} {
		if err := st.SetSync(ctx, l.ID, time.Now(), c.err); err != nil {
			t.Fatal(err)
		}
		if offline() != c.want {
			t.Fatalf("after %q: offline %v", c.err, !c.want)
		}
	}

	for n, added := range []int{1, 2} { // the second film came last
		item := id.New()
		exec(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, match_state, added_at, created_at, updated_at)
VALUES (?1, ?2, 'movie', ?1, ?3, 'f', 'f', 'auto', ?4, 0, 0)`, item.Bytes(), lib.Bytes(), id.New().String(), added)
		for _, kind := range []string{"backdrop", "still", "poster"} {
			exec(`INSERT INTO artwork_assets (id, item_id, kind, source, remote_path, created_at) VALUES (?, ?, ?, 'federation', ?, 0)`,
				id.New().Bytes(), item.Bytes(), kind, "/"+kind+string(rune('1'+n)))
		}
	}
	arts, err := st.LinkArtwork(ctx, l.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range arts {
		got = append(got, a.Path)
	}
	if len(got) != 3 || got[0] != "/poster2" || got[1] != "/poster1" || got[2] != "/backdrop2" {
		t.Fatalf("images %v", got)
	}
}
