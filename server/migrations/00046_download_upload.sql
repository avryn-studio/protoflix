-- +goose NO TRANSACTION
-- +goose Up
-- Files dropped on the site become downloads of source « upload » (ADR 0047): the
-- bytes come from the browser, the rest is a download's path. SQLite cannot change a
-- CHECK in place: the table is rebuilt.
PRAGMA foreign_keys = OFF;

-- +goose StatementBegin
BEGIN IMMEDIATE;
-- +goose StatementEnd

CREATE TABLE downloads_new (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    owner_id       BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL DEFAULT '' CHECK (length(name) <= 255),
    source_kind    TEXT    NOT NULL CHECK (source_kind IN ('url', 'magnet', 'torrent_file', 'upload')),
    source_sealed  BLOB    NOT NULL,
    route          TEXT    NOT NULL CHECK (route IN ('direct', 'debrid', 'client')),
    state          TEXT    NOT NULL CHECK (state IN ('queued', 'caching', 'downloading', 'paused', 'extracting', 'importing', 'completed', 'failed')),
    -- Provider-side reference (debrid torrent hash, client torrent hash).
    remote_ref     TEXT    NOT NULL DEFAULT '' CHECK (length(remote_ref) <= 200),
    cached_ratio   REAL,
    bytes_total    INTEGER,
    bytes_done     INTEGER NOT NULL DEFAULT 0,
    rate_bps       INTEGER NOT NULL DEFAULT 0,
    -- Name of the file once imported into the library (relative to the source).
    imported_as    TEXT    NOT NULL DEFAULT '' CHECK (length(imported_as) <= 1024),
    import_done    INTEGER NOT NULL DEFAULT 0,
    -- The library was chosen by the server, file by file (ADR 0036).
    destination_auto INTEGER NOT NULL DEFAULT 0 CHECK (destination_auto IN (0, 1)),
    error_code     TEXT    NOT NULL DEFAULT '' CHECK (length(error_code) <= 64),
    error_message  TEXT    NOT NULL DEFAULT '' CHECK (length(error_message) <= 500),
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    finished_at    INTEGER,
    tmdb_id        INTEGER NOT NULL DEFAULT 0 CHECK (tmdb_id >= 0),
    music_artist   TEXT    NOT NULL DEFAULT '' CHECK (length(music_artist) <= 400),
    music_album    TEXT    NOT NULL DEFAULT '' CHECK (length(music_album) <= 400)
) STRICT;

INSERT INTO downloads_new (id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
    bytes_total, bytes_done, rate_bps, imported_as, import_done, destination_auto, error_code, error_message, created_at,
    updated_at, finished_at, tmdb_id, music_artist, music_album)
SELECT id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
    bytes_total, bytes_done, rate_bps, imported_as, import_done, destination_auto, error_code, error_message, created_at,
    updated_at, finished_at, tmdb_id, music_artist, music_album FROM downloads;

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

-- A drop cannot be told apart once back: it is forgotten (its files stay where they are).
DELETE FROM downloads WHERE source_kind = 'upload';

CREATE TABLE downloads_new (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    owner_id       BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL DEFAULT '' CHECK (length(name) <= 255),
    source_kind    TEXT    NOT NULL CHECK (source_kind IN ('url', 'magnet', 'torrent_file')),
    source_sealed  BLOB    NOT NULL,
    route          TEXT    NOT NULL CHECK (route IN ('direct', 'debrid', 'client')),
    state          TEXT    NOT NULL CHECK (state IN ('queued', 'caching', 'downloading', 'paused', 'extracting', 'importing', 'completed', 'failed')),
    -- Provider-side reference (debrid torrent hash, client torrent hash).
    remote_ref     TEXT    NOT NULL DEFAULT '' CHECK (length(remote_ref) <= 200),
    cached_ratio   REAL,
    bytes_total    INTEGER,
    bytes_done     INTEGER NOT NULL DEFAULT 0,
    rate_bps       INTEGER NOT NULL DEFAULT 0,
    -- Name of the file once imported into the library (relative to the source).
    imported_as    TEXT    NOT NULL DEFAULT '' CHECK (length(imported_as) <= 1024),
    import_done    INTEGER NOT NULL DEFAULT 0,
    -- The library was chosen by the server, file by file (ADR 0036).
    destination_auto INTEGER NOT NULL DEFAULT 0 CHECK (destination_auto IN (0, 1)),
    error_code     TEXT    NOT NULL DEFAULT '' CHECK (length(error_code) <= 64),
    error_message  TEXT    NOT NULL DEFAULT '' CHECK (length(error_message) <= 500),
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    finished_at    INTEGER,
    tmdb_id        INTEGER NOT NULL DEFAULT 0 CHECK (tmdb_id >= 0),
    music_artist   TEXT    NOT NULL DEFAULT '' CHECK (length(music_artist) <= 400),
    music_album    TEXT    NOT NULL DEFAULT '' CHECK (length(music_album) <= 400)
) STRICT;

INSERT INTO downloads_new (id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
    bytes_total, bytes_done, rate_bps, imported_as, import_done, destination_auto, error_code, error_message, created_at,
    updated_at, finished_at, tmdb_id, music_artist, music_album)
SELECT id, owner_id, library_id, name, source_kind, source_sealed, route, state, remote_ref, cached_ratio,
    bytes_total, bytes_done, rate_bps, imported_as, import_done, destination_auto, error_code, error_message, created_at,
    updated_at, finished_at, tmdb_id, music_artist, music_album FROM downloads;

DROP TABLE downloads;
ALTER TABLE downloads_new RENAME TO downloads;
CREATE INDEX downloads_owner ON downloads (owner_id, created_at DESC);

-- +goose StatementBegin
COMMIT;
-- +goose StatementEnd

PRAGMA foreign_keys = ON;
