-- +goose Up

-- Playback doctor (ADR 0040): what a session's players and conversion measured,
-- summed up in one row, written at most once a minute while the module is on.
-- Goes with the session.
CREATE TABLE playback_health (
    session_id   BLOB    PRIMARY KEY REFERENCES playback_sessions (id) ON DELETE CASCADE,
    samples      INTEGER NOT NULL DEFAULT 0 CHECK (samples >= 0),
    tp_n         INTEGER NOT NULL DEFAULT 0 CHECK (tp_n >= 0),
    tp_min       INTEGER NOT NULL DEFAULT 0 CHECK (tp_min >= 0),
    tp_sum       INTEGER NOT NULL DEFAULT 0 CHECK (tp_sum >= 0),
    tp_low       INTEGER NOT NULL DEFAULT 0 CHECK (tp_low >= 0),
    needed_bps   INTEGER NOT NULL DEFAULT 0 CHECK (needed_bps >= 0),
    buffer_min   INTEGER NOT NULL DEFAULT -1,
    speed_n      INTEGER NOT NULL DEFAULT 0 CHECK (speed_n >= 0),
    speed_min    REAL    NOT NULL DEFAULT 0,
    speed_sum    REAL    NOT NULL DEFAULT 0,
    waits        INTEGER NOT NULL DEFAULT 0 CHECK (waits >= 0),
    waits_behind INTEGER NOT NULL DEFAULT 0 CHECK (waits_behind >= 0),
    updated_at   INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Welcome of friends and family (ADR 0040): the throughput a newcomer measured
-- when arriving, for the administrator to see whether it is enough.
CREATE TABLE welcome_checks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id  BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    down_bps    INTEGER NOT NULL CHECK (down_bps >= 0),
    rtt_ms      INTEGER NOT NULL DEFAULT 0 CHECK (rtt_ms >= 0),
    network     TEXT    NOT NULL CHECK (network IN ('local', 'remote')),
    device      TEXT    NOT NULL DEFAULT '' CHECK (length(device) <= 32)
) STRICT;
CREATE INDEX welcome_checks_account ON welcome_checks (account_id, at DESC);

-- +goose Down
DROP INDEX welcome_checks_account;
DROP TABLE welcome_checks;
DROP TABLE playback_health;
