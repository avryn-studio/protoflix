-- name: CreateLibrary :exec
INSERT INTO libraries (id, name, kind, owner_account_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: GetLibrary :one
SELECT * FROM libraries WHERE id = ?;

-- name: GetPrivateLibrary :one
SELECT * FROM libraries WHERE owner_account_id = ?;

-- name: ListLibraries :many
SELECT * FROM libraries WHERE owner_account_id IS NULL ORDER BY lower(name), id;

-- name: RenameLibrary :execrows
UPDATE libraries SET name = ?, updated_at = ? WHERE id = ?;

-- name: SetLibraryPreviews :execrows
UPDATE libraries SET previews_enabled = ?, updated_at = ? WHERE id = ?;

-- name: SetLibraryAcceptsDownloads :execrows
UPDATE libraries SET accepts_downloads = ?, updated_at = ? WHERE id = ?;

-- name: DeleteLibrary :execrows
DELETE FROM libraries WHERE id = ?;

-- name: CountLibrariesByIDs :one
SELECT count(*) FROM libraries WHERE owner_account_id IS NULL AND id IN (sqlc.slice('ids'));

-- name: CreateSource :exec
INSERT INTO library_sources (id, library_id, root_path, state, state_since, state_detail, filesystem,
                             last_seen_online_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListSources :many
SELECT * FROM library_sources ORDER BY library_id, root_path;

-- name: ListLibrarySources :many
SELECT * FROM library_sources WHERE library_id = ? ORDER BY root_path;

-- name: GetSource :one
SELECT * FROM library_sources WHERE id = ?;

-- name: DeleteSource :execrows
DELETE FROM library_sources WHERE id = ? AND library_id = ?;

-- name: UpdateSourceState :exec
UPDATE library_sources
SET state = sqlc.arg(state), state_since = sqlc.arg(state_since), state_detail = sqlc.arg(state_detail),
    filesystem = sqlc.arg(filesystem), last_seen_online_at = coalesce(sqlc.narg(last_seen_online_at), last_seen_online_at)
WHERE id = sqlc.arg(id);

-- name: ListPolicyLibraries :many
SELECT library_id FROM policy_libraries WHERE account_id = ? ORDER BY library_id;

-- name: DeletePolicyLibraries :exec
DELETE FROM policy_libraries WHERE account_id = ?;

-- name: AddPolicyLibrary :exec
-- A library deleted meanwhile is skipped rather than failing the whole policy.
INSERT INTO policy_libraries (account_id, library_id)
SELECT sqlc.arg(account_id), id FROM libraries WHERE id = sqlc.arg(library_id) AND owner_account_id IS NULL;
