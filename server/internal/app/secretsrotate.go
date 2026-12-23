package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
)

// Rotation of the secrets key (audit V1, 7.2): every value sealed in the database is opened
// with the old key and sealed again with a new one, in one transaction, while the server is
// stopped.
//
// Order, so that a crash never leaves a database without its key:
//  1. the new key is written whole to protoflix.key.new;
//  2. the database is rewritten in one transaction;
//  3. the old key is kept aside (protoflix.key.retired-<time>), unless asked not to, and the
//     new one takes its name.
//
// A crash between 2 and 3 leaves protoflix.key.new: the server refuses to start, and running
// the rotation again finishes it (it sees that the database already opens with the new key).

// pendingKeyFile holds the new key while a rotation is under way.
const pendingKeyFile = secretbox.KeyFile + ".new"

// ErrRotationPending: a rotation stopped between rewriting the database and installing its key.
var ErrRotationPending = errors.New("a rotation of the secrets key is not finished")

// sealedColumn says how to rebuild the associated data of a sealed column: the name it is
// sealed under (not always the column's) and the column that identifies the row.
type sealedColumn struct {
	table, column string // where the value is stored
	adColumn      string // the column name inside the associated data
	row           string // the column whose bytes end the associated data
}

// sealedColumns lists every *_sealed column of the schema. TestEverySealedColumnRotates fails
// when a migration adds one that is not here: rotating would otherwise leave it unreadable.
var sealedColumns = []sealedColumn{
	{"downloads", "source_sealed", "source_sealed", "id"},
	{"debrid_accounts", "token_sealed", "token_sealed", "provider"},
	{"second_factors", "secret_sealed", "secret_sealed", "account_id"},
	{"second_factors", "recovery_sealed", "recovery_sealed", "account_id"},
	{"push_targets", "key_sealed", "key_sealed", "device_id"},
	{"tv_sources", "app_token_sealed", "app_token", "id"},
	{"tv_sources", "url_sealed", "url", "id"},
	{"tv_sources", "xmltv_url_sealed", "xmltv_url", "id"},
	{"federation_invites", "secret_sealed", "secret_sealed", "id"},
	{"federation_links", "meet_seed_sealed", "meet_seed_sealed", "id"},
	{"notify_destinations", "config_sealed", "config_sealed", "id"},
	{"backup_destinations", "secret_sealed", "secret_sealed", "id"},
	{"tv_system_remotes", "credential_sealed", "credential_sealed", "device_id"},
}

// The channel variants of live TV are sealed inside a JSON string (livetv/sqlstore).
const sealedVariantsPrefix = `"sealed:`

// RotateReport says what a rotation did.
type RotateReport struct {
	Resealed   int    // values sealed again with the new key
	Unreadable int    // values the old key could not open either: left as they were
	Retired    string // where the old key was kept, if it was
	Finished   bool   // an interrupted rotation was finished, nothing else was done
}

// RotateSecretsKey replaces the secrets key and seals every value of the database again. The
// server must be stopped. keepOld keeps the old key aside, for the backups made before.
func RotateSecretsKey(ctx context.Context, dataDir string, db *sqlitedb.DB, keepOld bool, now time.Time) (RotateReport, error) {
	var rep RotateReport
	keyPath := filepath.Join(dataDir, secretbox.KeyFile)
	pendingPath := filepath.Join(dataDir, pendingKeyFile)

	oldKey, err := os.ReadFile(keyPath)
	if err != nil {
		return rep, fmt.Errorf("read the current key: %w", err)
	}
	oldBox, err := secretbox.New(oldKey)
	if err != nil {
		return rep, err
	}
	if err := checkRegistry(ctx, db); err != nil {
		return rep, err
	}

	// An interrupted rotation: if the database opens with the pending key, only step 3 is left.
	if pending, err := os.ReadFile(pendingPath); err == nil {
		box, err := secretbox.New(pending)
		if err != nil {
			return rep, fmt.Errorf("%s: %w", pendingKeyFile, err)
		}
		withNew, withOld, err := countOpenable(ctx, db, box, oldBox)
		if err != nil {
			return rep, err
		}
		if withNew > 0 && withOld == 0 {
			rep.Finished = true
			rep.Retired, err = installKey(dataDir, oldKey, keepOld, now)
			return rep, err
		}
		// Step 2 never committed: start again from the beginning.
		if err := os.Remove(pendingPath); err != nil {
			return rep, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return rep, err
	}

	newKey := make([]byte, 32)
	if _, err := rand.Read(newKey); err != nil {
		return rep, err
	}
	if err := writeNewFile(pendingPath, newKey); err != nil {
		return rep, fmt.Errorf("write the new key: %w", err)
	}
	newBox, err := secretbox.New(newKey)
	if err != nil {
		return rep, err
	}

	// The values rewritten leave no copy sealed with the old key in the file.
	w := db.Writer()
	if _, err := w.ExecContext(ctx, `PRAGMA secure_delete = ON`); err != nil {
		return rep, err
	}
	defer func() { _, _ = w.ExecContext(context.WithoutCancel(ctx), `PRAGMA secure_delete = OFF`) }()

	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, c := range sealedColumns {
			n, bad, err := resealColumn(ctx, tx, c, oldBox, newBox)
			if err != nil {
				return fmt.Errorf("%s.%s: %w", c.table, c.column, err)
			}
			rep.Resealed += n
			rep.Unreadable += bad
		}
		n, bad, err := resealVariants(ctx, tx, oldBox, newBox)
		if err != nil {
			return fmt.Errorf("tv_channels.variants: %w", err)
		}
		rep.Resealed += n
		rep.Unreadable += bad
		return nil
	})
	if err != nil {
		_ = os.Remove(pendingPath)
		return rep, err
	}
	// Nothing sealed with the old key stays in the journal either.
	_, _ = w.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)

	rep.Retired, err = installKey(dataDir, oldKey, keepOld, now)
	return rep, err
}

