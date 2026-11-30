// Package sqlstore implements the catalogue stores on the embedded SQLite
// database.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// Store is the SQLite catalogue store.
type Store struct {
	db *sqlitedb.DB
	q  *dbgen.Queries
}

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, q: dbgen.New()} }

var (
	_ catalog.IdentifyStore = (*Store)(nil)
	_ catalog.ReadStore     = (*Store)(nil)
)

// ToIdentify lists pending files of a source.
func (s *Store) ToIdentify(ctx context.Context, sourceID id.ID, analysedOnly bool, limit int) ([]catalog.FileRef, error) {
	rows, err := s.q.FilesToIdentify(ctx, s.db.Reader(), dbgen.FilesToIdentifyParams{SourceID: sourceID.Bytes(), AnalysedOnly: b2i(analysedOnly), Lim: int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]catalog.FileRef, len(rows))
	for i, r := range rows {
		fid, err := id.FromBytes(r.ID)
		if err != nil {
			return nil, err
		}
		out[i] = catalog.FileRef{ID: fid, RelPath: r.RelPath, Size: r.SizeBytes, Fingerprint: r.QuickFingerprint}
		_ = json.Unmarshal([]byte(r.Tags), &out[i].Tags) // CHECKed as JSON in the table
	}
	// A file still downloading goes by its download's name (ADR 0048).
	var arriving []id.ID
	for _, f := range out {
		if strings.HasPrefix(f.RelPath, ".protoflix/") {
			arriving = append(arriving, f.ID)
		}
	}
	if len(arriving) > 0 {
		arr, err := s.Arrivals(ctx, arriving)
		if err != nil {
			return nil, err
		}
		for i := range out {
			if a, ok := arr[out[i].ID]; ok {
				out[i].Name, out[i].TMDB = a.Name, a.TMDB
			}
		}
	}
	return out, nil
}

// PendingIdentification counts files left to identify in a source.
func (s *Store) PendingIdentification(ctx context.Context, sourceID id.ID) (int, error) {
	n, err := s.q.CountFilesToIdentify(ctx, s.db.Reader(), sourceID.Bytes())
	return int(n), err
}

// MarkFile records that a file is an extra or could not be identified.
func (s *Store) MarkFile(ctx context.Context, fileID id.ID, state catalog.IdentifyState, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.SetIdentifyState(ctx, tx, dbgen.SetIdentifyStateParams{State: string(state), Now: now.UnixMilli(), ID: fileID.Bytes()})
	})
}

