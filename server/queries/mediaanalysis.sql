-- name: FilesToAnalyse :many
-- Present files analysed by an older parser (or never), oldest first. One that
-- could not be read for now waits for its time.
SELECT id, rel_path, size_bytes, mtime FROM media_files
WHERE source_id = sqlc.arg(source_id) AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals)) AND analysis_version < sqlc.arg(parser_version)
  AND NOT EXISTS (SELECT 1 FROM analysis_retries r WHERE r.file_id = media_files.id AND r.size_bytes = media_files.size_bytes
                  AND r.mtime = media_files.mtime AND r.retry_at > sqlc.arg(now))
ORDER BY first_seen_at, id LIMIT sqlc.arg(lim);

-- name: CountFilesToAnalyse :one
SELECT count(*) FROM media_files
WHERE source_id = sqlc.arg(source_id) AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals)) AND analysis_version < sqlc.arg(parser_version)
  AND NOT EXISTS (SELECT 1 FROM analysis_retries r WHERE r.file_id = media_files.id AND r.size_bytes = media_files.size_bytes
                  AND r.mtime = media_files.mtime AND r.retry_at > sqlc.arg(now));

-- name: SetFileTags :exec
UPDATE media_files SET tags = ? WHERE id = ?;

-- name: MarkFileAnalysed :execrows
-- Only if the file is still the one that was probed: a scan that saw new
-- content meanwhile reset analysis_version and the result is discarded.
UPDATE media_files SET analysis_version = sqlc.arg(parser_version), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND size_bytes = sqlc.arg(size_bytes) AND mtime = sqlc.arg(mtime) AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals));

-- name: AnalysisFailures :one
-- How many times this very file could not be read for now.
SELECT failures FROM analysis_retries WHERE file_id = sqlc.arg(file_id) AND size_bytes = sqlc.arg(size_bytes) AND mtime = sqlc.arg(mtime);

-- name: PostponeAnalysis :execrows
-- Only if the file is still the one that was probed, as MarkFileAnalysed.
INSERT INTO analysis_retries (file_id, size_bytes, mtime, failures, retry_at)
SELECT f.id, f.size_bytes, f.mtime, sqlc.arg(failures), sqlc.arg(retry_at) FROM media_files f
WHERE f.id = sqlc.arg(file_id) AND f.size_bytes = sqlc.arg(size_bytes) AND f.mtime = sqlc.arg(mtime)
  AND (f.presence = 'present' OR f.id IN (SELECT file_id FROM media_arrivals))
ON CONFLICT (file_id) DO UPDATE SET size_bytes = excluded.size_bytes, mtime = excluded.mtime,
    failures = excluded.failures, retry_at = excluded.retry_at;

-- name: ForgetAnalysisFailures :exec
DELETE FROM analysis_retries WHERE file_id = ?;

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
