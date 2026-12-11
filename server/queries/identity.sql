-- ---------- accounts ----------

-- name: CountAccounts :one
SELECT count(*) FROM accounts;

-- name: CountActiveAdmins :one
SELECT count(*) FROM accounts WHERE role = 'admin' AND state = 'active';

-- name: CreateAccount :exec
INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, locale,
                      state, created_at, updated_at, password_changed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?);

-- name: GetAccount :one
SELECT * FROM accounts WHERE id = ?;

-- name: GetAccountByEmail :one
SELECT * FROM accounts WHERE email_normalized = ?;

-- name: ListAccounts :many
SELECT * FROM accounts ORDER BY display_name COLLATE NOCASE, id;

-- name: UpdateAccountProfile :exec
UPDATE accounts SET display_name = ?, color = ?, locale = ?, updated_at = ? WHERE id = ?;

-- name: UpdateAccountRoleState :exec
UPDATE accounts SET role = ?, state = ?, updated_at = ? WHERE id = ?;

-- name: UpdateAccountPassword :exec
UPDATE accounts SET password_hash = ?, password_changed_at = ?, updated_at = ? WHERE id = ?;

-- name: RehashAccountPassword :exec
UPDATE accounts SET password_hash = ? WHERE id = ?;

-- ---------- policies ----------

-- name: GetPolicy :one
SELECT * FROM account_policies WHERE account_id = ?;

