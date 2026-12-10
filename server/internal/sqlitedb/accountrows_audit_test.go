package sqlitedb_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// The export of an account holds its rows and those that hang from them, not
// another account's, and nothing that proves an identity (audit V1, 7.6).
func TestTheExportHoldsOnlyTheAccountsRows(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "protoflix.db")
	m, err := sqlitedb.NewMigrator(p, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, p, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := func(b byte) []byte { return append(make([]byte, 15), b) }
	a, b := id(1), id(2)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Writer().ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for i, acc := range [][]byte{a, b} {
		n := string(rune('a' + i))
		exec(`INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, created_at, updated_at, password_changed_at)
			VALUES (?, ?, ?, '$argon2id$SECRET-HASH', 'adult', ?, '#123456', 1, 1, 1)`, acc, n+"@x.test", n+"@x.test", "Compte "+n)
		exec(`INSERT INTO account_preferences (account_id, value, updated_at) VALUES (?, ?, 1)`, acc, `{"who":"`+n+`"}`)
	}
	// A's private library, with a title that B has (wrongly or not) in its history.
	exec(`INSERT INTO libraries (id, name, kind, owner_account_id, created_at, updated_at) VALUES (?, 'Privé A', 'private', ?, 1, 1)`, id(10), a)
	exec(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Films', 'movies', 1, 1)`, id(11))
	for _, it := range []struct {
		id, lib []byte
		title   string
	}{{id(20), id(10), "Vacances A"}, {id(21), id(11), "Un film partagé"}} {
		exec(`INSERT INTO media_items (id, library_id, kind, root_id, title, sort_title, match_state, added_at, created_at, updated_at)
			VALUES (?, ?, 'personal_video', ?, ?, ?, 'unmatched', 1, 1, 1)`, it.id, it.lib, it.id, it.title, it.title)
	}
	exec(`INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, 5)`, id(30), a, id(21))
	exec(`INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, 6)`, id(31), b, id(20))

	got, err := sqlitedb.AccountRows(ctx, db.Reader(), a)
	if err != nil {
		t.Fatal(err)
	}
	j, _ := json.Marshal(got)
	s := string(j)
	for _, want := range []string{`\"who\":\"a\"`, "Privé A", "Vacances A", "a@x.test", "Compte a"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, not := range []string{"SECRET-HASH", "b@x.test", `\"who\":\"b\"`, "Films"} {
		if strings.Contains(s, not) {
			t.Errorf("holds %q", not)
		}
	}
	if n := len(got["watch_history"]); n != 1 {
		t.Fatalf("%d history rows, want A's only: %v", n, got["watch_history"])
	}
	// What A's rows point to, outside its data, is named: the title it watched.
	if !strings.Contains(s, "Un film partagé") {
		t.Errorf("the title watched is not named")
	}
}
