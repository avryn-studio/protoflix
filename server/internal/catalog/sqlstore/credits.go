package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// bounded keeps what a column holds, on a character boundary.
func bounded(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// replaceCredits sets who made a work and its saga, as a provider says.
func (s *Store) replaceCredits(ctx context.Context, tx *sql.Tx, itemID []byte, source string, credits []metadata.Credit, col *metadata.CollectionRef) error {
	if err := s.q.DeleteItemCredits(ctx, tx, itemID); err != nil {
		return err
	}
	for i, c := range credits {
		name := strings.TrimSpace(c.Name)
		if name == "" || c.ID == "" {
			continue
		}
		person, err := s.q.UpsertPerson(ctx, tx, dbgen.UpsertPersonParams{ID: id.New().Bytes(), Source: source, ExternalID: c.ID,
			Name: bounded(name, 300), PhotoPath: c.PhotoPath})
		if err != nil {
			return err
		}
		if err := s.q.InsertCredit(ctx, tx, dbgen.InsertCreditParams{ItemID: itemID, PersonID: person, Role: c.Role,
			Character: bounded(c.Character, 300), Position: int64(i)}); err != nil {
			return err
		}
	}
	if err := s.q.DeleteItemCollection(ctx, tx, itemID); err != nil {
		return err
	}
	if col == nil || col.ID == "" || strings.TrimSpace(col.Name) == "" {
		return nil
	}
	cid, err := s.q.UpsertCollection(ctx, tx, dbgen.UpsertCollectionParams{ID: id.New().Bytes(), Source: source, ExternalID: col.ID,
		Name: bounded(strings.TrimSpace(col.Name), 300), PosterPath: col.PosterPath, BackdropPath: col.BackdropPath})
	if err != nil {
		return err
	}
	return s.q.InsertItemCollection(ctx, tx, dbgen.InsertItemCollectionParams{ItemID: itemID, CollectionID: cid})
}

// creditWords is what search finds a work by, beyond its titles.
func (s *Store) creditWords(ctx context.Context, tx *sql.Tx, itemID []byte) (string, error) {
	return s.q.ItemCreditWords(ctx, tx, itemID)
}

// Credits of a work, in the provider's order.
func (s *Store) Credits(ctx context.Context, itemID id.ID) ([]catalog.Credit, error) {
	rows, err := s.q.ItemCredits(ctx, s.db.Reader(), itemID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]catalog.Credit, len(rows))
	for i, r := range rows {
		pid, err := id.FromBytes(r.PersonID)
		if err != nil {
			return nil, err
		}
		out[i] = catalog.Credit{PersonID: pid, Name: r.Name, Role: r.Role, Character: r.Character, Source: r.Source, PhotoPath: r.PhotoPath}
	}
	return out, nil
}

// CollectionOf returns the saga of a work, nil for none.
func (s *Store) CollectionOf(ctx context.Context, itemID id.ID) (*catalog.Collection, error) {
	r, err := s.q.ItemCollection(ctx, s.db.Reader(), itemID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cid, err := id.FromBytes(r.ID)
	if err != nil {
		return nil, err
	}
	return &catalog.Collection{ID: cid, Name: r.Name}, nil
}

// Collections lists the sagas with a work within q's rights.
func (s *Store) Collections(ctx context.Context, q catalog.Query) ([]catalog.Collection, error) {
	rows, err := s.q.VisibleCollections(ctx, s.db.Reader(), dbgen.VisibleCollectionsParams{Libs: libsArg(q.Libraries), AgeLimit: q.AgeLimit})
	if err != nil {
		return nil, err
	}
	out := make([]catalog.Collection, len(rows))
	for i, r := range rows {
		cid, err := id.FromBytes(r.ID)
		if err != nil {
			return nil, err
		}
		out[i] = catalog.Collection{ID: cid, Name: r.Name, Source: r.Source, PosterPath: r.PosterPath, BackdropPath: r.BackdropPath, Items: int(r.Items)}
	}
	return out, nil
}

// VisibleCollection returns a saga with a work within q's rights.
func (s *Store) VisibleCollection(ctx context.Context, collectionID id.ID, q catalog.Query) (catalog.Collection, error) {
	list, err := s.Collections(ctx, q)
	if err != nil {
		return catalog.Collection{}, err
	}
	for _, c := range list {
		if c.ID == collectionID {
			return c, nil
		}
	}
	return catalog.Collection{}, catalog.ErrNotFound
}

// PurgeUnusedCredits forgets people and sagas no work refers to any more, and
// what the provider said of the others before the given time.
func (s *Store) PurgeUnusedCredits(ctx context.Context, before time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.q.PurgeUnusedPeople(ctx, tx); err != nil {
			return err
		}
		if err := s.q.PurgeUnusedCollections(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE people SET biography = '', birthday = '', deathday = '', birthplace = '', details_at = NULL
WHERE details_at < ?`, before.UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM collection_parts WHERE collection_id IN (SELECT id FROM collections WHERE parts_at < ?)`, before.UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE collections SET parts_at = NULL WHERE parts_at < ?`, before.UnixMilli())
		return err
	})
}
