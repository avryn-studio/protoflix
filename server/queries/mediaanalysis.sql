-- name: FilesToAnalyse :many
-- Present files analysed by an older parser (or never), oldest first.
SELECT id, rel_path, size_bytes, mtime FROM media_files
WHERE source_id = sqlc.arg(source_id) AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals)) AND analysis_version < sqlc.arg(parser_version)
ORDER BY first_seen_at, id LIMIT sqlc.arg(lim);

-- name: CountFilesToAnalyse :one
SELECT count(*) FROM media_files
WHERE source_id = sqlc.arg(source_id) AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals)) AND analysis_version < sqlc.arg(parser_version);

-- name: SetFileTags :exec
UPDATE media_files SET tags = ? WHERE id = ?;

-- name: MarkFileAnalysed :execrows
-- Only if the file is still the one that was probed: a scan that saw new
-- content meanwhile reset analysis_version and the result is discarded.
UPDATE media_files SET analysis_version = sqlc.arg(parser_version), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND size_bytes = sqlc.arg(size_bytes) AND mtime = sqlc.arg(mtime) AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals));

-- name: DeleteFileStreams :exec
DELETE FROM media_streams WHERE file_id = ?;

-- name: DeleteFileChapters :exec
DELETE FROM media_chapters WHERE file_id = ?;

-- name: UpsertAnalysis :exec
INSERT INTO media_analyses (file_id, status, error, container, duration_ms, bit_rate, parser_version, engine, analyzed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET status = excluded.status, error = excluded.error, container = excluded.container,
    duration_ms = excluded.duration_ms, bit_rate = excluded.bit_rate, parser_version = excluded.parser_version,
    engine = excluded.engine, analyzed_at = excluded.analyzed_at;

-- name: InsertStream :exec
INSERT INTO media_streams (file_id, stream_index, kind, codec, profile, level, bit_rate, width, height, frame_rate,
    bit_depth, pix_fmt, color_primaries, color_transfer, color_space, color_range, hdr, dv_profile, channels,
    channel_layout, sample_rate, language, title, is_default, is_forced, hearing_impaired, subtitle_format, interlaced, hdr_peak_nits, wpp)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InsertChapter :exec
INSERT INTO media_chapters (file_id, position, start_ms, end_ms, title) VALUES (?, ?, ?, ?, ?);

-- name: GetAnalysis :one
SELECT * FROM media_analyses WHERE file_id = ?;

-- name: FileStreams :many
SELECT * FROM media_streams WHERE file_id = ? ORDER BY stream_index;

-- name: FileChapters :many
SELECT * FROM media_chapters WHERE file_id = ? ORDER BY position;
