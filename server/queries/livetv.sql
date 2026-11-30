-- ---------- sources ----------

-- name: GetFreeboxSource :one
SELECT * FROM tv_sources WHERE kind = 'freebox';

-- name: ListTVSources :many
SELECT * FROM tv_sources ORDER BY created_at, id;

-- name: GetTVSource :one
SELECT * FROM tv_sources WHERE id = ?;

-- name: UpsertTVSource :exec
INSERT INTO tv_sources (id, kind, name, url, allow_local, host, model, box_uid, state, scope, epg, pvr, xmltv_url,
                        max_streams, app_token_sealed, last_sync_at, last_guide_at, last_error, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    name = excluded.name, url = excluded.url, allow_local = excluded.allow_local,
    host = excluded.host, model = excluded.model, box_uid = excluded.box_uid, state = excluded.state,
    scope = excluded.scope, epg = excluded.epg, pvr = excluded.pvr, xmltv_url = excluded.xmltv_url,
    max_streams = excluded.max_streams, app_token_sealed = excluded.app_token_sealed,
    last_sync_at = excluded.last_sync_at, last_guide_at = excluded.last_guide_at,
    last_error = excluded.last_error, updated_at = excluded.updated_at;

-- name: DeleteTVSource :exec
DELETE FROM tv_sources WHERE id = ?;

-- ---------- channels ----------

-- name: ListTVChannels :many
SELECT * FROM tv_channels ORDER BY number, id;

-- name: ListTVChannelIDsBySource :many
SELECT id FROM tv_channels WHERE source_id = ?;

-- name: GetTVChannel :one
SELECT * FROM tv_channels WHERE id = ?;

-- name: UpsertTVChannel :exec
INSERT INTO tv_channels (id, source_id, number, name, service, variants, logo, grp, guide_id, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    number = excluded.number, name = excluded.name, service = excluded.service,
    variants = excluded.variants, logo = excluded.logo, grp = excluded.grp,
    guide_id = excluded.guide_id, updated_at = excluded.updated_at;

-- name: DeleteTVChannel :exec
DELETE FROM tv_channels WHERE id = ?;

-- ---------- programmes ----------

-- name: DeleteTVProgrammesBySource :exec
DELETE FROM tv_programmes
WHERE channel_id IN (SELECT id FROM tv_channels WHERE source_id = ?);

-- name: InsertTVProgramme :exec
INSERT INTO tv_programmes (id, channel_id, start_at, end_at, title, subtitle, description, category, icon)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO NOTHING;

-- name: GetTVProgramme :one
SELECT * FROM tv_programmes WHERE id = ?;

-- name: ListTVProgrammes :many
SELECT * FROM tv_programmes
WHERE end_at > sqlc.arg(from_ms) AND start_at < sqlc.arg(to_ms)
ORDER BY start_at, channel_id;
