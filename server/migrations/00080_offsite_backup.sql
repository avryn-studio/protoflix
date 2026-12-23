-- +goose Up
-- Encrypted backups that leave the machine (ADR 0070). The server keeps the
-- public key only: the recovery key, which opens the backups, stays with the
-- administrator.
CREATE TABLE backup_settings (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    public_key     BLOB    CHECK (public_key IS NULL OR length(public_key) = 32),
    key_created_at INTEGER,
    enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    every_days     INTEGER NOT NULL DEFAULT 1 CHECK (every_days IN (1, 7)),
    hour           INTEGER NOT NULL DEFAULT 4 CHECK (hour BETWEEN 0 AND 23)
) STRICT;
INSERT INTO backup_settings (id) VALUES (1);

-- config: a folder's path, or a bucket without its secret key, which is sealed.
CREATE TABLE backup_destinations (
    id              BLOB    PRIMARY KEY,
    kind            TEXT    NOT NULL CHECK (kind IN ('folder', 's3')),
    config          TEXT    NOT NULL,
    secret_sealed   BLOB,
    keep            INTEGER NOT NULL CHECK (keep BETWEEN 1 AND 365),
    created_at      INTEGER NOT NULL,
    last_attempt_at INTEGER,
    last_success_at INTEGER,
    last_size       INTEGER NOT NULL DEFAULT 0,
    copies          INTEGER NOT NULL DEFAULT 0,
    skipped         INTEGER NOT NULL DEFAULT 0,
    failures        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT    NOT NULL DEFAULT ''
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE backup_destinations;
DROP TABLE backup_settings;
