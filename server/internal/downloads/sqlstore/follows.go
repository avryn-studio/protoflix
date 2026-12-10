package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/platform/id"
)

var _ downloads.FollowStore = (*Store)(nil)

// Follows lists an account's followed playlists, or everyone's with nil.
func (s *Store) Follows(ctx context.Context, account *id.ID) ([]downloads.FollowRow, error) {
	q := `SELECT account_id, page_id, title, image, created_at, synced_at, added, waiting, error FROM ytmusic_follows`
	var args []any
	if account != nil {
		q += ` WHERE account_id = ?`
		args = append(args, account.Bytes())
	}
	rows, err := s.db.Reader().QueryContext(ctx, q+` ORDER BY created_at, page_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []downloads.FollowRow
	for rows.Next() {
		var (
			r       downloads.FollowRow
			acc     []byte
			created int64
			synced  sql.NullInt64
		)
		if err := rows.Scan(&acc, &r.PageID, &r.Title, &r.Image, &created, &synced, &r.Added, &r.Waiting, &r.Error); err != nil {
			return nil, err
		}
		if r.Account, err = id.FromBytes(acc); err != nil {
			return nil, err
		}
		r.Since = tm(created)
		if synced.Valid {
			t := tm(synced.Int64)
			r.SyncedAt = &t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutFollow adds or updates a follow.
func (s *Store) PutFollow(ctx context.Context, r downloads.FollowRow) error {
	_, err := s.db.Writer().ExecContext(ctx, `INSERT INTO ytmusic_follows (account_id, page_id, title, image, created_at, synced_at, added, waiting, error)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT (account_id, page_id) DO UPDATE SET title = excluded.title, image = excluded.image,
			synced_at = excluded.synced_at, added = excluded.added, waiting = excluded.waiting, error = excluded.error`,
		r.Account.Bytes(), r.PageID, r.Title, r.Image, ms(r.Since), nms(r.SyncedAt), r.Added, r.Waiting, r.Error)
	return err
}

// DeleteFollow stops a follow, with the songs it asked for.
func (s *Store) DeleteFollow(ctx context.Context, account id.ID, page string) error {
	_, err := s.db.Writer().ExecContext(ctx, `DELETE FROM ytmusic_follows WHERE account_id = ? AND page_id = ?`, account.Bytes(), page)
	return err
}

// SeenVideos are the songs of a follow already asked for.
func (s *Store) SeenVideos(ctx context.Context, account id.ID, page string) (map[string]bool, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT video_id FROM ytmusic_follow_seen WHERE account_id = ? AND page_id = ?`, account.Bytes(), page)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = true
	}
	return out, rows.Err()
}

// MarkSeen notes a song of a follow as asked for.
func (s *Store) MarkSeen(ctx context.Context, account id.ID, page, video string, at time.Time) error {
	_, err := s.db.Writer().ExecContext(ctx, `INSERT OR IGNORE INTO ytmusic_follow_seen (account_id, page_id, video_id, asked_at) VALUES (?,?,?,?)`,
		account.Bytes(), page, video, ms(at))
	return err
}

// AskedSince counts the songs asked for an account's follows since then.
func (s *Store) AskedSince(ctx context.Context, account id.ID, since time.Time) (int, error) {
	var n int
	err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM ytmusic_follow_seen WHERE account_id = ? AND asked_at >= ?`, account.Bytes(), ms(since)).Scan(&n)
	return n, err
}
