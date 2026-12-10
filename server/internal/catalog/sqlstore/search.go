package sqlstore

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// The FTS5 tables are written and queried by hand: sqlc does not
// understand MATCH and virtual tables (ADR 0015).

// indexItem refreshes the search entries of a top-level item.
func (s *Store) indexItem(ctx context.Context, tx *sql.Tx, itemID []byte) error {
	it, err := s.q.GetItem(ctx, tx, itemID)
	if err != nil {
		return err
	}
	if it.ParentID != nil || it.Kind == string(catalog.Album) {
		return nil // music has its own search (ADR 0025)
	}
	var genres []string
	_ = json.Unmarshal([]byte(it.Genres), &genres)
	// By the work's number, not its id: the id is not indexed in the full-text tables (audit V1, 13.1).
	for _, q := range []string{sqlitedb.SearchForgetWords, sqlitedb.SearchForgetTrigrams, sqlitedb.SearchKey} {
		if _, err := tx.ExecContext(ctx, q, itemID); err != nil {
			return err
		}
	}
	credits, err := s.creditWords(ctx, tx, itemID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlitedb.SearchWords, itemID, it.Title, it.OriginalTitle, strings.Join(genres, " "), credits); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, sqlitedb.SearchTrigrams, itemID, it.Title+" "+it.OriginalTitle)
	return err
}

// ftsQuery turns user input into a safe FTS5 query: every word must
// match, the last one as a prefix ("dun par" finds "Dune: Part Two").
// Quotes make every token a string, so FTS5 operators cannot be injected.
func ftsQuery(q string) string {
	words := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return ""
	}
	if len(words) > 12 {
		words = words[:12]
	}
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = `"` + w + `"`
		if i == len(words)-1 {
			parts[i] += "*"
		}
	}
	return strings.Join(parts, " ")
}

// trigramQuery searches a fragment of at least 3 characters anywhere.
func trigramQuery(q string) string {
	q = strings.TrimSpace(q)
	if len([]rune(q)) < 3 {
		return ""
	}
	return `"` + strings.ReplaceAll(q, `"`, `""`) + `"`
}

// Hit sources: words ranked by bm25 (title weighs most), then fragments.
const (
	wordHits    = `SELECT item_id, 0 AS grp, bm25(search_words, 0, 10.0, 5.0, 1.0, 2.0) AS rank FROM search_words WHERE search_words MATCH ?1`
	trigramHits = `SELECT item_id, 1 AS grp, 0 AS rank FROM search_trigrams WHERE search_trigrams MATCH ?2`
)

const searchSQL = `
WITH hits AS MATERIALIZED (%s),
best AS (SELECT item_id, min(grp) AS grp, min(rank) AS rank FROM hits GROUP BY item_id)
SELECT i.id, i.library_id, i.kind, i.parent_id, i.root_id, i.index_number, i.match_key, i.title, i.sort_title,
       i.original_title, i.year, i.synopsis, i.age_min, i.genres, i.match_state, i.added_at, i.created_at, i.updated_at
FROM best b JOIN media_items i ON i.id = b.item_id
WHERE i.library_id IN (SELECT unhex(value) FROM json_each(?3))
  AND (?4 >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= ?4))
  AND i.root_id NOT IN (SELECT unhex(value) FROM json_each(?7))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY b.grp, b.rank, i.sort_title, i.id
LIMIT ?5 OFFSET ?6`

// Search finds top-level items visible with the query's rights.
func (s *Store) Search(ctx context.Context, q catalog.Query, text string, offset int) ([]catalog.Item, bool, error) {
	words, tri := ftsQuery(text), trigramQuery(text)
	if words == "" && tri == "" {
		return nil, false, nil
	}
	var parts []string
	if words != "" {
		parts = append(parts, wordHits)
	}
	if tri != "" {
		parts = append(parts, trigramHits)
	}
	query := fmt.Sprintf(searchSQL, strings.Join(parts, " UNION ALL "))
	hexes := make([]string, len(q.Libraries))
	for i, l := range q.Libraries {
		hexes[i] = hex.EncodeToString(l.Bytes())
	}
	libs, _ := json.Marshal(hexes)
	rows, err := s.db.Reader().QueryContext(ctx, query, words, tri, string(libs), q.AgeLimit, q.Limit+1, offset, libsArg(q.Hidden))
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var list []dbgen.MediaItem
	for rows.Next() {
		var i dbgen.MediaItem
		if err := rows.Scan(&i.ID, &i.LibraryID, &i.Kind, &i.ParentID, &i.RootID, &i.IndexNumber, &i.MatchKey, &i.Title,
			&i.SortTitle, &i.OriginalTitle, &i.Year, &i.Synopsis, &i.AgeMin, &i.Genres, &i.MatchState, &i.AddedAt,
			&i.CreatedAt, &i.UpdatedAt); err != nil {
			return nil, false, err
		}
		list = append(list, i)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(list) > q.Limit
	if more {
		list = list[:q.Limit]
	}
	items, err := toItems(list)
	return items, more, err
}

// genreRowsAtMost bounds the works read to count a search's genres.
const genreRowsAtMost = 5000

// SearchGenres lists the kind and genres of the top-level works within q's
// rights whose genres hold every word of text, the last one a prefix.
func (s *Store) SearchGenres(ctx context.Context, q catalog.Query, text string) ([]catalog.GenreRow, error) {
	words := ftsQuery(text)
	if words == "" {
		return nil, nil
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT i.kind, i.genres FROM search_words sw JOIN media_items i ON i.id = sw.item_id
WHERE search_words MATCH @match AND i.parent_id IS NULL
  AND i.id NOT IN (SELECT unhex(value) FROM json_each(@hidden))
  AND `+visibleWork+`
LIMIT @limit`,
		sql.Named("match", "genres : ("+words+")"), sql.Named("hidden", libsArg(q.Hidden)), sql.Named("libs", libsArg(q.Libraries)),
		sql.Named("age", q.AgeLimit), sql.Named("limit", genreRowsAtMost))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.GenreRow
	for rows.Next() {
		var kind, genres string
		if err := rows.Scan(&kind, &genres); err != nil {
			return nil, err
		}
		r := catalog.GenreRow{Kind: catalog.Kind(kind)}
		if err := json.Unmarshal([]byte(genres), &r.Genres); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
