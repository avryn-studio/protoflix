package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// visibleWork: a top-level work i within the rights ?libs and ?age, with a
// file still there.
const visibleWork = `i.library_id IN (SELECT unhex(value) FROM json_each(@libs))
  AND (@age >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= @age))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))`

func msTime(ms sql.NullInt64) *time.Time {
	if !ms.Valid {
		return nil
	}
	t := time.UnixMilli(ms.Int64).UTC()
	return &t
}

// VisiblePerson returns a person credited on a work within q's rights.
func (s *Store) VisiblePerson(ctx context.Context, personID id.ID, q catalog.Query) (catalog.Person, error) {
	p := catalog.Person{ID: personID}
	var at sql.NullInt64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT p.name, p.source, p.external_id, p.photo_path, p.biography, p.birthday,
    p.deathday, p.birthplace, p.details_at
FROM people p WHERE p.id = @id AND EXISTS (
  SELECT 1 FROM item_credits c JOIN media_items i ON i.id = c.item_id WHERE c.person_id = p.id AND `+visibleWork+`)`,
		sql.Named("id", personID.Bytes()), sql.Named("libs", libsArg(q.Libraries)), sql.Named("age", q.AgeLimit)).Scan(
		&p.Name, &p.Source, &p.ExternalID, &p.PhotoPath, &p.Biography, &p.Birthday, &p.Deathday, &p.Birthplace, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.Person{}, catalog.ErrNotFound
	}
	p.DetailsAt = msTime(at)
	return p, err
}

// SearchPeople finds people by name, credited on a work within q's rights:
// whole words first (the last one a prefix), then a fragment of the name
// from 3 characters ("ohans" finds Johansson); the one with the most works
// first within each.
func (s *Store) SearchPeople(ctx context.Context, q catalog.Query, text string, limit int) ([]catalog.Person, error) {
	words, tri := ftsQuery(text), trigramQuery(text)
	if words == "" && tri == "" {
		return nil, nil
	}
	rows, err := s.db.Reader().QueryContext(ctx, `WITH byWords AS MATERIALIZED (
  SELECT person_id, rank FROM people_words WHERE @words IS NOT NULL AND people_words MATCH @words ORDER BY rank LIMIT 200),
byFragment AS MATERIALIZED (
  SELECT person_id FROM people_trigrams WHERE @tri IS NOT NULL AND people_trigrams MATCH @tri LIMIT 200),
found AS (SELECT person_id, min(grp) AS grp, min(rank) AS rank FROM (
    SELECT person_id, 0 AS grp, rank FROM byWords UNION ALL SELECT person_id, 1 AS grp, 0 AS rank FROM byFragment)
  GROUP BY person_id),
works AS (SELECT f.person_id, f.grp, f.rank, count(DISTINCT i.id) AS n
  FROM found f JOIN item_credits c ON c.person_id = f.person_id JOIN media_items i ON i.id = c.item_id
  WHERE `+visibleWork+` GROUP BY f.person_id)
SELECT p.id, p.name, p.source, p.photo_path, w.n FROM works w JOIN people p ON p.id = w.person_id
ORDER BY w.grp, w.n DESC, w.rank, p.name, p.id LIMIT @limit`,
		sql.Named("words", narg(words)), sql.Named("tri", narg(tri)), sql.Named("libs", libsArg(q.Libraries)), sql.Named("age", q.AgeLimit), sql.Named("limit", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.Person
	for rows.Next() {
		var raw []byte
		var p catalog.Person
		if err := rows.Scan(&raw, &p.Name, &p.Source, &p.PhotoPath, &p.Works); err != nil {
			return nil, err
		}
		if p.ID, err = id.FromBytes(raw); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PersonCredits lists what a person did on each work within q's rights.
func (s *Store) PersonCredits(ctx context.Context, personID id.ID, q catalog.Query) ([]catalog.PersonCredit, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT c.item_id, c.role, c.character FROM item_credits c
JOIN media_items i ON i.id = c.item_id
WHERE c.person_id = @id AND `+visibleWork+`
ORDER BY c.item_id, CASE c.role WHEN 'creator' THEN 0 WHEN 'director' THEN 1 WHEN 'writer' THEN 2 ELSE 3 END`,
		sql.Named("id", personID.Bytes()), sql.Named("libs", libsArg(q.Libraries)), sql.Named("age", q.AgeLimit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.PersonCredit
	for rows.Next() {
		var raw []byte
		var c catalog.PersonCredit
		if err := rows.Scan(&raw, &c.Role, &c.Character); err != nil {
			return nil, err
		}
		if c.ItemID, err = id.FromBytes(raw); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetPersonDetails keeps what the provider says of a person; nil: it knows
// nothing more, asked all the same.
func (s *Store) SetPersonDetails(ctx context.Context, personID id.ID, d *metadata.PersonDetails, now time.Time) error {
	if d == nil {
		_, err := s.db.Writer().ExecContext(ctx, `UPDATE people SET details_at = ? WHERE id = ?`, now.UnixMilli(), personID.Bytes())
		return err
	}
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE people SET biography = ?, birthday = ?, deathday = ?, birthplace = ?, details_at = ?
WHERE id = ?`, bounded(d.Biography, 20000), d.Birthday, d.Deathday, bounded(d.Birthplace, 300), now.UnixMilli(), personID.Bytes())
	return err
}

// SagaInfo says how the provider knows a saga, and when its works were asked.
func (s *Store) SagaInfo(ctx context.Context, collectionID id.ID) (string, *time.Time, error) {
	var ext string
	var at sql.NullInt64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT external_id, parts_at FROM collections WHERE id = ?`, collectionID.Bytes()).Scan(&ext, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, catalog.ErrNotFound
	}
	return ext, msTime(at), err
}

// SetSagaParts replaces the works the provider lists in a saga; nil: asked,
// it knows none.
func (s *Store) SetSagaParts(ctx context.Context, collectionID id.ID, parts []metadata.SagaPart, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM collection_parts WHERE collection_id = ?`, collectionID.Bytes()); err != nil {
			return err
		}
		for i, p := range parts {
			if i >= 100 { // a saga, not a catalogue
				break
			}
			var year any
			if p.Year > 0 {
				year = p.Year
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO collection_parts (collection_id, external_id, title, year, poster_path, position)
VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, collectionID.Bytes(), p.ID, bounded(p.Title, 300), year, p.PosterPath, i); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE collections SET parts_at = ? WHERE id = ?`, now.UnixMilli(), collectionID.Bytes())
		return err
	})
}

