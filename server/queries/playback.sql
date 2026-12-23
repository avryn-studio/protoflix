-- name: InsertPlaybackSession :exec
INSERT INTO playback_sessions (id, account_id, device_id, item_id, version_id, file_id, mode, plan, state, network,
                               position_ms, duration_ms, started_at, last_activity_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'ready', ?, ?, ?, ?, ?);

-- name: GetPlaybackSession :one
SELECT * FROM playback_sessions WHERE id = ?;

-- name: PlaybackFileOfSession :one
-- What the media endpoint serves: the session's file, where it lives, and
-- whether it can be read now: also by this account, on this device. A TV that
-- plays a title lent by another account (ADR 0044) reads it while its own account
-- is signed in there and still accepts that person.
SELECT s.id, s.account_id, s.state, s.ended_at, s.last_activity_at, f.rel_path, f.size_bytes, f.mtime, f.presence,
       src.root_path, src.state AS source_state, a.state AS account_state,
       CAST(s.device_id IS NULL OR EXISTS (
           SELECT 1 FROM account_sessions x
           WHERE x.account_id = s.account_id AND x.device_id = s.device_id AND x.state <> 'revoked') OR EXISTS (
           SELECT 1 FROM remote_grants g JOIN account_sessions o ON o.account_id = g.granted_by AND o.device_id = g.device_id
           WHERE g.account_id = s.account_id AND g.device_id = s.device_id AND o.state <> 'revoked') AS INTEGER) AS device_allowed
FROM playback_sessions s
JOIN media_files f ON f.id = s.file_id
JOIN library_sources src ON src.id = f.source_id
JOIN accounts a ON a.id = s.account_id
WHERE s.id = ?;

-- name: LiveConversionsOfAccount :many
-- The conversions an account holds, oldest activity first.
SELECT id, device_id FROM playback_sessions
WHERE account_id = ? AND ended_at IS NULL AND mode <> 'direct_play' AND last_activity_at >= sqlc.arg(since)
ORDER BY last_activity_at, id;

-- name: TouchPlaybackSession :exec
UPDATE playback_sessions SET last_activity_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND ended_at IS NULL AND last_activity_at < sqlc.arg(now) - 15000;

-- name: UpdatePlaybackProgress :execrows
-- Applied only if newer than what is stored (idempotent heartbeats).
UPDATE playback_sessions
SET position_ms = sqlc.arg(position_ms), state = sqlc.arg(state), seq = sqlc.arg(seq),
    client_event_at = sqlc.arg(client_event_at), last_activity_at = sqlc.arg(now),
    completed = max(completed, sqlc.arg(completed)),
    progress_saved_at = CASE WHEN sqlc.arg(saved) = 1 THEN sqlc.arg(now) ELSE progress_saved_at END
WHERE id = sqlc.arg(id) AND ended_at IS NULL
  AND (sqlc.arg(seq) > seq OR sqlc.arg(client_event_at) > client_event_at);

-- name: EndPlaybackSession :exec
UPDATE playback_sessions SET state = sqlc.arg(state), ended_at = sqlc.arg(now), end_reason = sqlc.arg(reason)
WHERE id = sqlc.arg(id) AND ended_at IS NULL;

-- name: ExpireIdlePlaybackSessions :many
UPDATE playback_sessions SET state = 'expired', ended_at = sqlc.arg(now), end_reason = 'idle'
WHERE ended_at IS NULL AND last_activity_at < sqlc.arg(idle_before)
RETURNING id;

-- name: EndOrphanRuns :execrows
UPDATE playback_sessions SET state = 'failed', ended_at = sqlc.arg(now), end_reason = 'server_restarted'
WHERE ended_at IS NULL AND mode <> 'direct_play';

-- name: LivePlaybackSessions :many
-- What is playing now (admin). Bounded; the partial index covers the filter.
SELECT sqlc.embed(s), CAST(EXISTS (SELECT 1 FROM libraries l WHERE l.id = i.library_id AND l.owner_account_id IS NOT NULL) AS INTEGER) AS private_item, a.display_name, i.kind AS item_kind, i.title AS item_title, i.index_number AS item_index,
       p.index_number AS season_number, r.title AS root_title, r.id AS root_item_id,
       CAST(COALESCE(d.name, '') AS TEXT) AS device_name, CAST(COALESCE(d.client, '') AS TEXT) AS device_client
