package sqlstore

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb/dbgen"
)

func libsJSON(libs []id.ID) string {
	hexes := make([]string, len(libs))
	for i, l := range libs {
		hexes[i] = hex.EncodeToString(l.Bytes())
	}
	b, _ := json.Marshal(hexes)
	return string(b)
}

func season(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

// AddToList adds a work to an account's list.
func (s *Store) AddToList(ctx context.Context, account, item id.ID, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.AddToAccountList(ctx, tx, dbgen.AddToAccountListParams{AccountID: account.Bytes(), ItemID: item.Bytes(), AddedAt: now.UnixMilli()})
	})
}

// RemoveFromList removes a work from an account's list.
func (s *Store) RemoveFromList(ctx context.Context, account, item id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.RemoveFromAccountList(ctx, tx, dbgen.RemoveFromAccountListParams{AccountID: account.Bytes(), ItemID: item.Bytes()})
	})
}

// ListOf returns a page of an account's list.
func (s *Store) ListOf(ctx context.Context, account id.ID, q catalog.Query) ([]catalog.Item, string, error) {
	c, err := decodeCursor(q.Cursor, "list")
	if err != nil {
		return nil, "", err
	}
	p := dbgen.AccountListItemsParams{AccountID: account.Bytes(), Libs: libsJSON(q.Libraries), AgeLimit: q.AgeLimit, Lim: int64(q.Limit + 1)}
	if c != nil {
		p.AfterAdded, p.AfterID = c.Int, c.After
	}
	rows, err := s.q.AccountListItems(ctx, s.db.Reader(), p)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
		last := rows[len(rows)-1]
		next = encodeCursor(cursor{Sort: "list", Int: last.AddedAt, After: last.MediaItem.ID})
	}
	out := make([]catalog.Item, len(rows))
	for i, r := range rows {
		if out[i], err = toItem(r.MediaItem); err != nil {
			return nil, "", err
		}
	}
	return out, next, nil
}

// ResumePoints returns an account's unfinished works, the latest first.
func (s *Store) ResumePoints(ctx context.Context, account id.ID, q catalog.Query) ([]catalog.PersonalRow, error) {
	rows, err := s.q.ResumePoints(ctx, s.db.Reader(), dbgen.ResumePointsParams{AccountID: account.Bytes(), Libs: libsJSON(q.Libraries),
		AgeLimit: q.AgeLimit, Lim: int64(q.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]catalog.PersonalRow, len(rows))
	for i, r := range rows {
		it, err := toItem(r.MediaItem)
		if err != nil {
			return nil, err
		}
		out[i] = catalog.PersonalRow{Item: it, RootTitle: r.RootTitle, Season: season(r.SeasonNumber), At: time.UnixMilli(r.UpdatedAt).UTC(),
			PositionMs: r.PositionMs, DurationMs: r.DurationMs, Completed: r.Completed == 1}
	}
	return out, nil
}

// NextEpisode returns the episode to watch after a given one, if any.
func (s *Store) NextEpisode(ctx context.Context, account, root id.ID, seasonNumber, episode int) (catalog.PersonalRow, bool, error) {
	rows, err := s.q.NextEpisode(ctx, s.db.Reader(), dbgen.NextEpisodeParams{AccountID: account.Bytes(), RootID: root.Bytes(),
		Season: sql.NullInt64{Int64: int64(seasonNumber), Valid: true}, Episode: sql.NullInt64{Int64: int64(episode), Valid: true}})
	if err != nil || len(rows) == 0 {
		return catalog.PersonalRow{}, false, err
	}
	r := rows[0]
	it, err := toItem(r.MediaItem)
	if err != nil {
		return catalog.PersonalRow{}, false, err
	}
	return catalog.PersonalRow{Item: it, Season: season(r.SeasonNumber), PositionMs: r.PositionMs, DurationMs: r.DurationMs}, true, nil
}

// HistoryOf returns a page of an account's history.
func (s *Store) HistoryOf(ctx context.Context, account id.ID, q catalog.Query) ([]catalog.PersonalRow, string, error) {
	c, err := decodeCursor(q.Cursor, "history")
	if err != nil {
		return nil, "", err
	}
	p := dbgen.WatchHistoryItemsParams{AccountID: account.Bytes(), Libs: libsJSON(q.Libraries), AgeLimit: q.AgeLimit, Lim: int64(q.Limit + 1)}
	if c != nil {
		p.AfterWatched, p.AfterID = c.Int, c.After
	}
	rows, err := s.q.WatchHistoryItems(ctx, s.db.Reader(), p)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
		last := rows[len(rows)-1]
		next = encodeCursor(cursor{Sort: "history", Int: last.WatchedAt, After: last.HistoryID})
	}
	out := make([]catalog.PersonalRow, len(rows))
	for i, r := range rows {
		it, err := toItem(r.MediaItem)
		if err != nil {
			return nil, "", err
		}
		out[i] = catalog.PersonalRow{Item: it, RootTitle: r.RootTitle, Season: season(r.SeasonNumber), At: time.UnixMilli(r.WatchedAt).UTC()}
		out[i].EntryID, err = id.FromBytes(r.HistoryID)
		if err != nil {
			return nil, "", err
		}
	}
	return out, next, nil
}

// RemoveFromHistory deletes one entry of an account's history.
func (s *Store) RemoveFromHistory(ctx context.Context, account, entryID id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		item, err := s.q.DeleteWatchHistoryEntry(ctx, tx, dbgen.DeleteWatchHistoryEntryParams{ID: entryID.Bytes(), AccountID: account.Bytes()})
		if errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := s.q.ClearProgressOfItem(ctx, tx, dbgen.ClearProgressOfItemParams{AccountID: account.Bytes(), ItemID: item}); err != nil {
			return err
		}
		return s.q.ClearEndedSessionsOfItemIfUnwatched(ctx, tx, dbgen.ClearEndedSessionsOfItemIfUnwatchedParams{AccountID: account.Bytes(), ItemID: item})
	})
}

// ClearHistory erases an account's history, its music listening included:
// what the player was told it played (music_plays, ADR 0057), from which the
// radio draws the account's tastes. Likes and « Pas ce titre » are choices,
// not history: they stay.
func (s *Store) ClearHistory(ctx context.Context, account id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.q.ClearProgressOfWatched(ctx, tx, account.Bytes()); err != nil {
			return err
		}
		if err := s.q.ClearWatchHistory(ctx, tx, account.Bytes()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM music_plays WHERE account_id = ?`, account.Bytes()); err != nil {
			return err
		}
		return s.q.ClearEndedSessionsOfAccount(ctx, tx, account.Bytes())
	})
}
