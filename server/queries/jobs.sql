-- name: InsertJob :exec
INSERT INTO jobs (id, type, label, label_key, label_params, payload, payload_version, priority, state, run_at, max_attempts,
                  idempotency_key, owner_account_id, subject, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?, ?, ?);

-- name: GetJob :one
SELECT * FROM jobs WHERE id = ?;

-- name: GetLiveJobByKey :one
SELECT * FROM jobs
WHERE type = ? AND idempotency_key = ? AND state IN ('queued', 'running', 'retry_wait');

-- name: SelectReadyJobs :many
SELECT id FROM jobs
WHERE state IN ('queued', 'retry_wait') AND run_at <= sqlc.arg(now) AND type IN (sqlc.slice('types'))
ORDER BY priority DESC, run_at, id
LIMIT sqlc.arg(max);

-- name: LeaseJob :execrows
UPDATE jobs
SET state = 'running', lease_owner = sqlc.arg(worker), lease_expires_at = sqlc.arg(lease_expires_at),
    heartbeat_at = sqlc.arg(now), attempts = attempts + 1, cancel_requested = 0,
    started_at = coalesce(started_at, sqlc.arg(now)), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state IN ('queued', 'retry_wait');

-- name: InsertAttempt :exec
INSERT INTO job_attempts (job_id, attempt, worker, started_at) VALUES (?, ?, ?, ?);

-- name: FinishAttempt :exec
UPDATE job_attempts SET finished_at = ?, outcome = ?, error = ? WHERE job_id = ? AND attempt = ?;

-- name: HeartbeatJob :one
UPDATE jobs
SET lease_expires_at = sqlc.arg(lease_expires_at), heartbeat_at = sqlc.arg(now),
    progress = coalesce(sqlc.narg(progress), progress), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state = 'running' AND lease_owner = sqlc.arg(worker)
RETURNING cancel_requested;

-- name: FinishJob :execrows
UPDATE jobs
SET state = sqlc.arg(state), lease_owner = NULL, lease_expires_at = NULL, result = sqlc.narg(result),
    last_error = sqlc.narg(last_error), progress = sqlc.narg(progress), finished_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state = 'running' AND lease_owner = sqlc.arg(worker);

-- name: RetryJobLater :execrows
UPDATE jobs
SET state = 'retry_wait', run_at = sqlc.arg(run_at), lease_owner = NULL, lease_expires_at = NULL,
    last_error = sqlc.narg(last_error), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state = 'running' AND lease_owner = sqlc.arg(worker);

-- name: ReleaseJob :execrows
UPDATE jobs
SET state = 'queued', attempts = max(attempts - 1, 0), lease_owner = NULL, lease_expires_at = NULL,
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state = 'running' AND lease_owner = sqlc.arg(worker);

-- name: ExpiredLeases :many
SELECT * FROM jobs WHERE state = 'running' AND lease_expires_at < ? ORDER BY lease_expires_at LIMIT 100;

-- name: ExpireLease :execrows
UPDATE jobs
SET state = sqlc.arg(state), run_at = sqlc.arg(run_at), lease_owner = NULL, lease_expires_at = NULL,
    last_error = sqlc.narg(last_error), finished_at = sqlc.narg(finished_at), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state = 'running' AND lease_expires_at < sqlc.arg(now);

-- name: CancelPendingJob :execrows
UPDATE jobs SET state = 'cancelled', finished_at = sqlc.arg(now), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state IN ('queued', 'retry_wait');

-- name: RequestJobCancel :execrows
UPDATE jobs SET cancel_requested = 1, updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND state = 'running';

-- name: RetryJobNow :execrows
-- The attempts so far stay counted and recorded: the next one is numbered after them (a reset to 0 collided with
-- the recorded attempt 1 at the next claim), and the budget grows by a full one.
UPDATE jobs
SET state = 'queued', max_attempts = attempts + max_attempts, run_at = sqlc.arg(now), cancel_requested = 0, last_error = NULL,
    result = NULL, progress = NULL, finished_at = NULL, updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND state IN ('failed', 'dead_letter', 'cancelled');

-- name: ListJobs :many
SELECT * FROM jobs
WHERE (sqlc.narg(state) IS NULL OR state = sqlc.narg(state))
  AND (sqlc.narg(type) IS NULL OR type = sqlc.narg(type))
  AND (sqlc.narg(owner) IS NULL OR owner_account_id = sqlc.narg(owner))
  AND (sqlc.narg(before_created) IS NULL
       OR created_at < sqlc.narg(before_created)
       OR (created_at = sqlc.narg(before_created) AND id < sqlc.narg(before_id)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(max);

-- name: ListJobAttempts :many
SELECT * FROM job_attempts WHERE job_id = ? ORDER BY attempt;

-- name: CountLiveJobs :many
SELECT type, state, count(*) AS n, CAST(min(run_at) AS INTEGER) AS oldest_run_at
FROM jobs WHERE state IN ('queued', 'running', 'retry_wait')
GROUP BY type, state;

-- name: PurgeFinishedJobs :execrows
DELETE FROM jobs WHERE id IN (
    SELECT old.id FROM jobs AS old
    WHERE (old.state IN ('succeeded', 'cancelled') AND old.finished_at < sqlc.arg(done_before))
       OR (old.state IN ('failed', 'dead_letter') AND old.finished_at < sqlc.arg(failed_before))
    LIMIT sqlc.arg(max)
);

-- name: DeleteAttempt :exec
DELETE FROM job_attempts WHERE job_id = ? AND attempt = ?;

-- name: DismissFailedJob :execrows
DELETE FROM jobs WHERE id = ? AND state IN ('failed', 'dead_letter');

-- name: DismissFailedJobs :execrows
DELETE FROM jobs WHERE id IN (
    SELECT old.id FROM jobs AS old
    WHERE old.state IN ('failed', 'dead_letter')
      AND (sqlc.narg(type) IS NULL OR old.type = sqlc.narg(type))
    LIMIT sqlc.arg(max)
);
