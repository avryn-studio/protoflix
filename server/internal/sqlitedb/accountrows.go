package sqlitedb

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// AccountRows reads what the database keeps on one account, for the export of
// its data (audit V1, 7.6): the account's row, every table with a foreign key to
// it, and the tables whose rows hang from those, down. It follows the schema, so
// a table a migration adds is in the export without anyone thinking of it.
//
// A table that points to accounts is read by that key only: its rows reached
// through something else (the titles of a private library) may be other
// accounts'. What proves an identity (password hashes, tokens, keys, sealed
// values) stays out: it is the account's, but in its hands only a risk.
func AccountRows(ctx context.Context, db *sql.DB, account []byte) (map[string][]map[string]any, error) {
	tables, err := tableNames(ctx, db)
	if err != nil {
		return nil, err
	}
	fks, all := map[string][]foreignKey{}, map[string][]foreignKey{}
	for _, t := range tables {
		list, err := foreignKeys(ctx, db, t)
		if err != nil {
			return nil, err
		}
		all[t] = slices.Clone(list)
		if slices.ContainsFunc(list, func(fk foreignKey) bool { return fk.parent == "accounts" }) {
			list = slices.DeleteFunc(list, func(fk foreignKey) bool { return fk.parent != "accounts" })
		}
		if key := exportedBy[t]; key != "" {
			list = slices.DeleteFunc(list, func(fk foreignKey) bool { return !slices.Contains(fk.from, key) })
		}
		fks[t] = slices.DeleteFunc(list, func(fk foreignKey) bool { return fk.parent == t })
	}
	read := map[string]*result{}
	acc, err := selectWhere(ctx, db, "accounts", []string{"id"}, [][]any{{account}})
	if err != nil {
		return nil, err
	}
	if len(acc.raw) != 1 {
		return nil, fmt.Errorf("sqlitedb: no account to export")
	}
	read["accounts"] = acc
	// Until nothing grows: a table can hang from several exported ones, found in
	// any order.
	for pass := 0; pass < 32; pass++ {
		grew := false
		for _, t := range tables {
			if t == "accounts" {
				continue
			}
			var got *result
			for _, fk := range fks[t] {
				parent, ok := read[fk.parent]
				if !ok {
					continue
				}
				r, err := selectWhere(ctx, db, t, fk.from, parent.tuples(fk.to))
				if err != nil {
					return nil, err
				}
				got = got.union(r)
			}
			if got == nil {
				continue
			}
			if prev, ok := read[t]; !ok || len(prev.raw) != len(got.raw) {
				grew = true
			}
			read[t] = got
		}
		if !grew {
			break
		}
	}
	out := map[string][]map[string]any{}
	for t, r := range read {
		if len(r.rows) > 0 {
			out[t] = r.rows
		}
	}
	// What these rows point to outside the account's data is named, not copied:
	// a history says which film, by its title.
	named := map[string]*result{}
	for t, r := range read {
		for _, fk := range all[t] {
			if len(r.raw) == 0 || fk.parent == "accounts" {
				continue
			}
			got, err := selectWhere(ctx, db, fk.parent, fk.to, r.tuples(fk.from))
			if err != nil {
				return nil, err
			}
			named[fk.parent] = named[fk.parent].union(got)
		}
	}
	for t, r := range named {
		var rows []map[string]any
		for i, row := range r.rows {
			if have := read[t]; have != nil && have.seen[fmt.Sprint(r.raw[i])] {
				continue // already in the export
			}
			m := map[string]any{}
			for k, v := range row {
				if labelColumn[k] {
					m[k] = v
				}
			}
			rows = append(rows, m)
		}
		if len(rows) > 0 {
			out["_named/"+t] = rows
		}
	}
	return out, nil
}

// exportedBy names the one key a table with several to accounts is read by. Titles
// advised (00079) are their sender's: read by their receiver too, they would name
// a title its rights hide.
var exportedBy = map[string]string{"account_advice": "from_account"}

// othersColumn is what a row tells of another account: whether it set aside what it was advised;
// and a request's id (00082), whose time says someone had asked for the title before.
var othersColumn = map[string]bool{"account_advice.dismissed_at": true, "title_request_askers.request_id": true, "title_requests.id": true}

// labelColumn is what names a row another table holds.
var labelColumn = map[string]bool{"id": true, "name": true, "title": true, "display_name": true, "year": true, "kind": true,
	"index_number": true, "parent_id": true, "client": true}

