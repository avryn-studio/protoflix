-- name: GetInstance :one
SELECT instance_id, created_at, last_started_at, last_version
FROM server_instance
WHERE id = 1;

-- name: CreateInstance :exec
INSERT INTO server_instance (id, instance_id, created_at, last_started_at, last_version)
VALUES (1, ?, ?, ?, ?);

-- name: TouchInstance :exec
UPDATE server_instance
SET last_started_at = ?, last_version = ?
WHERE id = 1;
