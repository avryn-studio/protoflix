// Package sqlstore stores module settings in the settings table.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// Store is the SQLite module settings store.
type Store struct {
	db *sqlitedb.DB
	q  *dbgen.Queries
}

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, q: dbgen.New()} }

var _ modules.Store = (*Store)(nil)

// Settings returns settings under prefix.
func (s *Store) Settings(ctx context.Context, prefix string) (map[string]json.RawMessage, error) {
	rows, err := s.q.ListSettingsWithPrefix(ctx, s.db.Reader(), prefix)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(rows))
	for _, r := range rows {
		out[r.Key] = json.RawMessage(r.Value)
	}
	return out, nil
}

// Put writes settings; nil deletes.
func (s *Store) Put(ctx context.Context, values map[string]json.RawMessage, by *id.ID, now time.Time) error {
	var who []byte
	if by != nil {
		who = by.Bytes()
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for k, v := range values {
			var err error
			if v == nil {
				err = s.q.DeleteSetting(ctx, tx, k)
			} else {
				err = s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: k, Value: string(v), UpdatedAt: now.UnixMilli(), UpdatedBy: who})
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
