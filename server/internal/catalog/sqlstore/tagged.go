package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"sort"
	"strings"

	"protoflix/server/internal/platform/id"
)

var reTagKey = regexp.MustCompile(`^[a-z_]{1,40}$`)

// FileWithTags finds a file of a library whose kept tags hold all of want,
// case aside: the song of a YouTube video already there, or the same artist's
// song of the same title (ADR 0051). Of several, the one whose length is
// nearest nearMs (0: any). ms is its length, 0 when unknown; ok is false
// without one.
func (s *Store) FileWithTags(ctx context.Context, libraryID id.ID, want map[string]string, nearMs int64) (sourceID id.ID, rel string, ms int64, ok bool, err error) {
	if len(want) == 0 {
		return id.ID{}, "", 0, false, nil
	}
	keys := make([]string, 0, len(want))
	for k, v := range want {
		if !reTagKey.MatchString(k) || strings.TrimSpace(v) == "" {
			return id.ID{}, "", 0, false, nil
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	q := `SELECT f.source_id, f.rel_path, coalesce(an.duration_ms, 0) FROM media_files f
    JOIN library_sources ls ON ls.id = f.source_id
    LEFT JOIN media_analyses an ON an.file_id = f.id
WHERE ls.library_id = ? AND f.presence <> 'deleted'`
	args := []any{libraryID.Bytes()}
	for _, k := range keys {
		q += ` AND lower(trim(json_extract(f.tags, ?))) = lower(trim(?))`
		args = append(args, "$."+k, want[k])
	}
	q += ` ORDER BY f.presence <> 'present', abs(coalesce(an.duration_ms, 0) - ?) LIMIT 1`
	args = append(args, nearMs)
	var raw []byte
	err = s.db.Reader().QueryRowContext(ctx, q, args...).Scan(&raw, &rel, &ms)
	if errors.Is(err, sql.ErrNoRows) {
		return id.ID{}, "", 0, false, nil
	}
	if err != nil {
		return id.ID{}, "", 0, false, err
	}
	if sourceID, err = id.FromBytes(raw); err != nil {
		return id.ID{}, "", 0, false, err
	}
	return sourceID, rel, ms, true, nil
}

// YouTubeVideos lists the YouTube videos of the songs of some libraries (their
// "youtube" tag), the newest first, at most limit.
func (s *Store) YouTubeVideos(ctx context.Context, libs []id.ID, limit int) ([]string, error) {
	if len(libs) == 0 {
		return nil, nil
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT DISTINCT json_extract(f.tags, '$.youtube') FROM media_files f
    JOIN library_sources ls ON ls.id = f.source_id
WHERE ls.library_id IN (SELECT unhex(value) FROM json_each(?)) AND f.presence = 'present'
  AND json_extract(f.tags, '$.youtube') IS NOT NULL
ORDER BY f.first_seen_at DESC LIMIT ?`, libsJSON(libs), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
