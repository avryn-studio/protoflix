-- +goose Up

-- One row describing this server installation.
CREATE TABLE server_instance (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    instance_id     BLOB    NOT NULL CHECK (length(instance_id) = 16),
    created_at      INTEGER NOT NULL,
    last_started_at INTEGER NOT NULL,
    last_version    TEXT    NOT NULL
) STRICT;

-- Settings editable at runtime from the administration (never secrets).
-- updated_by will reference accounts(id) once identity lands (lot 1d).
CREATE TABLE settings (
    key        TEXT    PRIMARY KEY CHECK (length(key) BETWEEN 1 AND 128),
    value      TEXT    NOT NULL CHECK (json_valid(value)),
    updated_at INTEGER NOT NULL,
    updated_by BLOB    CHECK (updated_by IS NULL OR length(updated_by) = 16)
) STRICT;

-- +goose Down
DROP TABLE settings;
DROP TABLE server_instance;