// foreignKey is one reference, of one or more columns.
type foreignKey struct {
	parent   string
	from, to []string
}

type result struct {
	cols []string
	raw  [][]any
	rows []map[string]any
	seen map[string]bool
}

// tuples gives the values of these columns, row by row.
func (r *result) tuples(cols []string) [][]any {
	idx := make([]int, len(cols))
	for i, c := range cols {
		idx[i] = slices.Index(r.cols, c)
		if idx[i] < 0 {
			return nil
		}
	}
	var out [][]any
	for _, row := range r.raw {
		t := make([]any, len(idx))
		null := false
		for i, j := range idx {
			t[i] = row[j]
			null = null || row[j] == nil
		}
		if !null {
			out = append(out, t)
		}
	}
	return out
}

func (r *result) union(o *result) *result {
	if r == nil {
		return o
	}
	for i, row := range o.raw {
		k := fmt.Sprint(row)
		if !r.seen[k] {
			r.seen[k] = true
			r.raw = append(r.raw, row)
			r.rows = append(r.rows, o.rows[i])
		}
	}
	return r
}

func tableNames(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		// Search indexes copy what other tables hold.
		if !strings.Contains(n, "_fts") {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

func foreignKeys(ctx context.Context, db *sql.DB, table string) ([]foreignKey, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, "table", "from", coalesce("to", '') FROM pragma_foreign_key_list(?) ORDER BY id, seq`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []foreignKey
	last := -1
	for rows.Next() {
		var n int
		var parent, from, to string
		if err := rows.Scan(&n, &parent, &from, &to); err != nil {
			return nil, err
		}
		if to == "" {
			to = "id"
		}
		if n != last {
			out = append(out, foreignKey{parent: parent})
			last = n
		}
		fk := &out[len(out)-1]
		fk.from = append(fk.from, from)
		fk.to = append(fk.to, to)
	}
	return out, rows.Err()
}

// secretColumn names what proves an identity or opens something.
var secretColumn = regexp.MustCompile(`(^|_)(hash|secret|sealed|token|password|salt|nonce)s?(_|$)|_key$|^key_|^code$`)

func selectWhere(ctx context.Context, db *sql.DB, table string, cols []string, tuples [][]any) (*result, error) {
	r := &result{seen: map[string]bool{}}
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = fmt.Sprintf("%q", c)
	}
	one := "(" + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") + ")"
	chunk := max(1, 500/len(cols))
	for start := 0; start < len(tuples); start += chunk {
		part := tuples[start:min(start+chunk, len(tuples))]
		args := make([]any, 0, len(part)*len(cols))
		for _, t := range part {
			args = append(args, t...)
		}
		q := fmt.Sprintf(`SELECT * FROM %q WHERE (%s) IN (VALUES %s)`, table, strings.Join(quoted, ", "),
			strings.TrimSuffix(strings.Repeat(one+",", len(part)), ","))
		if err := r.read(ctx, db, table, q, args); err != nil {
			return nil, fmt.Errorf("sqlitedb: export %s: %w", table, err)
		}
	}
	return r, nil
}

func (r *result) read(ctx context.Context, db *sql.DB, table, q string, args []any) error {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if r.cols, err = rows.Columns(); err != nil {
		return err
	}
	for rows.Next() {
		v := make([]any, len(r.cols))
		ptr := make([]any, len(r.cols))
		for i := range v {
			ptr[i] = &v[i]
		}
		if err := rows.Scan(ptr...); err != nil {
			return err
		}
		k := fmt.Sprint(v)
		if r.seen[k] {
			continue
		}
		r.seen[k] = true
		m := map[string]any{}
		for i, c := range r.cols {
			if !secretColumn.MatchString(strings.ToLower(c)) && !othersColumn[table+"."+c] {
				m[c] = readable(v[i])
			}
		}
		r.raw = append(r.raw, v)
		r.rows = append(r.rows, m)
	}
	return rows.Err()
}

// readable turns what SQLite gives into JSON a person can read: text as text,
// identifiers in hexadecimal, a large binary value by its size.
func readable(v any) any {
	b, ok := v.([]byte)
	if !ok {
		return v
	}
	switch {
	case len(b) == 16: // an identifier
		return hex.EncodeToString(b)
	case utf8.Valid(b) && !slices.Contains(b, 0):
		return string(b)
	case len(b) <= 64:
		return hex.EncodeToString(b)
	default:
		return fmt.Sprintf("(%d octets)", len(b))
	}
}
