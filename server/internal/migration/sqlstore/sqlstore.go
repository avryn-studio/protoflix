// Package sqlstore is the SQLite side of a migration: the catalogue read
// for matching, and the writes of an import.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/migration"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Store implements migration.Store.
type Store struct {
	db  *sqlitedb.DB
	cat *catsqlstore.Store
	now func() time.Time
}

// New returns the store.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, cat: catsqlstore.New(db), now: time.Now} }

func scanID(b []byte) (id.ID, error) { return id.FromBytes(b) }

// Index reads the shared libraries' folders, files, provider IDs and
// episodes. Private libraries (ADR 0018) are never a migration's target.
func (s *Store) Index(ctx context.Context) (migration.Index, error) {
	x := migration.Index{Episodes: map[migration.EpisodeKey]id.ID{}}
	r := s.db.Reader()

	rows, err := r.QueryContext(ctx, `SELECT s.id, s.root_path FROM library_sources s JOIN libraries l ON l.id = s.library_id
		WHERE l.owner_account_id IS NULL AND l.kind IN ('movies', 'series', 'personal')`)
	if err != nil {
		return x, err
	}
	err = each(rows, func() error {
		var b []byte
		var root migration.Root
		if err := rows.Scan(&b, &root.Path); err != nil {
			return err
		}
		var err error
		root.SourceID, err = scanID(b)
		x.RootList = append(x.RootList, root)
		return err
	})
	if err != nil {
		return x, err
	}

	rows, err = r.QueryContext(ctx, `SELECT f.source_id, f.rel_path, f.size_bytes, i.id, i.root_id
		FROM media_files f
		JOIN media_versions v ON v.id = f.version_id
		JOIN editions e ON e.id = v.edition_id
		JOIN media_items i ON i.id = e.item_id
		JOIN libraries l ON l.id = i.library_id
		WHERE f.presence <> 'deleted' AND i.kind IN ('movie', 'episode') AND l.owner_account_id IS NULL`)
	if err != nil {
		return x, err
	}
	err = each(rows, func() error {
		var src, item, root []byte
		var f migration.File
		if err := rows.Scan(&src, &f.RelPath, &f.Size, &item, &root); err != nil {
			return err
		}
		var err1, err2, err3 error
		f.SourceID, err1 = scanID(src)
		f.Item, err2 = scanID(item)
		f.Root, err3 = scanID(root)
		x.Files = append(x.Files, f)
		return firstErr(err1, err2, err3)
	})
	if err != nil {
		return x, err
	}

	rows, err = r.QueryContext(ctx, `SELECT x.provider, x.external_id, i.kind, i.id
		FROM external_ids x JOIN media_items i ON i.id = x.item_id JOIN libraries l ON l.id = i.library_id
		WHERE i.kind IN ('movie', 'series') AND l.owner_account_id IS NULL`)
	if err != nil {
		return x, err
	}
	err = each(rows, func() error {
		var e migration.ExternalID
		var kind string
		var item []byte
		if err := rows.Scan(&e.Provider, &e.Value, &kind, &item); err != nil {
			return err
		}
		e.Kind = migration.ItemKind(kind)
		var err error
		e.Item, err = scanID(item)
		x.IDs = append(x.IDs, e)
		return err
	})
	if err != nil {
		return x, err
	}

	rows, err = r.QueryContext(ctx, `SELECT ep.root_id, s.index_number, ep.index_number, ep.id
		FROM media_items ep JOIN media_items s ON s.id = ep.parent_id
		WHERE ep.kind = 'episode'`)
	if err != nil {
		return x, err
	}
	err = each(rows, func() error {
		var series, ep []byte
		var k migration.EpisodeKey
		if err := rows.Scan(&series, &k.Season, &k.Episode, &ep); err != nil {
			return err
		}
		var err1, err2 error
		k.Series, err1 = scanID(series)
		e, err2 := scanID(ep)
		x.Episodes[k] = e
		return firstErr(err1, err2)
	})
	return x, err
}

