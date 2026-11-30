package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

var _ catalog.PlaylistStore = (*Store)(nil)

// owned checks that a playlist is the account's, within the transaction.
func owned(ctx context.Context, tx *sql.Tx, account, playlistID id.ID) error {
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM playlists WHERE id = ? AND account_id = ?`, playlistID.Bytes(), account.Bytes()).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.ErrNotFound
	}
	return err
}

func touch(ctx context.Context, tx *sql.Tx, playlistID id.ID, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE playlists SET updated_at = ? WHERE id = ?`, now.UnixMilli(), playlistID.Bytes())
	return err
}

// CreatePlaylist records a playlist, unless the account has too many.
func (s *Store) CreatePlaylist(ctx context.Context, account id.ID, r catalog.PlaylistRow, limit int) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM playlists WHERE account_id = ?`, account.Bytes()).Scan(&n); err != nil {
			return err
		}
		if n >= limit {
			return catalog.ErrPlaylistFull
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO playlists (id, account_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			r.ID.Bytes(), account.Bytes(), r.Name, r.CreatedAt.UnixMilli(), r.UpdatedAt.UnixMilli())
		return err
	})
}

func scanPlaylist(sc interface{ Scan(...any) error }) (catalog.PlaylistRow, error) {
	var r catalog.PlaylistRow
	var pid []byte
	var created, updated int64
	if err := sc.Scan(&pid, &r.Name, &created, &updated); err != nil {
		return r, err
	}
	var err error
	r.ID, err = id.FromBytes(pid)
	r.CreatedAt, r.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return r, err
}

// Playlists lists an account's.
func (s *Store) Playlists(ctx context.Context, account id.ID) ([]catalog.PlaylistRow, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, name, created_at, updated_at FROM playlists WHERE account_id = ? ORDER BY updated_at DESC, id`, account.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.PlaylistRow{}
	for rows.Next() {
		r, err := scanPlaylist(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Playlist returns one of an account's.
func (s *Store) Playlist(ctx context.Context, account, playlistID id.ID) (catalog.PlaylistRow, error) {
	r, err := scanPlaylist(s.db.Reader().QueryRowContext(ctx, `SELECT id, name, created_at, updated_at FROM playlists WHERE id = ? AND account_id = ?`, playlistID.Bytes(), account.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return r, catalog.ErrNotFound
	}
	return r, err
}

func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

// RenamePlaylist renames one of an account's.
func (s *Store) RenamePlaylist(ctx context.Context, account, playlistID id.ID, name string, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE playlists SET name = ?, updated_at = ? WHERE id = ? AND account_id = ?`, name, now.UnixMilli(), playlistID.Bytes(), account.Bytes())
		return oneRow(res, err)
	})
}

// DeletePlaylist deletes one of an account's.
func (s *Store) DeletePlaylist(ctx context.Context, account, playlistID id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM playlists WHERE id = ? AND account_id = ?`, playlistID.Bytes(), account.Bytes())
		return oneRow(res, err)
	})
}

// PlaylistEntries returns the places of a playlist, in order.
func (s *Store) PlaylistEntries(ctx context.Context, account, playlistID id.ID) ([]catalog.PlaylistEntry, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT e.id, e.track_id FROM playlist_entries e JOIN playlists p ON p.id = e.playlist_id
WHERE e.playlist_id = ? AND p.account_id = ? ORDER BY e.position, e.id`, playlistID.Bytes(), account.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.PlaylistEntry{}
	for rows.Next() {
		var eid, tid []byte
		if err := rows.Scan(&eid, &tid); err != nil {
			return nil, err
		}
		var e catalog.PlaylistEntry
		if e.ID, err = id.FromBytes(eid); err != nil {
			return nil, err
		}
		if e.TrackID, err = id.FromBytes(tid); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddPlaylistEntries adds places at the end, unless the list would grow too long.
func (s *Store) AddPlaylistEntries(ctx context.Context, account, playlistID id.ID, entries []catalog.PlaylistEntry, limit int, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := owned(ctx, tx, account, playlistID); err != nil {
			return err
		}
		var n, last int
		if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(max(position), 0) FROM playlist_entries WHERE playlist_id = ?`, playlistID.Bytes()).Scan(&n, &last); err != nil {
			return err
		}
		if n+len(entries) > limit {
			return catalog.ErrPlaylistFull
		}
		for i, e := range entries {
			if _, err := tx.ExecContext(ctx, `INSERT INTO playlist_entries (id, playlist_id, track_id, position, added_at) VALUES (?, ?, ?, ?, ?)`,
				e.ID.Bytes(), playlistID.Bytes(), e.TrackID.Bytes(), last+i+1, now.UnixMilli()); err != nil {
				return err
			}
		}
		return touch(ctx, tx, playlistID, now)
	})
}

// RemovePlaylistEntry removes one place.
func (s *Store) RemovePlaylistEntry(ctx context.Context, account, playlistID, entryID id.ID, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := owned(ctx, tx, account, playlistID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM playlist_entries WHERE id = ? AND playlist_id = ?`, entryID.Bytes(), playlistID.Bytes())
		if err := oneRow(res, err); err != nil {
			return err
		}
		return touch(ctx, tx, playlistID, now)
	})
}

// OrderPlaylist puts these entries first, in this order; the others follow.
func (s *Store) OrderPlaylist(ctx context.Context, account, playlistID id.ID, entries []id.ID, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := owned(ctx, tx, account, playlistID); err != nil {
			return err
		}
		// The others first go past the end, so that they stay after.
		if _, err := tx.ExecContext(ctx, `UPDATE playlist_entries SET position = position + ? WHERE playlist_id = ?`, len(entries)+1, playlistID.Bytes()); err != nil {
			return err
		}
		for i, e := range entries {
			res, err := tx.ExecContext(ctx, `UPDATE playlist_entries SET position = ? WHERE id = ? AND playlist_id = ?`, i+1, e.Bytes(), playlistID.Bytes())
			if err := oneRow(res, err); err != nil {
				return err
			}
		}
		return touch(ctx, tx, playlistID, now)
	})
}

// TracksByID returns those of the tracks within q's rights. A track held in
// several formats comes once, by a file present and the richest.
func (s *Store) TracksByID(ctx context.Context, q catalog.MusicQuery, tracks []id.ID) (map[id.ID]catalog.PlaylistTrack, error) {
	out := map[id.ID]catalog.PlaylistTrack{}
	if len(tracks) == 0 {
		return out, nil
	}
	args := append(rightsArgs(q), libsJSON(tracks))
	rows, err := s.db.Reader().QueryContext(ctx, trackSelect+`
JOIN media_items i ON i.id = t.parent_id
WHERE `+albumRights+` AND t.kind = 'track' AND t.id IN (SELECT unhex(value) FROM json_each(?))
ORDER BY t.id, f.presence = 'present' DESC, coalesce(an.bit_rate, 0) DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("playlist tracks: %w", err)
	}
	defer rows.Close()
	albums := map[id.ID]string{}
	for rows.Next() {
		t, err := scanTrack(rows)
		if err != nil {
			return nil, err
		}
		if _, seen := out[t.ID]; !seen {
			out[t.ID] = catalog.PlaylistTrack{Track: t}
			albums[t.AlbumID] = ""
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for a := range albums {
		var title string
		if err := s.db.Reader().QueryRowContext(ctx, `SELECT title FROM media_items WHERE id = ?`, a.Bytes()).Scan(&title); err != nil {
			return nil, err
		}
		albums[a] = title
	}
	for k, v := range out {
		v.AlbumTitle = albums[v.Track.AlbumID]
		out[k] = v
	}
	return out, nil
}
