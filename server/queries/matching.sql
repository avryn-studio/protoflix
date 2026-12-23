-- name: ItemsToMatch :many
-- Films and series never asked, or asked before the given time (unmatched
-- or ambiguous ones are asked again). A corrected one is only asked once it has
-- a provider id: its corrected values stay locked. One without is left alone.
-- A series whose seasons did not all come is asked again when its time comes,
-- and a matched work before what TMDB said of it is too old to be kept.
SELECT m.id, m.kind, m.title, m.year, m.match_state FROM media_items m
WHERE m.library_id = sqlc.arg(library_id) AND m.parent_id IS NULL AND m.kind IN ('movie', 'series')
  AND (m.match_state <> 'manual' OR EXISTS (SELECT 1 FROM external_ids x WHERE x.item_id = m.id AND x.provider = 'tmdb'))
  AND (m.provider_checked_at IS NULL OR (m.match_state IN ('unmatched', 'pending_review') AND m.provider_checked_at < sqlc.arg(retry_before))
       OR (m.provider_checked_at < sqlc.arg(refresh_before) AND EXISTS (SELECT 1 FROM external_ids x WHERE x.item_id = m.id AND x.provider = 'tmdb'))
       OR EXISTS (SELECT 1 FROM match_unfinished u WHERE u.item_id = m.id AND u.retry_at <= sqlc.arg(now)))
ORDER BY m.added_at DESC LIMIT sqlc.arg(lim);

-- name: ItemExternalIDs :many
SELECT provider, external_id FROM external_ids WHERE item_id = ?;

-- name: SetProviderChecked :exec
UPDATE media_items SET provider_checked_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: ResetProviderChecked :exec
UPDATE media_items SET provider_checked_at = NULL WHERE id = ?;

-- name: MatchFailures :one
SELECT failures FROM match_unfinished WHERE item_id = ?;

-- name: SetMatchUnfinished :exec
INSERT INTO match_unfinished (item_id, failures, retry_at) VALUES (?, ?, ?)
ON CONFLICT (item_id) DO UPDATE SET failures = excluded.failures, retry_at = excluded.retry_at;

-- name: ClearMatchUnfinished :exec
DELETE FROM match_unfinished WHERE item_id = ?;

-- name: SetMatchState :exec
UPDATE media_items SET match_state = sqlc.arg(state), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND match_state <> 'manual';

-- name: LeaveReview :exec
UPDATE media_items SET match_state = sqlc.arg(state), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND match_state = 'pending_review';

-- name: ReplaceExternalID :exec
INSERT INTO external_ids (item_id, library_id, provider, external_id) VALUES (?, ?, ?, ?)
ON CONFLICT (item_id, provider) DO UPDATE SET external_id = excluded.external_id;

-- name: DeleteCandidates :exec
DELETE FROM match_candidates WHERE item_id = ?;

-- name: InsertCandidate :exec
INSERT OR REPLACE INTO match_candidates (item_id, provider, external_id, title, year, score, poster_path, overview, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ItemCandidates :many
SELECT * FROM match_candidates WHERE item_id = ? ORDER BY score DESC;

-- name: DeleteProviderValues :exec
DELETE FROM metadata_values WHERE item_id = sqlc.arg(item_id) AND source = sqlc.arg(source);

-- name: UpsertArtwork :exec
INSERT INTO artwork_assets (id, item_id, kind, source, remote_path, language, width, height, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (item_id, kind, source) DO UPDATE SET
    -- Another image is another URL: clients keep an image for good.
    id = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN excluded.id ELSE artwork_assets.id END,
    dominant_color = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN '' ELSE artwork_assets.dominant_color END,
    focus_x = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN NULL ELSE artwork_assets.focus_x END,
    analyzed_at = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN NULL ELSE artwork_assets.analyzed_at END,
    remote_path = excluded.remote_path, language = excluded.language,
    width = excluded.width, height = excluded.height
WHERE artwork_assets.locked = 0;

-- name: SetArtworkChoice :exec
INSERT INTO artwork_assets (id, item_id, kind, source, remote_path, language, width, height, locked, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)
ON CONFLICT (item_id, kind, source) DO UPDATE SET
    id = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN excluded.id ELSE artwork_assets.id END,
    dominant_color = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN '' ELSE artwork_assets.dominant_color END,
    focus_x = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN NULL ELSE artwork_assets.focus_x END,
    analyzed_at = CASE WHEN artwork_assets.remote_path <> excluded.remote_path THEN NULL ELSE artwork_assets.analyzed_at END,
    remote_path = excluded.remote_path, language = excluded.language,
    width = excluded.width, height = excluded.height, locked = 1;

-- name: UnlockArtwork :exec
UPDATE artwork_assets SET locked = 0 WHERE item_id = ? AND kind = ?;

-- name: ItemManualFields :many
SELECT field FROM metadata_values WHERE item_id = ? AND source = 'manual' ORDER BY field;

-- name: DismissReview :execrows
UPDATE media_items SET match_state = 'manual', updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND (match_state = 'pending_review'
    OR (match_state = 'unmatched' AND parent_id IS NULL AND kind IN ('movie', 'series') AND provider_checked_at IS NOT NULL));

-- name: ItemsArtwork :many
SELECT * FROM artwork_assets WHERE item_id IN (sqlc.slice(item_ids)) ORDER BY item_id, kind;

-- name: ArtworkToAnalyze :many
SELECT * FROM artwork_assets WHERE analyzed_at IS NULL AND id > sqlc.arg(after) ORDER BY id LIMIT sqlc.arg(max_rows);

-- name: SetArtworkTone :exec
-- The same image still: another one may have taken its place meanwhile.
UPDATE artwork_assets SET dominant_color = ?, focus_x = ?, analyzed_at = ? WHERE id = ? AND remote_path = ?;

-- name: GetArtwork :one
SELECT * FROM artwork_assets WHERE id = ?;

-- name: PendingReview :many
-- Ambiguous works, and films and series the provider did not find: each
-- waits for someone to say what it is, while a file of it is there.
SELECT * FROM media_items i WHERE i.parent_id IS NULL AND (i.match_state = 'pending_review'
    OR (i.match_state = 'unmatched' AND i.kind IN ('movie', 'series') AND i.provider_checked_at IS NOT NULL))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY i.added_at DESC LIMIT ?;
