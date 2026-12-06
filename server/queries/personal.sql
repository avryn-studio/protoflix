-- What belongs to an account: its list, where it stands, what it watched.
-- Every read applies the rights of the browsing list, on the top-level work:
-- libraries visible now, age limit, a file not deleted. Losing access to a
-- work hides it here too, without erasing the account's data.

-- name: AddToAccountList :exec
INSERT INTO account_lists (account_id, item_id, added_at) VALUES (?, ?, ?)
ON CONFLICT (account_id, item_id) DO NOTHING;

-- name: RemoveFromAccountList :exec
DELETE FROM account_lists WHERE account_id = ? AND item_id = ?;

-- name: AccountListItems :many
SELECT sqlc.embed(i), l.added_at
FROM account_lists l
JOIN media_items i ON i.id = l.item_id
WHERE l.account_id = sqlc.arg(account_id)
  AND i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
  AND (sqlc.narg(after_added) IS NULL OR l.added_at < sqlc.narg(after_added)
       OR (l.added_at = sqlc.narg(after_added) AND i.id < sqlc.arg(after_id)))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY l.added_at DESC, i.id DESC
LIMIT sqlc.arg(lim);

-- name: ResumePoints :many
-- Works in progress or finished, the latest first: a finished episode leads
-- to the next one. The file must still exist for the item itself: an episode,
-- not merely its series.
SELECT sqlc.embed(i), r.title AS root_title, s.index_number AS season_number, p.position_ms, p.duration_ms, p.completed, p.updated_at
FROM playback_progress p
JOIN media_items i ON i.id = p.item_id
JOIN media_items r ON r.id = i.root_id
LEFT JOIN media_items s ON s.id = i.parent_id
WHERE p.account_id = sqlc.arg(account_id) AND (p.completed = 1 OR p.position_ms > 0) AND i.kind <> 'track'
  AND r.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND (sqlc.arg(age_limit) >= 99 OR (r.age_min IS NOT NULL AND r.age_min <= sqlc.arg(age_limit)))
  AND EXISTS (SELECT 1 FROM editions e JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE e.item_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY p.updated_at DESC, p.item_id DESC
LIMIT sqlc.arg(lim);

-- name: NextEpisode :many
-- The first episode after a given one that this account has not finished and
-- that is on disk. Going forward only: finishing a regular episode never leads
-- back to the specials of season 0.
SELECT sqlc.embed(i), s.index_number AS season_number, CAST(coalesce(p.position_ms, 0) AS INTEGER) AS position_ms,
       CAST(coalesce(p.duration_ms, 0) AS INTEGER) AS duration_ms
FROM media_items i
JOIN media_items s ON s.id = i.parent_id
LEFT JOIN playback_progress p ON p.item_id = i.id AND p.account_id = sqlc.arg(account_id)
WHERE i.root_id = sqlc.arg(root_id) AND i.kind = 'episode' AND coalesce(p.completed, 0) = 0
  AND (s.index_number > sqlc.arg(season) OR (s.index_number = sqlc.arg(season) AND i.index_number > sqlc.arg(episode)))
  AND EXISTS (SELECT 1 FROM editions e JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE e.item_id = i.id AND f.presence = 'present')
ORDER BY s.index_number, i.index_number, i.id
LIMIT 1;

-- name: WatchHistoryItems :many
SELECT sqlc.embed(i), h.id AS history_id, h.watched_at, r.title AS root_title, s.index_number AS season_number
FROM watch_history h
JOIN media_items i ON i.id = h.item_id
JOIN media_items r ON r.id = i.root_id
LEFT JOIN media_items s ON s.id = i.parent_id
WHERE h.account_id = sqlc.arg(account_id) AND i.kind <> 'track'
  AND r.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND (sqlc.arg(age_limit) >= 99 OR (r.age_min IS NOT NULL AND r.age_min <= sqlc.arg(age_limit)))
  AND (sqlc.narg(after_watched) IS NULL OR h.watched_at < sqlc.narg(after_watched)
       OR (h.watched_at = sqlc.narg(after_watched) AND h.id < sqlc.arg(after_id)))
  AND EXISTS (SELECT 1 FROM editions e JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE e.item_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY h.watched_at DESC, h.id DESC
LIMIT sqlc.arg(lim);

-- name: ClearWatchHistory :exec
DELETE FROM watch_history WHERE account_id = ?;

-- name: ClearProgressOfWatched :exec
-- Before the history goes: the works it held leave the resume row with it (the
-- owner decision, 2026-12-01). Works started and not finished are not in it
-- and keep where they stand.
DELETE FROM playback_progress
WHERE playback_progress.account_id = sqlc.arg(account_id)
  AND item_id IN (SELECT h.item_id FROM watch_history h WHERE h.account_id = sqlc.arg(account_id));

-- name: ClearProgressOfItem :exec
-- A work taken out of the history leaves the resume row too.
DELETE FROM playback_progress WHERE account_id = ? AND item_id = ?;

-- name: DeleteWatchHistoryEntry :one
-- One entry, the account's own: another's is not found. Returns its work.
DELETE FROM watch_history WHERE id = sqlc.arg(id) AND account_id = sqlc.arg(account_id) RETURNING item_id;

-- name: ClearEndedSessionsOfItemIfUnwatched :exec
-- With the last entry of a work, what the administrator's history shows of it
-- for this account goes too, as with the whole history.
DELETE FROM playback_sessions
WHERE playback_sessions.account_id = sqlc.arg(account_id) AND playback_sessions.item_id = sqlc.arg(item_id) AND ended_at IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM watch_history h WHERE h.account_id = sqlc.arg(account_id) AND h.item_id = sqlc.arg(item_id));

-- name: ClearEndedSessionsOfAccount :exec
-- What the administrator's history shows of this account goes with it.
DELETE FROM playback_sessions WHERE account_id = ? AND ended_at IS NOT NULL;