// Link attaches a file to the catalogue in one transaction.
func (s *Store) Link(ctx context.Context, r catalog.LinkRequest) error {
	if len(r.Chain) == 0 {
		return errors.New("catalog store: empty chain")
	}
	now := r.Now.UnixMilli()
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var parent, root []byte
		for i, lvl := range r.Chain {
			itemID, created, err := s.findOrCreate(ctx, tx, r.LibraryID.Bytes(), parent, root, lvl, now)
			if err != nil {
				return fmt.Errorf("catalog store: %s: %w", lvl.Kind, err)
			}
			if i == 0 {
				root = itemID
			} else if created {
				// A new season or episode: ask the provider again for the
				// series, so the newcomer gets its title and image.
				if err := s.q.ResetProviderChecked(ctx, tx, root); err != nil {
					return wrap("reset", err)
				}
			}
			for prov, ext := range lvl.IDs {
				if err := s.q.InsertExternalID(ctx, tx, dbgen.InsertExternalIDParams{ItemID: itemID,
					LibraryID: r.LibraryID.Bytes(), Provider: prov, ExternalID: ext}); err != nil {
					return fmt.Errorf("catalog store: external id: %w", err)
				}
			}
			for _, v := range lvl.Values {
				if err := s.q.UpsertMetadataValue(ctx, tx, dbgen.UpsertMetadataValueParams{ItemID: itemID, Field: v.Field,
					Source: v.Source, Value: string(v.Value), CollectedAt: now}); err != nil {
					return fmt.Errorf("catalog store: metadata %s: %w", v.Field, err)
				}
			}
			if created || len(lvl.Values) > 0 || len(lvl.IDs) > 0 {
				if err := s.resolve(ctx, tx, itemID, lvl.Title, now); err != nil {
					return fmt.Errorf("catalog store: resolve: %w", err)
				}
			}
			parent = itemID
		}

		// Edition, then version: an identical live file already in the
		// edition makes this file a copy of its version.
		editionID, err := s.q.FindEdition(ctx, tx, dbgen.FindEditionParams{ItemID: parent, Label: r.Edition})
		if errors.Is(err, sql.ErrNoRows) {
			editionID = id.New().Bytes()
			err = s.q.InsertEdition(ctx, tx, dbgen.InsertEditionParams{ID: editionID, ItemID: parent, Label: r.Edition, CreatedAt: now})
		}
		if err != nil {
			return fmt.Errorf("catalog store: edition: %w", err)
		}
		var versionID []byte
		if len(r.Fingerprint) > 0 {
			versionID, err = s.q.FindCopyVersion(ctx, tx, dbgen.FindCopyVersionParams{EditionID: editionID,
				SizeBytes: r.Size, Fingerprint: r.Fingerprint, FileID: r.FileID.Bytes()})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if versionID == nil {
			versionID = id.New().Bytes()
			if err := s.q.InsertVersion(ctx, tx, dbgen.InsertVersionParams{ID: versionID, EditionID: editionID, CreatedAt: now}); err != nil {
				return err
			}
		}
		if r.Music != nil {
			if err := s.linkMusic(ctx, tx, r.LibraryID.Bytes(), root, parent, r.Music, now); err != nil {
				return fmt.Errorf("catalog store: music: %w", err)
			}
		}
		return wrap("link", s.q.LinkFile(ctx, tx, dbgen.LinkFileParams{VersionID: versionID, Now: now, ID: r.FileID.Bytes()}))
	})
}

func wrap(step string, err error) error {
	if err != nil {
		return fmt.Errorf("catalog store: %s: %w", step, err)
	}
	return nil
}

// findOrCreate finds the item of a level (by provider id, then key or
// index) or creates it.
func (s *Store) findOrCreate(ctx context.Context, tx *sql.Tx, lib, parent, root []byte, lvl catalog.Level, now int64) ([]byte, bool, error) {
	if parent == nil {
		for _, prov := range []string{"tmdb", "tvdb", "imdb"} {
			ext := lvl.IDs[prov]
			if ext == "" {
				continue
			}
			row, err := s.q.FindItemByExternalID(ctx, tx, dbgen.FindItemByExternalIDParams{LibraryID: lib, Provider: prov, ExternalID: ext})
			if err == nil && row.Kind == string(lvl.Kind) {
				return row.ID, false, nil
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, false, err
			}
		}
		itemID, err := s.q.FindTopItem(ctx, tx, dbgen.FindTopItemParams{LibraryID: lib, Kind: string(lvl.Kind), MatchKey: lvl.Key})
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return itemID, false, err
		}
	} else {
		itemID, err := s.q.FindChildItem(ctx, tx, dbgen.FindChildItemParams{ParentID: parent, IndexNumber: sql.NullInt64{Int64: int64(lvl.Index), Valid: true}})
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return itemID, false, err
		}
	}
	itemID := id.New().Bytes()
	p := dbgen.InsertItemParams{ID: itemID, LibraryID: lib, Kind: string(lvl.Kind), ParentID: parent, RootID: root,
		MatchKey: lvl.Key, Title: lvl.Title, SortTitle: catalog.SortKey(lvl.Title), AddedAt: now, CreatedAt: now, UpdatedAt: now}
	if parent == nil {
		p.RootID = itemID
	} else {
		p.MatchKey = ""
		p.IndexNumber = sql.NullInt64{Int64: int64(lvl.Index), Valid: true}
	}
	if p.Title == "" {
		p.Title = "?"
	}
	return itemID, true, s.q.InsertItem(ctx, tx, p)
}