// checkRegistry refuses to rotate when the schema has a sealed column this file does not know.
func checkRegistry(ctx context.Context, db *sqlitedb.DB) error {
	cols, err := schemaSealedColumns(ctx, db)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, c := range sealedColumns {
		known[c.table+"."+c.column] = true
	}
	var unknown []string
	for _, c := range cols {
		if !known[c] {
			unknown = append(unknown, c)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("sealed columns this version cannot rotate: %s", strings.Join(unknown, ", "))
	}
	return nil
}

func schemaSealedColumns(ctx context.Context, db *sqlitedb.DB) ([]string, error) {
	rows, err := db.Reader().QueryContext(ctx, `SELECT m.name, p.name FROM sqlite_schema m JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table' AND p.name LIKE '%\_sealed' ESCAPE '\' ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t, c string
		if err := rows.Scan(&t, &c); err != nil {
			return nil, err
		}
		out = append(out, t+"."+c)
	}
	return out, rows.Err()
}

// resealColumn opens every value of a column with the old key and seals it with the new one.
// A value the old key cannot open is already lost: it is left as it is, and counted.
func resealColumn(ctx context.Context, tx *sql.Tx, c sealedColumn, oldBox, newBox *secretbox.Box) (n, bad int, err error) {
	// Names come from the list above, never from input.
	q := fmt.Sprintf(`SELECT "%s", "%s" FROM "%s" WHERE "%s" IS NOT NULL AND length("%s") > 0`,
		c.row, c.column, c.table, c.column, c.column)
	type value struct{ row, sealed []byte }
	var values []value
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		return 0, 0, err
	}
	for rows.Next() {
		var v value
		var row any
		if err := rows.Scan(&row, &v.sealed); err != nil {
			rows.Close()
			return 0, 0, err
		}
		v.row = rowBytes(row)
		values = append(values, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	upd := fmt.Sprintf(`UPDATE "%s" SET "%s" = ? WHERE "%s" = ?`, c.table, c.column, c.row)
	for _, v := range values {
		ad := secretbox.AD(c.table, c.adColumn, v.row)
		plain, err := oldBox.Open(v.sealed, ad)
		if err != nil {
			bad++
			continue
		}
		sealed, err := newBox.Seal(plain, ad)
		clear(plain)
		if err != nil {
			return n, bad, err
		}
		if _, err := tx.ExecContext(ctx, upd, sealed, keyArg(c.row, v.row)); err != nil {
			return n, bad, err
		}
		n++
	}
	return n, bad, nil
}

// rowBytes: identifiers are BLOBs, the debrid provider is TEXT; the associated data takes
// their bytes either way.
func rowBytes(v any) []byte {
	switch x := v.(type) {
	case []byte:
		return append([]byte(nil), x...)
	case string:
		return []byte(x)
	}
	return []byte(fmt.Sprint(v))
}

// keyArg gives the row key back with its own type, so that the WHERE matches (a TEXT key
// does not equal the same bytes as a BLOB in SQLite).
func keyArg(column string, row []byte) any {
	if column == "provider" {
		return string(row)
	}
	return row
}

func resealVariants(ctx context.Context, tx *sql.Tx, oldBox, newBox *secretbox.Box) (n, bad int, err error) {
	type value struct {
		id  []byte
		col string
	}
	var values []value
	rows, err := tx.QueryContext(ctx, `SELECT id, variants FROM tv_channels WHERE variants LIKE '"sealed:%'`)
	if err != nil {
		return 0, 0, err
	}
	for rows.Next() {
		var v value
		if err := rows.Scan(&v.id, &v.col); err != nil {
			rows.Close()
			return 0, 0, err
		}
		values = append(values, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	for _, v := range values {
		sealed, ok := decodeVariants(v.col)
		ad := secretbox.AD("tv_channels", "variants", v.id)
		var plain []byte
		if ok {
			plain, err = oldBox.Open(sealed, ad)
		}
		if !ok || err != nil {
			bad++
			continue
		}
		out, err := newBox.Seal(plain, ad)
		clear(plain)
		if err != nil {
			return n, bad, err
		}
		col, err := json.Marshal("sealed:" + base64.StdEncoding.EncodeToString(out))
		if err != nil {
			return n, bad, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tv_channels SET variants = ? WHERE id = ?`, string(col), v.id); err != nil {
			return n, bad, err
		}
		n++
	}
	return n, bad, nil
}

