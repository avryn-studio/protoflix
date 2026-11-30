-- +goose Up

-- A playback session (flows.md §8). The plan is a snapshot of the decision,
-- kept as JSON for diagnostics. Media URLs carry a short HMAC token bound
-- to the session (ADR 0009); nothing about the token is stored.
CREATE TABLE playback_sessions (
    id                BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id        BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    device_id         BLOB,
    item_id           BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    version_id        BLOB    NOT NULL,
    file_id           BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    mode              TEXT    NOT NULL CHECK (mode IN ('direct_play', 'remux', 'transcode')),
    plan              TEXT    NOT NULL CHECK (json_valid(plan)),
    state             TEXT    NOT NULL CHECK (state IN ('ready', 'playing', 'paused', 'completed', 'stopped', 'expired', 'failed')),
    network           TEXT    NOT NULL CHECK (network IN ('local', 'remote')),
    position_ms       INTEGER NOT NULL DEFAULT 0 CHECK (position_ms >= 0),
    duration_ms       INTEGER NOT NULL DEFAULT 0,
    seq               INTEGER NOT NULL DEFAULT -1,
    client_event_at   INTEGER NOT NULL DEFAULT 0,
    progress_saved_at INTEGER NOT NULL DEFAULT 0,
    completed         INTEGER NOT NULL DEFAULT 0 CHECK (completed IN (0, 1)),
    started_at        INTEGER NOT NULL,
    last_activity_at  INTEGER NOT NULL,
    ended_at          INTEGER,
    end_reason        TEXT    NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX playback_sessions_account ON playback_sessions (account_id, started_at DESC);
CREATE INDEX playback_sessions_live ON playback_sessions (last_activity_at) WHERE ended_at IS NULL;

-- Where an account stands in a work (flows.md §9): the latest event wins,
-- across devices. Private to the account.
CREATE TABLE playback_progress (
    account_id      BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    item_id         BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    position_ms     INTEGER NOT NULL CHECK (position_ms >= 0),
    duration_ms     INTEGER NOT NULL DEFAULT 0,
    completed       INTEGER NOT NULL DEFAULT 0 CHECK (completed IN (0, 1)),
    last_version_id BLOB,
    client_event_at INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    PRIMARY KEY (account_id, item_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX playback_progress_recent ON playback_progress (account_id, updated_at DESC) WHERE completed = 0;

-- Works watched to the end, deletable by the account.
CREATE TABLE watch_history (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    item_id    BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    watched_at INTEGER NOT NULL
) STRICT;
CREATE INDEX watch_history_account ON watch_history (account_id, watched_at DESC);

-- +goose Down
DROP TABLE watch_history;
DROP TABLE playback_progress;
DROP TABLE playback_sessions;