// resolve recomputes the metadata shown for an item.
func (s *Store) resolve(ctx context.Context, tx *sql.Tx, itemID []byte, fallback string, now int64) error {
	rows, err := s.q.ItemMetadataValues(ctx, tx, itemID)
	if err != nil {
		return err
	}
	vals := make([]catalog.Value, len(rows))
	for i, r := range rows {
		vals[i] = catalog.Value{Field: r.Field, Source: r.Source, Value: json.RawMessage(r.Value), Locked: r.IsLocked == 1,
			CollectedAt: time.UnixMilli(r.CollectedAt)}
	}
	nIDs, err := s.q.CountExternalIDs(ctx, tx, itemID)
	if err != nil {
		return err
	}
	res := catalog.Resolve(vals, fallback, nIDs > 0)
	if res.Title == "" {
		res.Title, res.SortTitle = "?", "?"
	}
	genres, _ := json.Marshal(nonNil(res.Genres))
	if err := s.q.UpdateItemResolved(ctx, tx, dbgen.UpdateItemResolvedParams{Title: res.Title, SortTitle: res.SortTitle,
		OriginalTitle: res.OriginalTitle, Year: nullInt(res.Year), Synopsis: res.Synopsis, AgeMin: nullInt(res.AgeMin),
		Genres: string(genres), MatchState: string(res.State), Now: now, ID: itemID}); err != nil {
		return err
	}
	return s.indexItem(ctx, tx, itemID)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nullInt(p *int) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

// SetManual writes or clears (nil value) manual, locked values of an
// item, then recomputes what is shown.
func (s *Store) SetManual(ctx context.Context, itemID id.ID, values map[string]json.RawMessage, now time.Time) error {
	iid, ms := itemID.Bytes(), now.UnixMilli()
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		it, err := s.q.GetItem(ctx, tx, iid)
		if errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return err
		}
		for field, v := range values {
			if v == nil {
				err = s.q.DeleteManualValue(ctx, tx, dbgen.DeleteManualValueParams{ItemID: iid, Field: field})
			} else {
				err = s.q.UpsertManualValue(ctx, tx, dbgen.UpsertManualValueParams{ItemID: iid, Field: field, Value: string(v), CollectedAt: ms})
			}
			if err != nil {
				return wrap("manual "+field, err)
			}
		}
		return s.resolve(ctx, tx, iid, it.Title, ms)
	})
}

// sortKeyVersion changes when catalog.SortKey changes; stored keys are
// then recomputed once at startup.
const sortKeyVersion = 2

// RefreshSortKeys recomputes the sort keys of every item if they were
// made by an older SortKey (version 1 read "Alien" as "A lien").
func (s *Store) RefreshSortKeys(ctx context.Context) (int, error) {
	const key = "catalog.sort_key_version"
	var cur int
	if row, err := s.q.GetSetting(ctx, s.db.Reader(), key); err == nil {
		_ = json.Unmarshal([]byte(row.Value), &cur)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if cur >= sortKeyVersion {
		return 0, nil
	}
	n := 0
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT m.id, coalesce((SELECT v.value FROM metadata_values v WHERE v.item_id = m.id
			AND v.field = 'sort_title' ORDER BY v.is_locked DESC, CASE v.source WHEN 'manual' THEN 3 WHEN 'nfo' THEN 2 ELSE 1 END DESC LIMIT 1), ''), m.title
			FROM media_items m`)
		if err != nil {
			return err
		}
		type upd struct {
			id  []byte
			key string
		}
		var ups []upd
		for rows.Next() {
			var iid []byte
			var sortRaw, title string
			if err := rows.Scan(&iid, &sortRaw, &title); err != nil {
				rows.Close()
				return err
			}
			k := catalog.SortKey(title)
			var st string
			if sortRaw != "" && json.Unmarshal([]byte(sortRaw), &st) == nil && st != "" {
				k = catalog.SortKey(st)
			}
			ups = append(ups, upd{iid, k})
		}
		rows.Close()
		for _, u := range ups {
			if _, err := tx.ExecContext(ctx, `UPDATE media_items SET sort_title = ? WHERE id = ? AND sort_title <> ?`, u.key, u.id, u.key); err != nil {
				return err
			}
			n++
		}
		return s.q.UpsertSetting(ctx, tx, dbgen.UpsertSettingParams{Key: key, Value: strconv.Itoa(sortKeyVersion), UpdatedAt: time.Now().UnixMilli()})
	})
	return n, err
}
