-- name: LiveFiles :many
SELECT id, rel_path, size_bytes, mtime, quick_fingerprint, presence, presence_since, missed_scans
FROM media_files WHERE source_id = ? AND presence <> 'deleted' AND id NOT IN (SELECT file_id FROM media_arrivals);

-- name: InsertFile :exec
INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, quick_fingerprint, presence, presence_since,
                         missed_scans, first_seen_at, last_seen_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?);

-- name: UpdateFileSeen :exec
-- The file is there (again): new size/mtime/fingerprint/path, presence reset.
UPDATE media_files
SET rel_path = sqlc.arg(rel_path), size_bytes = sqlc.arg(size_bytes), mtime = sqlc.arg(mtime),
    quick_fingerprint = sqlc.narg(quick_fingerprint), presence = sqlc.arg(presence),
    presence_since = sqlc.arg(presence_since), missed_scans = 0, last_seen_at = sqlc.arg(now),
    analysis_version = CASE WHEN sqlc.arg(content_changed) = 1 THEN 0 ELSE analysis_version END,
    -- A new name may say what the old one did not. What is linked stays linked.
    identify_state = CASE WHEN rel_path <> sqlc.arg(rel_path) AND identify_state IN ('unrecognized', 'extra') THEN 'pending' ELSE identify_state END,
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: MarkFileMissing :exec
UPDATE media_files
SET presence = 'missing', presence_since = CASE WHEN presence = 'missing' THEN presence_since ELSE sqlc.arg(now) END,
    missed_scans = missed_scans + 1, updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: MarkFileDeleted :exec
UPDATE media_files SET presence = 'deleted', presence_since = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND presence = 'missing';

-- name: StartScanRun :exec
INSERT INTO scan_runs (id, source_id, kind, state, started_at) VALUES (?, ?, ?, 'running', ?);

-- name: FinishScanRun :exec
UPDATE scan_runs
SET state = sqlc.arg(state), abort_reason = sqlc.arg(abort_reason), files_seen = sqlc.arg(files_seen),
    files_new = sqlc.arg(files_new), files_changed = sqlc.arg(files_changed), files_moved = sqlc.arg(files_moved),
    files_missing = sqlc.arg(files_missing), files_deleted = sqlc.arg(files_deleted),
    files_settling = sqlc.arg(files_settling), errors = sqlc.arg(errors), finished_at = sqlc.arg(finished_at)
WHERE id = sqlc.arg(id);

-- name: SetSourceFullScan :exec
UPDATE library_sources SET last_full_scan_at = ? WHERE id = ?;

-- name: LastScanRuns :many
SELECT * FROM scan_runs WHERE source_id = ? ORDER BY started_at DESC LIMIT ?;

-- name: LibraryItemCounts :many
-- Works per library, by the rules of the browsing list (same age filter, a
-- file still there): the number shown is what the account can open.
SELECT i.library_id, count(*) AS items,
       CAST(coalesce(sum(i.match_state = 'pending_review' OR (i.match_state = 'unmatched' AND i.kind IN ('movie', 'series')
           AND i.provider_checked_at IS NOT NULL)), 0) AS INTEGER) AS pending
FROM media_items i
WHERE i.parent_id IS NULL
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
GROUP BY i.library_id;

-- name: LibraryLastScans :many
-- The last scan that went through, of any kind.
SELECT s.library_id, CAST(max(r.finished_at) AS INTEGER) AS finished_at
FROM library_sources s JOIN scan_runs r ON r.source_id = s.id AND r.state = 'completed'
GROUP BY s.library_id;

-- name: LibraryFileStats :many
SELECT s.library_id, count(f.id) AS files, CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) AS bytes
FROM library_sources s JOIN media_files f ON f.source_id = s.id AND f.presence = 'present'
GROUP BY s.library_id;
