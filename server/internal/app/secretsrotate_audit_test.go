package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func migratedDB(t *testing.T) (string, *sqlitedb.DB) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "protoflix.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return dir, db
}

// Every sealed column of the schema is known to the rotation: a migration that adds one
// must say how its associated data is built, or a rotation would leave it unreadable.
func TestEverySealedColumnRotates(t *testing.T) {
	_, db := migratedDB(t)
	if err := checkRegistry(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	cols, err := schemaSealedColumns(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != len(sealedColumns) {
		t.Fatalf("schema has %v, the rotation knows %d columns", cols, len(sealedColumns))
	}
}

// protoflix secrets rotate: every value opens with the new key and no longer with the old
// one; a value already lost stays as it was; the old key is kept aside (audit V1, 7.2).
func TestSecretsKeyRotates(t *testing.T) {
	ctx := context.Background()
	dir, db := migratedDB(t)
	oldKey, err := secretbox.LoadOrCreateKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	oldBox, _ := secretbox.New(oldKey)
	otherBox, _ := secretbox.New(bytes.Repeat([]byte{7}, 32))

	w := db.Writer()
	if _, err := w.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	acct := bytes.Repeat([]byte{1}, 16)
	dev := bytes.Repeat([]byte{2}, 16)
	ch := bytes.Repeat([]byte{3}, 16)
	seal := func(box *secretbox.Box, plain string, ad []byte) []byte {
		b, err := box.Seal([]byte(plain), ad)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := w.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO debrid_accounts (provider, token_sealed, updated_at) VALUES ('megadebrid', ?, 1)`,
		seal(oldBox, "jeton-debrid", secretbox.AD("debrid_accounts", "token_sealed", []byte("megadebrid"))))
	exec(`INSERT INTO second_factors (account_id, secret_sealed, recovery_sealed, created_at) VALUES (?, ?, ?, 1)`, acct,
		seal(oldBox, "totp", secretbox.AD("second_factors", "secret_sealed", acct)),
		seal(otherBox, "perdu", secretbox.AD("second_factors", "recovery_sealed", acct))) // already lost
	exec(`INSERT INTO push_targets (device_id, account_id, handle, key_sealed, created_at) VALUES (?, ?, 'poignee-123', ?, 1)`, dev, acct,
		seal(oldBox, "cle-push", secretbox.AD("push_targets", "key_sealed", dev)))
	v, _ := json.Marshal("sealed:" + base64.StdEncoding.EncodeToString(seal(oldBox, `[{"url":"http://u:p@x/1"}]`, secretbox.AD("tv_channels", "variants", ch))))
	exec(`INSERT INTO tv_channels (id, source_id, number, name, variants, updated_at) VALUES (?, ?, 1, 'Une', ?, 1)`, ch, dev, string(v))

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	rep, err := RotateSecretsKey(ctx, dir, db, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Resealed != 4 || rep.Unreadable != 1 {
		t.Fatalf("report %+v, want 4 resealed and 1 unreadable", rep)
	}
	newKey, err := os.ReadFile(filepath.Join(dir, secretbox.KeyFile))
	if err != nil || bytes.Equal(newKey, oldKey) {
		t.Fatalf("key not replaced: %v", err)
	}
	if kept, err := os.ReadFile(rep.Retired); err != nil || !bytes.Equal(kept, oldKey) {
		t.Fatalf("old key not kept aside: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, pendingKeyFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending key left behind: %v", err)
	}
	newBox, _ := secretbox.New(newKey)
	check := func(q string, ad []byte, want string) {
		t.Helper()
		var b []byte
		if err := db.Reader().QueryRowContext(ctx, q).Scan(&b); err != nil {
			t.Fatal(err)
		}
		got, err := newBox.Open(b, ad)
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q, %v", q, got, err)
		}
		if _, err := oldBox.Open(b, ad); err == nil {
			t.Fatalf("%s still opens with the old key", q)
		}
	}
	check(`SELECT token_sealed FROM debrid_accounts`, secretbox.AD("debrid_accounts", "token_sealed", []byte("megadebrid")), "jeton-debrid")
	check(`SELECT secret_sealed FROM second_factors`, secretbox.AD("second_factors", "secret_sealed", acct), "totp")
	check(`SELECT key_sealed FROM push_targets`, secretbox.AD("push_targets", "key_sealed", dev), "cle-push")
	var col string
	if err := db.Reader().QueryRowContext(ctx, `SELECT variants FROM tv_channels`).Scan(&col); err != nil {
		t.Fatal(err)
	}
	sealed, ok := decodeVariants(col)
	if !ok {
		t.Fatalf("variants: %s", col)
	}
	if got, err := newBox.Open(sealed, secretbox.AD("tv_channels", "variants", ch)); err != nil || !strings.Contains(string(got), "u:p@x") {
		t.Fatalf("variants: %q, %v", got, err)
	}
	// The lost value is left as it was: still lost, not made worse.
	var lost []byte
	_ = db.Reader().QueryRowContext(ctx, `SELECT recovery_sealed FROM second_factors`).Scan(&lost)
	if _, err := otherBox.Open(lost, secretbox.AD("second_factors", "recovery_sealed", acct)); err != nil {
		t.Fatalf("a value already lost was rewritten: %v", err)
	}
}

// A rotation stopped after its transaction, before its key took its place: the server refuses
// to start, and running the rotation again only installs the key.
func TestInterruptedRotationFinishes(t *testing.T) {
	ctx := context.Background()
	dir, db := migratedDB(t)
	oldKey, _ := secretbox.LoadOrCreateKey(dir)
	pending := bytes.Repeat([]byte{9}, 32)
	newBox, _ := secretbox.New(pending)
	sealed, _ := newBox.Seal([]byte("jeton"), secretbox.AD("debrid_accounts", "token_sealed", []byte("megadebrid")))
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO debrid_accounts (provider, token_sealed, updated_at) VALUES ('megadebrid', ?, 1)`, sealed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pendingKeyFile), pending, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkSecretsKey(ctx, dir, db); !errors.Is(err, ErrRotationPending) {
		t.Fatalf("start with a pending rotation: %v", err)
	}
	rep, err := RotateSecretsKey(ctx, dir, db, false, time.Now())
	if err != nil || !rep.Finished {
		t.Fatalf("finish: %+v, %v", rep, err)
	}
	key, _ := os.ReadFile(filepath.Join(dir, secretbox.KeyFile))
	if !bytes.Equal(key, pending) || bytes.Equal(key, oldKey) {
		t.Fatal("pending key not installed")
	}
	if err := checkSecretsKey(ctx, dir, db); err != nil {
		t.Fatalf("start after: %v", err)
	}
}
