package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// A server whose secrets key went missing while its database holds values sealed with it does
// not make a new key without a word: it stops and says where the key should come from
// (audit V1, 7.2).
func TestLostSecretsKeyStopsTheServer(t *testing.T) {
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
	defer db.Close()

	// A new server: nothing sealed, a key is made as before.
	if err := checkSecretsKey(ctx, dir, db); err != nil {
		t.Fatalf("empty database: %v", err)
	}
	if _, err := db.Writer().ExecContext(ctx, `CREATE TABLE essai (token_sealed BLOB)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO essai VALUES (x'01020304')`); err != nil {
		t.Fatal(err)
	}
	if err := checkSecretsKey(ctx, dir, db); !errors.Is(err, ErrSecretsKeyMissing) {
		t.Fatalf("sealed values without their key: %v", err)
	}
	t.Setenv(newKeyEnv, "1")
	if err := checkSecretsKey(ctx, dir, db); err != nil {
		t.Fatalf("with %s=1: %v", newKeyEnv, err)
	}
	t.Setenv(newKeyEnv, "")
	if err := os.WriteFile(filepath.Join(dir, secretbox.KeyFile), make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkSecretsKey(ctx, dir, db); err != nil {
		t.Fatalf("key present: %v", err)
	}
}
