-- +goose NO TRANSACTION
-- +goose Up
-- A download can go through a client the administrator runs (ADR 0024), and bring
-- several files: import_done counts those already in the library, so that a retry does
-- not bring them twice. SQLite cannot change a CHECK in place: the table is rebuilt.
PRAGMA foreign_keys = OFF;

-- +goose StatementBegin
BEGIN IMMEDIATE;
-- +goose StatementEnd

CREATE TABLE downloads_new (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    owner_id       BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL DEFAULT '' CHECK (length(name) <= 255),
    source_kind    TEXT    NOT NULL CHECK (source_kind IN ('url', 'magnet', 'torrent_file')),
    source_sealed  BLOB    NOT NULL,
    route          TEXT    NOT NULL CHECK (route IN ('direct', 'debrid', 'client')),
    state          TEXT    NOT NULL CHECK (state IN ('queued', 'caching', 'downloading', 'paused', 'importing', 'completed', 'failed')),
    -- Provider-side reference (debrid torrent hash, client torrent hash).
    remote_ref     TEXT    NOT NULL DEFAULT '' CHECK (length(remote_ref) <= 200),
    cached_ratio   REAL,
    bytes_total    INTEGER,
    bytes_done     INTEGER NOT NULL DEFAULT 0,
    rate_bps       INTEGER NOT NULL DEFAULT 0,
    -- Name of the file once imported into the library (relative to the source).
    imported_as    TEXT    NOT NULL DEFAULT '' CHECK (length(imported_as) <= 1024),
    import_done    INTEGER NOT NULL DEFAULT 0,
    error_code     TEXT    NOT NULL DEFAULT '' CHECK (length(error_code) <= 64),
    error_message  TEXT    NOT NULL DEFAULT '' CHECK (length(error_message) <= 500),
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    finished_at    INTEGER
) STRICT;

INSERT INTO downloads_new (id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
    bytes_total, bytes_done, rate_bps, imported_as, error_code, error_message, created_at, updated_at, finished_at)
SELECT id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
    bytes_total, bytes_done, rate_bps, imported_as, error_code, error_message, created_at, updated_at, finished_at FROM downloads;

DROP TABLE downloads;
ALTER TABLE downloads_new RENAME TO downloads;
CREATE INDEX downloads_owner ON downloads (owner_id, created_at DESC);

-- +goose StatementBegin
COMMIT;
-- +goose StatementEnd

PRAGMA foreign_keys = ON;

-- +goose Down
PRAGMA foreign_keys = OFF;

-- +goose StatementBegin
BEGIN IMMEDIATE;
-- +goose StatementEnd

-- What went through a client cannot be told apart once back: it is forgotten.
DELETE FROM downloads WHERE route = 'client';

CREATE TABLE downloads_old (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    owner_id       BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL DEFAULT '' CHECK (length(name) <= 255),
    source_kind    TEXT    NOT NULL CHECK (source_kind IN ('url', 'magnet', 'torrent_file')),
    source_sealed  BLOB    NOT NULL,
    route          TEXT    NOT NULL CHECK (route IN ('direct', 'debrid')),
    state          TEXT    NOT NULL CHECK (state IN ('queued', 'caching', 'downloading', 'paused', 'importing', 'completed', 'failed')),
    remote_ref     TEXT    NOT NULL DEFAULT '' CHECK (length(remote_ref) <= 200),
    cached_ratio   REAL,
    bytes_total    INTEGER,
    bytes_done     INTEGER NOT NULL DEFAULT 0,
    rate_bps       INTEGER NOT NULL DEFAULT 0,
    imported_as    TEXT    NOT NULL DEFAULT '' CHECK (length(imported_as) <= 1024),
    error_code     TEXT    NOT NULL DEFAULT '' CHECK (length(error_code) <= 64),
    error_message  TEXT    NOT NULL DEFAULT '' CHECK (length(error_message) <= 500),
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    finished_at    INTEGER
) STRICT;

INSERT INTO downloads_old SELECT id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
    bytes_total, bytes_done, rate_bps, imported_as, error_code, error_message, created_at, updated_at, finished_at FROM downloads;

DROP TABLE downloads;
ALTER TABLE downloads_old RENAME TO downloads;
CREATE INDEX downloads_owner ON downloads (owner_id, created_at DESC);

-- +goose StatementBegin
COMMIT;
-- +goose StatementEnd

PRAGMA foreign_keys = ON;