FROM playback_sessions s
JOIN accounts a ON a.id = s.account_id
JOIN media_items i ON i.id = s.item_id
JOIN media_items r ON r.id = i.root_id
LEFT JOIN media_items p ON p.id = i.parent_id
LEFT JOIN devices d ON d.id = s.device_id
WHERE s.ended_at IS NULL AND s.last_activity_at >= sqlc.arg(idle_before)
ORDER BY s.started_at DESC, s.id DESC
LIMIT sqlc.arg(max_rows);

-- name: LiveStreamsOfFiles :many
SELECT file_id, stream_index, codec, profile, width, height, bit_depth, hdr, channels, channel_layout, language
FROM media_streams
WHERE kind IN ('video', 'audio') AND file_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(files)));

-- name: UpsertProgress :exec
-- The latest event wins across devices.
INSERT INTO playback_progress (account_id, item_id, position_ms, duration_ms, completed, last_version_id, client_event_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (account_id, item_id) DO UPDATE
SET position_ms = excluded.position_ms, duration_ms = excluded.duration_ms, completed = excluded.completed,
    last_version_id = excluded.last_version_id, client_event_at = excluded.client_event_at, updated_at = excluded.updated_at
WHERE excluded.client_event_at >= playback_progress.client_event_at;

-- name: InsertWatchHistory :exec
INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, ?);

-- name: ProgressOfItems :many
SELECT item_id, position_ms, duration_ms, completed FROM playback_progress
WHERE account_id = sqlc.arg(account_id) AND item_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(items)));

-- name: EndedPlaybackSessions :many
-- Finished sessions (admin), the latest first.
SELECT sqlc.embed(s), CAST(EXISTS (SELECT 1 FROM libraries l WHERE l.id = i.library_id AND l.owner_account_id IS NOT NULL) AS INTEGER) AS private_item, a.display_name, i.kind AS item_kind, i.title AS item_title, i.index_number AS item_index,
       p.index_number AS season_number, r.title AS root_title, r.id AS root_item_id,
       CAST(COALESCE(d.name, '') AS TEXT) AS device_name, CAST(COALESCE(d.client, '') AS TEXT) AS device_client
FROM playback_sessions s
JOIN accounts a ON a.id = s.account_id
JOIN media_items i ON i.id = s.item_id
JOIN media_items r ON r.id = i.root_id
LEFT JOIN media_items p ON p.id = i.parent_id
LEFT JOIN devices d ON d.id = s.device_id
WHERE s.ended_at IS NOT NULL
  AND (sqlc.narg(before_started) IS NULL OR s.started_at < sqlc.narg(before_started)
       OR (s.started_at = sqlc.narg(before_started) AND s.id < sqlc.arg(before_id)))
ORDER BY s.started_at DESC, s.id DESC
LIMIT sqlc.arg(max_rows);

-- name: AddSessionEvent :exec
-- A state said again is nothing new; a seek always is. Bounded per session.
INSERT INTO playback_session_events (session_id, at, kind, position_ms, detail)
SELECT sqlc.arg(session_id), sqlc.arg(at), sqlc.arg(kind), sqlc.arg(position_ms), sqlc.arg(detail)
WHERE (SELECT count(*) FROM playback_session_events e WHERE e.session_id = sqlc.arg(session_id)) < 500
  AND (sqlc.arg(kind) = 'seek' OR COALESCE((SELECT e.kind FROM playback_session_events e WHERE e.session_id = sqlc.arg(session_id) ORDER BY e.id DESC LIMIT 1), '') <> sqlc.arg(kind));

-- name: SessionEvents :many
SELECT at, kind, position_ms, detail FROM playback_session_events WHERE session_id = ? ORDER BY id;

-- name: DeleteEndedSessions :execrows
DELETE FROM playback_sessions WHERE ended_at IS NOT NULL AND (sqlc.narg(before) IS NULL OR ended_at < sqlc.narg(before));