-- name: UpsertPolicy :exec
INSERT INTO account_policies (account_id, all_libraries, age_limit, remote_access, remote_max_quality,
                              quick_code_allowed, quick_code_remote, private_quota_bytes, downloads_allowed, live_tv_allowed, offline_allowed, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (account_id) DO UPDATE SET
    live_tv_allowed = excluded.live_tv_allowed,
    offline_allowed = excluded.offline_allowed,
    all_libraries = excluded.all_libraries,
    age_limit = excluded.age_limit,
    remote_access = excluded.remote_access,
    remote_max_quality = excluded.remote_max_quality,
    quick_code_allowed = excluded.quick_code_allowed,
    quick_code_remote = excluded.quick_code_remote,
    private_quota_bytes = excluded.private_quota_bytes,
    downloads_allowed = excluded.downloads_allowed,
    updated_at = excluded.updated_at;

-- ---------- invitations ----------

-- name: CreateInvitation :exec
INSERT INTO invitations (id, code_hash, created_by, role, policy, note, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetInvitationByCodeHash :one
SELECT * FROM invitations WHERE code_hash = ?;

-- name: ListOpenInvitations :many
SELECT * FROM invitations
WHERE accepted_at IS NULL AND revoked_at IS NULL AND expires_at > ?
ORDER BY created_at DESC, id;

-- name: AcceptInvitation :execrows
UPDATE invitations SET accepted_at = ?, accepted_account_id = ?
WHERE id = ? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > ?;

-- name: RevokeInvitation :execrows
UPDATE invitations SET revoked_at = ? WHERE id = ? AND accepted_at IS NULL AND revoked_at IS NULL;

-- ---------- devices ----------

-- name: CreateDevice :exec
INSERT INTO devices (id, secret_hash, name, client, client_version, created_at, last_seen_at, last_network)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetDeviceBySecretHash :one
SELECT * FROM devices WHERE secret_hash = ? AND revoked_at IS NULL;

-- name: TouchDevice :exec
UPDATE devices SET last_seen_at = ?, last_network = ?, name = ?, client = ?, client_version = ? WHERE id = ?;

-- name: SeenDevice :exec
UPDATE devices SET last_seen_at = ?, last_network = ? WHERE id = ?;

-- name: ListAwayDeviceHashes :many
-- The apps' devices that may come home through the boxes (ADR 0067): not revoked, seen lately, with a session.
SELECT DISTINCT d.secret_hash
FROM devices d
JOIN account_sessions s ON s.device_id = d.id
WHERE d.revoked_at IS NULL AND d.client IN ('android-mobile', 'androidtv') AND d.last_seen_at >= ?
  AND s.state <> 'revoked' AND s.absolute_expires_at > ?
ORDER BY d.last_seen_at DESC
LIMIT 500;

-- name: ListDevicesForAccount :many
SELECT d.*, s.last_used_at AS session_last_used_at
FROM devices d
JOIN account_sessions s ON s.device_id = d.id
WHERE s.account_id = ? AND s.state <> 'revoked' AND d.revoked_at IS NULL
ORDER BY s.last_used_at DESC, d.id;

-- name: LastDeviceForAccount :one
SELECT d.name, s.last_used_at
FROM account_sessions s JOIN devices d ON d.id = s.device_id
WHERE s.account_id = ?
ORDER BY s.last_used_at DESC
LIMIT 1;

-- name: CountLiveDevicesForAccount :one
SELECT count(*) FROM account_sessions WHERE account_id = ? AND state <> 'revoked';

-- ---------- sessions ----------

-- name: GetLiveSession :one
SELECT * FROM account_sessions WHERE account_id = ? AND device_id = ? AND state <> 'revoked';

-- name: CreateSession :exec
INSERT INTO account_sessions (id, token_hash, account_id, device_id, state, created_at, last_used_at,
                              idle_expires_at, absolute_expires_at)
VALUES (?, ?, ?, ?, 'active', ?, ?, ?, ?);

-- name: ActivateSession :execrows
UPDATE account_sessions
SET token_hash = ?, state = 'active', last_used_at = ?, idle_expires_at = ?, quick_unlocked = 0
WHERE id = ? AND state <> 'revoked';

-- name: SetSessionQuickUnlocked :exec
UPDATE account_sessions SET quick_unlocked = ? WHERE id = ?;

-- name: GetSessionByTokenHash :one
SELECT s.*, a.role, a.state AS account_state, a.display_name, a.password_changed_at
FROM account_sessions s JOIN accounts a ON a.id = s.account_id
WHERE s.token_hash = ?;

-- name: TouchSession :exec
UPDATE account_sessions SET last_used_at = ?, idle_expires_at = ? WHERE id = ?;

-- name: SetSessionState :exec
UPDATE account_sessions SET state = ? WHERE id = ?;

-- name: LockOtherActiveSessionsOnDevice :exec
UPDATE account_sessions SET state = 'locked'
WHERE device_id = ? AND id <> ? AND state = 'active';

-- name: RevokeAccountSessions :exec
UPDATE account_sessions SET state = 'revoked' WHERE account_id = ? AND state <> 'revoked';

-- name: RevokeAccountSessionsExcept :exec
UPDATE account_sessions SET state = 'revoked' WHERE account_id = ? AND id <> ? AND state <> 'revoked';

-- name: RevokeAccountDeviceSession :execrows
UPDATE account_sessions SET state = 'revoked' WHERE account_id = ? AND device_id = ? AND state <> 'revoked';

-- name: ListRememberedOnDevice :many
SELECT s.id AS session_id, s.state, s.idle_expires_at, s.absolute_expires_at,
       a.id AS account_id, a.display_name, a.color, a.role, a.state AS account_state,
       CAST(u.account_id IS NOT NULL AS INTEGER) AS has_quick_code,
       p.quick_code_allowed, p.quick_code_remote
FROM account_sessions s
JOIN accounts a ON a.id = s.account_id
JOIN account_policies p ON p.account_id = a.id
LEFT JOIN device_unlocks u ON u.account_id = s.account_id AND u.device_id = s.device_id
WHERE s.device_id = ? AND s.state <> 'revoked'
ORDER BY s.last_used_at DESC, a.id;

-- ---------- quick codes ----------

-- name: GetUnlock :one
SELECT * FROM device_unlocks WHERE account_id = ? AND device_id = ?;

-- name: PutUnlock :exec
INSERT INTO device_unlocks (account_id, device_id, quick_code_hash, failed_attempts, updated_at)
VALUES (?, ?, ?, 0, ?)
ON CONFLICT (account_id, device_id) DO UPDATE SET
    quick_code_hash = excluded.quick_code_hash, failed_attempts = 0, updated_at = excluded.updated_at;

-- name: FailUnlock :one
UPDATE device_unlocks SET failed_attempts = failed_attempts + 1, updated_at = ?
WHERE account_id = ? AND device_id = ?
RETURNING failed_attempts;

-- name: ResetUnlockFailures :exec
UPDATE device_unlocks SET failed_attempts = 0, updated_at = ? WHERE account_id = ? AND device_id = ?;

-- name: DeleteUnlock :exec
DELETE FROM device_unlocks WHERE account_id = ? AND device_id = ?;

-- name: DeleteAccountUnlocks :exec
DELETE FROM device_unlocks WHERE account_id = ?;

-- ---------- audit ----------

-- name: InsertAudit :exec
INSERT INTO audit_events (id, at, actor_account_id, action, target_type, target_id, details)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetAccountPreferences :one
SELECT value FROM account_preferences WHERE account_id = ?;

-- name: PutAccountPreferences :exec
INSERT INTO account_preferences (account_id, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT (account_id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;
