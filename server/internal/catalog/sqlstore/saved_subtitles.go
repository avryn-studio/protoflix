package sqlstore

import (
	"context"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
)

// GoneFiles tells which of these files the libraries no longer hold: no longer
// known, or deleted before the given time. A file missing for now, as on a disk
// unplugged, is not gone.
func (s *Store) GoneFiles(ctx context.Context, ids []id.ID, deletedBefore time.Time) ([]id.ID, error) {
	var gone []id.ID
	for len(ids) > 0 {
		batch := ids[:min(len(ids), 200)]
		ids = ids[len(batch):]
		args := make([]any, len(batch))
		for i, f := range batch {
			args[i] = f.Bytes()
		}
		rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, presence, presence_since FROM media_files WHERE id IN (?`+
			strings.Repeat(",?", len(batch)-1)+`)`, args...)
		if err != nil {
			return nil, err
		}
		held := map[id.ID]bool{}
		for rows.Next() {
			var raw []byte
			var presence string
			var since int64
			if err := rows.Scan(&raw, &presence, &since); err != nil {
				rows.Close()
				return nil, err
			}
			f, err := id.FromBytes(raw)
			if err != nil {
				continue
			}
			held[f] = presence != "deleted" || !time.UnixMilli(since).Before(deletedBefore)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		for _, f := range batch {
			if !held[f] {
				gone = append(gone, f)
			}
		}
	}
	return gone, nil
}