func decodeVariants(col string) ([]byte, bool) {
	if !strings.HasPrefix(col, sealedVariantsPrefix) {
		return nil, false
	}
	var s string
	if err := json.Unmarshal([]byte(col), &s); err != nil {
		return nil, false
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "sealed:"))
	return b, err == nil
}

// countOpenable counts the values that open with each key, to tell where a rotation stopped.
func countOpenable(ctx context.Context, db *sqlitedb.DB, newBox, oldBox *secretbox.Box) (withNew, withOld int, err error) {
	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, c := range sealedColumns {
			q := fmt.Sprintf(`SELECT "%s", "%s" FROM "%s" WHERE "%s" IS NOT NULL AND length("%s") > 0`,
				c.row, c.column, c.table, c.column, c.column)
			rows, err := tx.QueryContext(ctx, q)
			if err != nil {
				return err
			}
			for rows.Next() {
				var row any
				var sealed []byte
				if err := rows.Scan(&row, &sealed); err != nil {
					rows.Close()
					return err
				}
				ad := secretbox.AD(c.table, c.adColumn, rowBytes(row))
				if _, err := newBox.Open(sealed, ad); err == nil {
					withNew++
				} else if _, err := oldBox.Open(sealed, ad); err == nil {
					withOld++
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, variants FROM tv_channels WHERE variants LIKE '"sealed:%'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var rid []byte
			var col string
			if err := rows.Scan(&rid, &col); err != nil {
				return err
			}
			sealed, ok := decodeVariants(col)
			if !ok {
				continue
			}
			ad := secretbox.AD("tv_channels", "variants", rid)
			if _, err := newBox.Open(sealed, ad); err == nil {
				withNew++
			} else if _, err := oldBox.Open(sealed, ad); err == nil {
				withOld++
			}
		}
		return rows.Err()
	})
	return withNew, withOld, err
}

// installKey puts the pending key in place, keeping the old one aside if asked.
func installKey(dataDir string, oldKey []byte, keepOld bool, now time.Time) (string, error) {
	var retired string
	if keepOld {
		retired = filepath.Join(dataDir, secretbox.KeyFile+".retired-"+now.UTC().Format("20060102T150405Z"))
		if err := writeNewFile(retired, oldKey); err != nil {
			return "", fmt.Errorf("keep the old key: %w", err)
		}
	}
	if err := os.Rename(filepath.Join(dataDir, pendingKeyFile), filepath.Join(dataDir, secretbox.KeyFile)); err != nil {
		return retired, fmt.Errorf("install the new key: %w", err)
	}
	if d, err := os.Open(dataDir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return retired, nil
}

// writeNewFile writes a key file readable by the server only, synced, failing if it exists.
func writeNewFile(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// rotationPending refuses to start while protoflix.key.new is there.
func rotationPending(dataDir string) error {
	if _, err := os.Stat(filepath.Join(dataDir, pendingKeyFile)); err == nil {
		return fmt.Errorf("%w: %s is still there. Run \"protoflix secrets rotate\" again (server stopped) to finish it",
			ErrRotationPending, filepath.Join(dataDir, pendingKeyFile))
	}
	return nil
}
