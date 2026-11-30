-- +goose Up

-- One account per person (ADR 0009). Joining is by invitation only.
CREATE TABLE accounts (
    id                  BLOB    PRIMARY KEY CHECK (length(id) = 16),
    email               TEXT    NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
    email_normalized    TEXT    NOT NULL UNIQUE CHECK (email_normalized = lower(email_normalized)),
    password_hash       TEXT    NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    role                TEXT    NOT NULL CHECK (role IN ('admin', 'adult', 'child')),
    display_name        TEXT    NOT NULL CHECK (length(display_name) BETWEEN 1 AND 64),
    color               TEXT    NOT NULL CHECK (length(color) = 7 AND substr(color, 1, 1) = '#'),
    locale              TEXT    NOT NULL DEFAULT 'fr' CHECK (length(locale) BETWEEN 2 AND 16),
    state               TEXT    NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'disabled')),
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL,
    password_changed_at INTEGER NOT NULL
) STRICT;

-- Rights set by the admin. library_ids arrive with libraries (lot 2).
CREATE TABLE account_policies (
    account_id          BLOB    PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    all_libraries       INTEGER NOT NULL DEFAULT 1 CHECK (all_libraries IN (0, 1)),
    age_limit           TEXT    NOT NULL DEFAULT 'none' CHECK (age_limit IN ('all', '10', '12', '16', 'none')),
    remote_access       INTEGER NOT NULL DEFAULT 1 CHECK (remote_access IN (0, 1)),
    remote_max_quality  TEXT    NOT NULL DEFAULT 'original'
                                CHECK (remote_max_quality IN ('original', '2160p', '1080p', '720p', '480p')),
    quick_code_allowed  INTEGER NOT NULL DEFAULT 1 CHECK (quick_code_allowed IN (0, 1)),
    quick_code_remote   INTEGER NOT NULL DEFAULT 0 CHECK (quick_code_remote IN (0, 1)),
    private_quota_bytes INTEGER NOT NULL DEFAULT 0 CHECK (private_quota_bytes >= 0),
    downloads_allowed   INTEGER NOT NULL DEFAULT 0 CHECK (downloads_allowed IN (0, 1)),
    updated_at          INTEGER NOT NULL
) STRICT;

-- Single-use invitation codes; only a hash of the code is stored.
CREATE TABLE invitations (
    id                  BLOB    PRIMARY KEY CHECK (length(id) = 16),
    code_hash           BLOB    NOT NULL UNIQUE CHECK (length(code_hash) = 32),
    created_by          BLOB    NOT NULL REFERENCES accounts (id),
    role                TEXT    NOT NULL CHECK (role IN ('admin', 'adult', 'child')),
    policy              TEXT    NOT NULL CHECK (json_valid(policy)),
    note                TEXT    NOT NULL DEFAULT '' CHECK (length(note) <= 120),
    created_at          INTEGER NOT NULL,
    expires_at          INTEGER NOT NULL,
    accepted_at         INTEGER,
    accepted_account_id BLOB    REFERENCES accounts (id) ON DELETE SET NULL,
    revoked_at          INTEGER,
    CHECK (accepted_at IS NULL OR revoked_at IS NULL)
) STRICT;

-- A client device. Its secret identifies it across accounts (shared screens).
CREATE TABLE devices (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    secret_hash    BLOB    NOT NULL UNIQUE CHECK (length(secret_hash) = 32),
    name           TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 64),
    client         TEXT    NOT NULL CHECK (length(client) BETWEEN 1 AND 64),
    client_version TEXT    NOT NULL DEFAULT '' CHECK (length(client_version) <= 32),
    created_at     INTEGER NOT NULL,
    last_seen_at   INTEGER NOT NULL,
    last_network   TEXT    NOT NULL CHECK (last_network IN ('local', 'remote')),
    revoked_at     INTEGER
) STRICT;

-- One session per (account, device). Locked sessions stay "remembered" on the
-- device and only allow unlocking. Only a hash of the token is stored.
CREATE TABLE account_sessions (
    id                  BLOB    PRIMARY KEY CHECK (length(id) = 16),
    token_hash          BLOB    NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    account_id          BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    device_id           BLOB    NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    state               TEXT    NOT NULL CHECK (state IN ('active', 'locked', 'revoked')),
    created_at          INTEGER NOT NULL,
    last_used_at        INTEGER NOT NULL,
    idle_expires_at     INTEGER NOT NULL,
    absolute_expires_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX account_sessions_live ON account_sessions (account_id, device_id) WHERE state <> 'revoked';
CREATE INDEX account_sessions_device ON account_sessions (device_id) WHERE state <> 'revoked';

-- Quick code: only valid on a device where the account once signed in with
-- its password.
CREATE TABLE device_unlocks (
    account_id      BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    device_id       BLOB    NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    quick_code_hash TEXT    NOT NULL CHECK (quick_code_hash LIKE '$argon2id$%'),
    failed_attempts INTEGER NOT NULL DEFAULT 0 CHECK (failed_attempts >= 0),
    updated_at      INTEGER NOT NULL,
    PRIMARY KEY (account_id, device_id)
) STRICT, WITHOUT ROWID;

-- Administrative and security-relevant actions. Never secrets.
CREATE TABLE audit_events (
    id               BLOB    PRIMARY KEY CHECK (length(id) = 16),
    at               INTEGER NOT NULL,
    actor_account_id BLOB    REFERENCES accounts (id) ON DELETE SET NULL,
    action           TEXT    NOT NULL CHECK (length(action) BETWEEN 1 AND 64),
    target_type      TEXT    NOT NULL DEFAULT '',
    target_id        BLOB,
    details          TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(details))
) STRICT;
CREATE INDEX audit_events_at ON audit_events (at);

-- +goose Down
DROP TABLE audit_events;
DROP TABLE device_unlocks;
DROP TABLE account_sessions;
DROP TABLE devices;
DROP TABLE invitations;
DROP TABLE account_policies;
DROP TABLE accounts;
