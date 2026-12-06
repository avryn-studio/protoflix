package sqlstore

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	"protoflix/server/internal/livetv"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

/*
 * IPTV addresses are sealed (audit V1, 7.1). An Xtream playlist, its guide and each of its
 * channels carry the subscriber's name and password in the address. In clear, they went
 * with every copy of the database (backups, a support export). The full address is sealed
 * with the server's secret key; the clear columns keep only the scheme and host, for
 * display and for whoever reads the database by hand.
 */

// Sealed makes the store seal addresses with box. Without it (tests, a server whose key is
// missing), addresses are kept clear as before.
func (s *Store) Sealed(box *secretbox.Box) *Store {
	s.box = box
	return s
}

const sealedVariants = "sealed:"

func sourceAD(column string, src id.ID) []byte {
	return secretbox.AD("tv_sources", column, src.Bytes())
}

func variantsAD(ch id.ID) []byte { return secretbox.AD("tv_channels", "variants", ch.Bytes()) }

// shown is what stays clear of an address: scheme and host, never path, query or user.
func shown(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "…"
	}
	return u.Scheme + "://" + u.Host + "/…"
}

func (s *Store) seal(plain string, ad []byte) ([]byte, error) {
	if plain == "" {
		return nil, nil
	}
	return s.box.Seal([]byte(plain), ad)
}

// open returns the sealed address, or the clear one of a row not sealed yet. An address the
// key cannot open comes back empty: it has to be entered again (secretbox.ErrUnreadable).
func (s *Store) open(clear string, sealed []byte, ad []byte) string {
	if sealed == nil {
		return clear
	}
	if s.box == nil {
		return ""
	}
	b, err := s.box.Open(sealed, ad)
	if err != nil {
		return ""
	}
	return string(b)
}

type sealedRow struct{ url, guide []byte }

// sealedOf reads the sealed columns, of one source or of all (sourceID nil).
func (s *Store) sealedOf(ctx context.Context, sourceID []byte) (map[id.ID]sealedRow, error) {
	query := `SELECT id, url_sealed, xmltv_url_sealed FROM tv_sources`
	var args []any
	if sourceID != nil {
		query += ` WHERE id = ?`
		args = append(args, sourceID)
	}
	rows, err := s.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[id.ID]sealedRow{}
	for rows.Next() {
		var rid []byte
		var r sealedRow
		if err := rows.Scan(&rid, &r.url, &r.guide); err != nil {
			return nil, err
		}
		out[toID(rid)] = r
	}
	return out, rows.Err()
}

func (s *Store) unseal(src livetv.Source, r sealedRow) livetv.Source {
	src.URL = s.open(src.URL, r.url, sourceAD("url", src.ID))
	src.XMLTVURL = s.open(src.XMLTVURL, r.guide, sourceAD("xmltv_url", src.ID))
	return src
}

// sealVariants turns a channel's variants into what the column keeps: a JSON string.
func (s *Store) sealVariants(ch id.ID, variants []byte) (string, error) {
	if s.box == nil {
		return string(variants), nil
	}
	sealed, err := s.box.Seal(variants, variantsAD(ch))
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(sealedVariants + base64.StdEncoding.EncodeToString(sealed))
	return string(b), err
}

// openVariants reads the column back: sealed (a JSON string), or clear from before.
func (s *Store) openVariants(ch id.ID, col string) ([]byte, error) {
	if !strings.HasPrefix(col, `"`+sealedVariants) {
		return []byte(col), nil
	}
	var str string
	if err := json.Unmarshal([]byte(col), &str); err != nil {
		return nil, err
	}
	sealed, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(str, sealedVariants))
	if err != nil {
		return nil, err
	}
	if s.box == nil {
		return nil, secretbox.ErrUnreadable
	}
	return s.box.Open(sealed, variantsAD(ch))
}

// SealExisting seals what was saved in clear before the store sealed: run once at start.
// It returns how many sources and channels it sealed.
func (s *Store) SealExisting(ctx context.Context) (sources, channels int, err error) {
	if s.box == nil {
		return 0, 0, nil
	}
	srcs, err := s.q.ListTVSources(ctx, s.db.Reader())
	if err != nil {
		return 0, 0, err
	}
	sealed, err := s.sealedOf(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	// The rows rewritten here leave no clear copy in the file: SQLite zeroes what it
	// overwrites while secure_delete is on (one connection writes, so the pragma holds).
	if _, err := s.db.Writer().ExecContext(ctx, `PRAGMA secure_delete = ON`); err != nil {
		return 0, 0, err
	}
	defer func() { _, _ = s.db.Writer().ExecContext(context.WithoutCancel(ctx), `PRAGMA secure_delete = OFF`) }()
	for _, r := range srcs {
		src := toSource(r)
		sr := sealed[src.ID]
		if (src.URL == "" || sr.url != nil) && (src.XMLTVURL == "" || sr.guide != nil) {
			continue
		}
		if err := s.SaveSource(ctx, s.unseal(src, sr)); err != nil {
			return sources, 0, err
		}
		sources++
	}
	type clearRow struct {
		id       id.ID
		variants string
	}
	var todo []clearRow
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, variants FROM tv_channels WHERE variants NOT LIKE '"sealed:%'`)
	if err != nil {
		return sources, 0, err
	}
	for rows.Next() {
		var rid []byte
		var v string
		if err := rows.Scan(&rid, &v); err != nil {
			rows.Close()
			return sources, 0, err
		}
		todo = append(todo, clearRow{toID(rid), v})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return sources, 0, err
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, c := range todo {
			v, err := s.sealVariants(c.id, []byte(c.variants))
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE tv_channels SET variants = ? WHERE id = ?`, v, c.id.Bytes()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return sources, 0, err
	}
	return sources, len(todo), nil
}