// SagaParts lists a saga's works at the provider, with the work held for
// each within q's rights: one shown in the lists first.
func (s *Store) SagaParts(ctx context.Context, collectionID id.ID, q catalog.Query) ([]catalog.SagaPart, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT cp.external_id, cp.title, cp.year, cp.poster_path,
  (SELECT i.id FROM external_ids x JOIN media_items i ON i.id = x.item_id AND i.parent_id IS NULL AND i.kind = 'movie'
   WHERE x.library_id IN (SELECT unhex(value) FROM json_each(@libs)) AND x.provider = col.provider AND x.external_id = cp.external_id AND `+visibleWork+`
   ORDER BY i.id IN (SELECT unhex(value) FROM json_each(@hidden)), i.id LIMIT 1)
FROM collection_parts cp JOIN (SELECT id, CASE WHEN source LIKE 'provider:%' THEN substr(source, 10) ELSE source END AS provider
  FROM collections) col ON col.id = cp.collection_id
WHERE cp.collection_id = @id ORDER BY cp.position`,
		sql.Named("id", collectionID.Bytes()), sql.Named("libs", libsArg(q.Libraries)), sql.Named("age", q.AgeLimit),
		sql.Named("hidden", libsArg(q.Hidden)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.SagaPart
	for rows.Next() {
		var p catalog.SagaPart
		var year sql.NullInt64
		var item []byte
		if err := rows.Scan(&p.ExternalID, &p.Title, &year, &p.PosterPath, &item); err != nil {
			return nil, err
		}
		p.Year = int(year.Int64)
		if item != nil {
			it, err := id.FromBytes(item)
			if err != nil {
				return nil, err
			}
			p.ItemID = &it
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
