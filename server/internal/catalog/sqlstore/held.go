package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

// heldQuery goes from the works asked to their ids: a CROSS JOIN keeps that order. Left to choose, SQLite
// read every title of the server and compared each with the whole list: more than 30 s for 400 requests
// and 50,000 films (audit 2026-12).
const heldQuery = `WITH r AS (SELECT value ->> '$.k' AS kind, value ->> '$.x' AS ext, value ->> '$.s' AS season FROM json_each(@refs))
SELECT r.kind, r.ext, r.season, i.id FROM r
CROSS JOIN external_ids x ON x.library_id IN (SELECT unhex(value) FROM json_each(@libs)) AND x.provider = 'tmdb' AND x.external_id = r.ext
JOIN media_items i ON i.id = x.item_id AND i.parent_id IS NULL AND i.kind = r.kind
WHERE (@age >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= @age))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id
              WHERE d.root_id = i.id AND f.presence = 'present'
                AND (r.season < 0 OR EXISTS (SELECT 1 FROM media_items sn WHERE sn.id = d.parent_id AND sn.kind = 'season' AND sn.index_number = r.season)))
ORDER BY i.id IN (SELECT unhex(value) FROM json_each(@hidden)), i.id`

// HeldWorks gives, for each of these works that q's rights open, its item: one shown in the lists first.
func (s *Store) HeldWorks(ctx context.Context, refs []catalog.WorkRef, q catalog.Query) (map[catalog.WorkRef]id.ID, error) {
	type ref struct {
		K string `json:"k"`
		X string `json:"x"`
		S int    `json:"s"`
	}
	list := make([]ref, len(refs))
	for i, r := range refs {
		list[i] = ref{string(r.Kind), r.TMDB, r.Season}
	}
	asked, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, heldQuery,
		sql.Named("refs", string(asked)), sql.Named("libs", libsArg(q.Libraries)), sql.Named("age", q.AgeLimit), sql.Named("hidden", libsArg(q.Hidden)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[catalog.WorkRef]id.ID{}
	for rows.Next() {
		var r catalog.WorkRef
		var kind string
		var item []byte
		if err := rows.Scan(&kind, &r.TMDB, &r.Season, &item); err != nil {
			return nil, err
		}
		r.Kind = catalog.Kind(kind)
		if _, ok := out[r]; ok {
			continue
		}
		if out[r], err = id.FromBytes(item); err != nil {
			return nil, err
		}
	}
	return out, rows.Err()
}
