package sqlstore_test

import (
	"database/sql"
	"net/netip"
	"testing"

	"protoflix/server/internal/identity"
	idstore "protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// Rebuilding media_items must lose nothing of what points to it: a DROP with
// foreign keys on would cascade through the whole catalogue.
func TestRebuildingTheCatalogueLosesNothing(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Alien (1979).mkv", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	e.write("Séries", "Lost/Saison 1/Lost S01E01.mkv", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	e.sync("Films")
	e.sync("Séries")

	svc, err := identity.NewService(idstore.New(e.db), identity.Options{Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	g, err := svc.Setup(e.ctx, identity.NewAccount{Email: "a@example.test", Password: "correct horse battery", DisplayName: "A"},
		identity.DeviceInfo{Name: "t", Client: "t"}, "", identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal})
	if err != nil {
		t.Fatal(err)
	}
	var movie []byte
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT id FROM media_items WHERE kind = 'movie'`).Scan(&movie); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO account_lists (account_id, item_id, added_at) VALUES (?, ?, 1)`, g.Account.ID.Bytes(), movie); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, 1)`, id.New().Bytes(), g.Account.ID.Bytes(), movie); err != nil {
		t.Fatal(err)
	}

	tables := []string{"media_items", "editions", "media_versions", "account_lists", "watch_history", "metadata_values"}
	counts := func(db *sql.DB) map[string]int {
		t.Helper()
		out := map[string]int{}
		for _, table := range tables {
			var n int
			if err := db.QueryRowContext(e.ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
				t.Fatal(err)
			}
			out[table] = n
		}
		var linked int
		if err := db.QueryRowContext(e.ctx, `SELECT count(*) FROM media_files WHERE version_id IS NOT NULL`).Scan(&linked); err != nil {
			t.Fatal(err)
		}
		out["linked files"] = linked
		return out
	}
	before := counts(e.db.Reader())
	if before["media_items"] < 4 || before["linked files"] != 2 || before["account_lists"] != 1 {
		t.Fatalf("nothing to protect: %v", before)
	}

	check := func(step string) {
		t.Helper()
		after := counts(e.db.Reader())
		for k, v := range before {
			if after[k] != v {
				t.Fatalf("%s: %s %d → %d", step, k, v, after[k])
			}
		}
		rows, err := e.db.Reader().QueryContext(e.ctx, `SELECT count(*) FROM pragma_foreign_key_check`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		rows.Next()
		var broken int
		if err := rows.Scan(&broken); err != nil || broken != 0 {
			t.Fatalf("%s: %d foreign keys broken, %v", step, broken, err)
		}
	}
	m, err := sqlitedb.NewMigrator(e.path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.DownTo(e.ctx, 28); err != nil {
		t.Fatal("down:", err)
	}
	check("down")
	if _, err := m.Up(e.ctx); err != nil {
		t.Fatal("up:", err)
	}
	check("up")

	// The table still does its work: the trigger and the cascades are there.
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, title, sort_title, match_state, added_at, created_at, updated_at)
		SELECT ?, library_id, 'track', id, id, 1, 't', 't', 'unmatched', 1, 1, 1 FROM media_items WHERE kind = 'movie'`, id.New().Bytes()); err == nil {
		t.Fatal("a track under a film")
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `DELETE FROM media_items WHERE id = ?`, movie); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT count(*) FROM account_lists`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("no more cascade from media_items: %d, %v", n, err)
	}
}
