package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
)

// newKeyEnv lets the owner start anyway with a new secrets key, accepting that every sealed
// secret has to be entered again.
const newKeyEnv = config.Prefix + "NEW_SECRETS_KEY"

// ErrSecretsKeyMissing: the secrets key is gone while the database holds values sealed with it.
var ErrSecretsKeyMissing = errors.New("the secrets key is missing")

// checkSecretsKey refuses to start when the secrets key file is gone but the database holds
// values sealed with it (audit V1, 7.2). A new key would be made without a word, and every
// one of those secrets (second factors, download accounts, the Freebox, IPTV addresses…)
// would silently become unreadable. The key is usually lost with a restore that forgot it.
func checkSecretsKey(ctx context.Context, dataDir string, db *sqlitedb.DB) error {
	if err := rotationPending(dataDir); err != nil {
		return err
	}
	path := filepath.Join(dataDir, secretbox.KeyFile)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return nil // present (or unreadable: LoadOrCreateKey says why)
	}
	n, where, err := sealedValues(ctx, db)
	if err != nil || n == 0 {
		return err
	}
	if os.Getenv(newKeyEnv) == "1" {
		return nil
	}
	return fmt.Errorf("%w: %s is gone, and the database holds %d secrets sealed with it (%s). "+
		"Put the key back from the backup it was saved with, then start again. "+
		"To start with a new key and enter those secrets again, set %s=1",
		ErrSecretsKeyMissing, path, n, strings.Join(where, ", "), newKeyEnv)
}

// sealedValues counts the sealed values of the database: every column named *_sealed, and the
// sealed channel addresses of live TV.
func sealedValues(ctx context.Context, db *sqlitedb.DB) (int, []string, error) {
	r := db.Reader()
	rows, err := r.QueryContext(ctx, `SELECT m.name, p.name FROM sqlite_schema m JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table' AND p.name LIKE '%\_sealed' ESCAPE '\'`)
	if err != nil {
		return 0, nil, err
	}
	type col struct{ table, column string }
	var cols []col
	for rows.Next() {
		var c col
		if err := rows.Scan(&c.table, &c.column); err != nil {
			rows.Close()
			return 0, nil, err
		}
		cols = append(cols, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	total := 0
	var where []string
	count := func(name, query string) error {
		var n int
		if err := r.QueryRowContext(ctx, query).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			total += n
			where = append(where, name)
		}
		return nil
	}
	for _, c := range cols {
		// Names come from the schema itself, quoted.
		q := fmt.Sprintf(`SELECT count(*) FROM "%s" WHERE "%s" IS NOT NULL AND length("%s") > 0`, c.table, c.column, c.column)
		if err := count(c.table+"."+c.column, q); err != nil {
			return 0, nil, err
		}
	}
	if err := count("tv_channels.variants", `SELECT count(*) FROM tv_channels WHERE variants LIKE '"sealed:%'`); err != nil {
		return 0, nil, err
	}
	return total, where, nil
}
