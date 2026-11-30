package sqlstore

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

var _ catalog.TrailerStore = (*Store)(nil)

// TrailersOf returns the trailers of a work, in the provider's order.
func (s *Store) TrailersOf(ctx context.Context, itemID id.ID) ([]catalog.Trailer, error) {
	db := s.db.Reader()
	rows, err := db.QueryContext(ctx, `
SELECT x.id, x.kind, x.source, x.name, x.language, x.external_key, x.official, x.position, x.file_id,
       f.presence, f.rel_path, f.mtime, f.size_bytes, ls.root_path, ls.state, a.container, a.duration_ms
FROM media_extras x
LEFT JOIN media_files f ON f.id = x.file_id
LEFT JOIN library_sources ls ON ls.id = f.source_id
LEFT JOIN media_analyses a ON a.file_id = f.id
WHERE x.item_id = ? ORDER BY x.position, x.id`, itemID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.Trailer{}
	for rows.Next() {
		var t catalog.Trailer
		var rid, fid []byte
		var lang, key, presence, rel, root, state, container sql.NullString
		var official int
		var mtime, size, duration sql.NullInt64
		if err := rows.Scan(&rid, &t.Kind, &t.Source, &t.Name, &lang, &key, &official, &t.Position, &fid,
			&presence, &rel, &mtime, &size, &root, &state, &container, &duration); err != nil {
			return nil, err
		}
		if t.ID, err = id.FromBytes(rid); err != nil {
			return nil, err
		}
		if fid != nil {
			if t.FileID, err = id.FromBytes(fid); err != nil {
				return nil, err
			}
		}
		t.ItemID, t.Language, t.YouTube, t.Official = itemID, lang.String, key.String, official == 1
		t.Present, t.RelPath, t.MTime, t.Size = presence.String == "present", rel.String, mtime.Int64, size.Int64
		t.SourceRoot, t.Online, t.Container = root.String, state.String == "online", container.String
		t.Duration = time.Duration(duration.Int64) * time.Millisecond
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Source != catalog.TrailerLocal {
			continue
		}
		streams, err := s.q.StreamsOfFiles(ctx, db, [][]byte{out[i].FileID.Bytes()})
		if err != nil {
			return nil, err
		}
		for _, st := range streams {
			out[i].Streams = append(out[i].Streams, ma.Stream{Index: int(st.StreamIndex), Kind: ma.Kind(st.Kind), Codec: st.Codec, Language: st.Language})
		}
	}
	return out, nil
}

func scanLocalFile(rows *sql.Rows, withRoot bool) (catalog.LocalFile, error) {
	var f catalog.LocalFile
	var fid, sid, rid []byte
	var err error
	dest := []any{&fid, &sid, &f.RelPath}
	if withRoot {
		dest = append(dest, &rid)
	}
	if err = rows.Scan(dest...); err != nil {
		return f, err
	}
	if f.FileID, err = id.FromBytes(fid); err != nil {
		return f, err
	}
	if f.SourceID, err = id.FromBytes(sid); err != nil {
		return f, err
	}
	if withRoot {
		f.RootID, err = id.FromBytes(rid)
	}
	return f, err
}

func localFiles(ctx context.Context, db *sql.DB, libraryID id.ID, withRoot bool, query string) ([]catalog.LocalFile, error) {
	rows, err := db.QueryContext(ctx, query, libraryID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.LocalFile
	for rows.Next() {
		f, err := scanLocalFile(rows, withRoot)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// TrailerFiles returns the extras present in a library, and its works' files.
func (s *Store) TrailerFiles(ctx context.Context, libraryID id.ID) (extras, works []catalog.LocalFile, err error) {
	db := s.db.Reader()
	extras, err = localFiles(ctx, db, libraryID, false, `
SELECT f.id, f.source_id, f.rel_path FROM media_files f JOIN library_sources ls ON ls.id = f.source_id
WHERE ls.library_id = ? AND f.identify_state = 'extra' AND f.presence = 'present'`)
	if err != nil || len(extras) == 0 {
		return nil, nil, err
	}
	works, err = localFiles(ctx, db, libraryID, true, `
SELECT f.id, f.source_id, f.rel_path, i.root_id FROM media_files f
JOIN library_sources ls ON ls.id = f.source_id
JOIN media_versions v ON v.id = f.version_id
JOIN editions e ON e.id = v.edition_id
JOIN media_items i ON i.id = e.item_id
WHERE ls.library_id = ? AND f.presence = 'present'`)
	return extras, works, err
}

// ReplaceLocalTrailers makes links the local trailers of the library. A
// trailer still there keeps its id.
func (s *Store) ReplaceLocalTrailers(ctx context.Context, libraryID id.ID, links []catalog.LocalTrailer, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		marks := make([]string, 0, len(links))
		args := []any{libraryID.Bytes()}
		for _, l := range links {
			marks = append(marks, "?")
			args = append(args, l.FileID.Bytes())
		}
		keep := ""
		if len(marks) > 0 {
			keep = ` AND file_id NOT IN (` + strings.Join(marks, ",") + `)`
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_extras WHERE source = 'local'
  AND item_id IN (SELECT id FROM media_items WHERE library_id = ?)`+keep, args...); err != nil {
			return wrap("old trailers", err)
		}
		for _, l := range links {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO media_extras (id, item_id, kind, source, file_id, name, created_at) VALUES (?, ?, ?, 'local', ?, ?, ?)
ON CONFLICT (file_id) WHERE file_id IS NOT NULL DO UPDATE SET item_id = excluded.item_id, kind = excluded.kind, name = excluded.name`,
				id.NewAt(now).Bytes(), l.ItemID.Bytes(), l.Kind, l.FileID.Bytes(), l.Name, now.UnixMilli()); err != nil {
				return wrap("trailer", err)
			}
		}
		return nil
	})
}

// VideosToAsk lists the works to ask the provider about.
func (s *Store) VideosToAsk(ctx context.Context, libraryID id.ID, provider string, before time.Time, limit int) ([]catalog.VideoRef, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT m.id, m.kind, x.external_id FROM media_items m
JOIN external_ids x ON x.item_id = m.id AND x.provider = ?1
LEFT JOIN media_extras_sync y ON y.item_id = m.id AND y.provider = ?1
WHERE m.library_id = ?2 AND m.parent_id IS NULL AND m.kind IN ('movie', 'series')
  AND (y.item_id IS NULL OR y.external_id <> x.external_id OR y.checked_at < ?3)
ORDER BY m.added_at DESC LIMIT ?4`, provider, libraryID.Bytes(), before.UnixMilli(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.VideoRef{}
	for rows.Next() {
		var rid []byte
		var r catalog.VideoRef
		if err := rows.Scan(&rid, &r.Kind, &r.ExternalID); err != nil {
			return nil, err
		}
		if r.ItemID, err = id.FromBytes(rid); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReplaceVideos replaces what the provider said about a work.
func (s *Store) ReplaceVideos(ctx context.Context, ref catalog.VideoRef, provider string, videos []metadata.Video, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_extras WHERE item_id = ? AND source = 'youtube' AND provider = ?`, ref.ItemID.Bytes(), provider); err != nil {
			return wrap("old videos", err)
		}
		for i, v := range videos {
			var lang any
			if v.Language != "" {
				lang = v.Language
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO media_extras (id, item_id, kind, source, external_key, language, name, official, provider, position, created_at)
VALUES (?, ?, ?, 'youtube', ?, ?, ?, ?, ?, ?, ?)`,
				id.NewAt(now).Bytes(), ref.ItemID.Bytes(), v.Kind, v.Key, lang, v.Name, b2i(v.Official), provider, i, now.UnixMilli()); err != nil {
				return wrap("video", err)
			}
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO media_extras_sync (item_id, provider, external_id, checked_at) VALUES (?, ?, ?, ?)
ON CONFLICT (item_id, provider) DO UPDATE SET external_id = excluded.external_id, checked_at = excluded.checked_at`,
			ref.ItemID.Bytes(), provider, ref.ExternalID, now.UnixMilli())
		return wrap("video check", err)
	})
}
