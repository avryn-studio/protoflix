-- +goose Up

-- Durable job queue owned by the coordinator (ADR 0006, ADR 0020).
-- Workers never touch these tables: they go through jobs.Source.
CREATE TABLE jobs (
    id               BLOB    PRIMARY KEY CHECK (length(id) = 16),
    type             TEXT    NOT NULL CHECK (length(type) BETWEEN 1 AND 64),
    label            TEXT    NOT NULL DEFAULT '' CHECK (length(label) <= 200),
    payload          TEXT    NOT NULL CHECK (json_valid(payload)),
    payload_version  INTEGER NOT NULL DEFAULT 1 CHECK (payload_version >= 1),
    priority         INTEGER NOT NULL DEFAULT 50 CHECK (priority BETWEEN 0 AND 100),
    state            TEXT    NOT NULL CHECK (state IN ('queued', 'running', 'succeeded', 'retry_wait',
                                                       'failed', 'cancelled', 'dead_letter')),
    run_at           INTEGER NOT NULL,
    attempts         INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts     INTEGER NOT NULL CHECK (max_attempts BETWEEN 1 AND 100),
    lease_owner      TEXT,
    lease_expires_at INTEGER,
    heartbeat_at     INTEGER,
    cancel_requested INTEGER NOT NULL DEFAULT 0 CHECK (cancel_requested IN (0, 1)),
    idempotency_key  TEXT    CHECK (idempotency_key IS NULL OR length(idempotency_key) BETWEEN 1 AND 200),
    progress         REAL    CHECK (progress IS NULL OR progress BETWEEN 0 AND 1),
    last_error       TEXT    CHECK (last_error IS NULL OR json_valid(last_error)),
    result           TEXT    CHECK (result IS NULL OR json_valid(result)),
    owner_account_id BLOB    REFERENCES accounts (id) ON DELETE SET NULL,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    started_at       INTEGER,
    finished_at      INTEGER,
    CHECK ((state = 'running') = (lease_owner IS NOT NULL AND lease_expires_at IS NOT NULL))
) STRICT;

-- What a worker claims: ready jobs, best priority first, oldest first.
CREATE INDEX jobs_ready ON jobs (priority DESC, run_at, id) WHERE state IN ('queued', 'retry_wait');
-- What the reaper scans: running jobs by lease expiry.
CREATE INDEX jobs_leases ON jobs (lease_expires_at) WHERE state = 'running';
-- Admin listing and purge.
CREATE INDEX jobs_created ON jobs (created_at DESC, id);
CREATE INDEX jobs_finished ON jobs (finished_at) WHERE finished_at IS NOT NULL;
CREATE INDEX jobs_owner ON jobs (owner_account_id, created_at DESC) WHERE owner_account_id IS NOT NULL;
-- One live job per idempotency key and type (e.g. one scan per source).
CREATE UNIQUE INDEX jobs_idempotency ON jobs (type, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND state IN ('queued', 'running', 'retry_wait');

CREATE TABLE job_attempts (
    job_id      BLOB    NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    attempt     INTEGER NOT NULL CHECK (attempt >= 1),
    worker      TEXT    NOT NULL,
    started_at  INTEGER NOT NULL,
    finished_at INTEGER,
    outcome     TEXT    CHECK (outcome IS NULL OR outcome IN ('succeeded', 'failed', 'retry', 'lease_expired',
                                                                'cancelled', 'released')),
    error       TEXT    CHECK (error IS NULL OR json_valid(error)),
    PRIMARY KEY (job_id, attempt)
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE job_attempts;
DROP TABLE jobs;