// Accounts lists the active accounts.
func (s *Store) Accounts(ctx context.Context) ([]migration.Account, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, display_name, email, role = 'admin' FROM accounts WHERE state = 'active' ORDER BY display_name`)
	if err != nil {
		return nil, err
	}
	var out []migration.Account
	err = each(rows, func() error {
		var b []byte
		var a migration.Account
		if err := rows.Scan(&b, &a.Name, &a.Email, &a.Admin); err != nil {
			return err
		}
		var err error
		a.ID, err = scanID(b)
		out = append(out, a)
		return err
	})
	return out, err
}

// Apply writes one account's states in one transaction. ProtoFlix's own
// state wins when it is as recent or more: a second run changes nothing.
func (s *Store) Apply(ctx context.Context, account id.ID, writes []migration.Write) (migration.Written, error) {
	var w migration.Written
	now := s.now().UnixMilli()
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		w = migration.Written{}
		acc := account.Bytes()
		for _, wr := range writes {
			item := wr.Item.Bytes()
			at := wr.At.UnixMilli()
			if wr.At.IsZero() {
				at = 1 // unknown: older than anything ProtoFlix recorded
			}
			var res sql.Result
			var err error
			switch wr.Kind {
			case migration.WriteProgress:
				done := 0
				if wr.Completed {
					done = 1
				}
				updated := at
				if wr.At.IsZero() {
					updated = now
				}
				res, err = tx.ExecContext(ctx, `INSERT INTO playback_progress (account_id, item_id, position_ms, duration_ms, completed, client_event_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT (account_id, item_id) DO UPDATE
					SET position_ms = excluded.position_ms, duration_ms = excluded.duration_ms, completed = excluded.completed,
					    client_event_at = excluded.client_event_at, updated_at = excluded.updated_at
					WHERE excluded.client_event_at > playback_progress.client_event_at`,
					acc, item, wr.PositionMs, wr.DurationMs, done, at, updated)
			case migration.WriteHistory:
				res, err = tx.ExecContext(ctx, `INSERT INTO watch_history (id, account_id, item_id, watched_at)
					SELECT ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM watch_history WHERE account_id = ? AND item_id = ? AND watched_at = ?)`,
					id.NewAt(wr.At).Bytes(), acc, item, at, acc, item, at)
			case migration.WriteList:
				added := at
				if wr.At.IsZero() {
					added = now
				}
				res, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO account_lists (account_id, item_id, added_at) VALUES (?, ?, ?)`, acc, item, added)
			}
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			switch {
			case n == 0:
				w.Kept++
			case wr.Kind == migration.WriteProgress:
				w.Progress++
			case wr.Kind == migration.WriteHistory:
				w.History++
			default:
				w.List++
			}
		}
		return nil
	})
	return w, err
}

// Lock writes a work's locked values as manual ones, the way an
// administrator's correction does (the shown values and search follow). A
// field ProtoFlix already has a manual value for is kept: a second run, or a
// correction made here, wins over the source.
func (s *Store) Lock(ctx context.Context, item id.ID, values map[string]json.RawMessage) (migration.Written, id.ID, error) {
	var w migration.Written
	var lib id.ID
	var b []byte
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT library_id FROM media_items WHERE id = ?`, item.Bytes()).Scan(&b); err != nil {
		return w, lib, err
	}
	lib, err := scanID(b)
	if err != nil {
		return w, lib, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT field FROM metadata_values WHERE item_id = ? AND source = 'manual'`, item.Bytes())
	if err != nil {
		return w, lib, err
	}
	have := map[string]bool{}
	err = each(rows, func() error {
		var f string
		err := rows.Scan(&f)
		have[f] = true
		return err
	})
	if err != nil {
		return w, lib, err
	}
	todo := map[string]json.RawMessage{}
	for f, v := range values {
		if have[f] {
			w.Kept++
			continue
		}
		todo[f] = v
	}
	if len(todo) == 0 {
		return w, lib, nil
	}
	if err := s.cat.SetManual(ctx, item, todo, s.now().UTC()); err != nil {
		return migration.Written{}, lib, err
	}
	w.Locked = len(todo)
	return w, lib, nil
}

func each(rows *sql.Rows, fn func() error) error {
	defer rows.Close()
	for rows.Next() {
		if err := fn(); err != nil {
			return err
		}
	}
	return rows.Err()
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
