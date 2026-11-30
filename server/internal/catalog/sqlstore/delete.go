package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/platform/id"
)

// MarkFilesDeleted records files removed from the disk: they leave every
// view, as when a scan confirms them gone.
func (s *Store) MarkFilesDeleted(ctx context.Context, files []id.ID, now time.Time) error {
	ms := now.UnixMilli()
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, f := range files {
			if _, err := tx.ExecContext(ctx, `UPDATE media_files SET presence = 'deleted', presence_since = ?, updated_at = ? WHERE id = ?`,
				ms, ms, f.Bytes()); err != nil {
				return err
			}
		}
		return nil
	})
}
