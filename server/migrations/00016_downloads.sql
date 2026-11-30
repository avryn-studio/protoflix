-- +goose Up

-- Downloads (ADR 0017): one row per download, owned by an account. The
-- source (URL, magnet) may carry a token: it is sealed with the server
-- key, never stored in clear and never returned to clients.
CREATE TABLE downloads (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    owner_id       BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL DEFAULT '' CHECK (length(name) <= 255),
    source_kind    TEXT    NOT NULL CHECK (source_kind IN ('url', 'magnet', 'torrent_file')),
    source_sealed  BLOB    NOT NULL,
    route          TEXT    NOT NULL CHECK (route IN ('direct', 'debrid')),
    state          TEXT    NOT NULL CHECK (state IN ('queued', 'caching', 'downloading', 'paused', 'importing', 'completed', 'failed')),
    -- Provider-side reference (debrid torrent hash).
    remote_ref     TEXT    NOT NULL DEFAULT '' CHECK (length(remote_ref) <= 200),
    cached_ratio   REAL,
    bytes_total    INTEGER,
    bytes_done     INTEGER NOT NULL DEFAULT 0,
    rate_bps       INTEGER NOT NULL DEFAULT 0,
    -- Name of the file once imported into the library (relative to the source).
    imported_as    TEXT    NOT NULL DEFAULT '' CHECK (length(imported_as) <= 1024),
    error_code     TEXT    NOT NULL DEFAULT '' CHECK (length(error_code) <= 64),
    error_message  TEXT    NOT NULL DEFAULT '' CHECK (length(error_message) <= 500),
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    finished_at    INTEGER
) STRICT;

CREATE INDEX downloads_owner ON downloads (owner_id, created_at DESC);

-- The debrid account linked by the administrator. Only the provider's
-- token is kept, sealed; never the account password.
CREATE TABLE debrid_accounts (
    provider       TEXT    PRIMARY KEY CHECK (provider IN ('megadebrid')),
    account        TEXT    NOT NULL DEFAULT '' CHECK (length(account) <= 200),
    token_sealed   BLOB,
    premium_until  INTEGER,
    route_torrents INTEGER NOT NULL DEFAULT 1 CHECK (route_torrents IN (0, 1)),
    route_hosters  INTEGER NOT NULL DEFAULT 1 CHECK (route_hosters IN (0, 1)),
    error_code     TEXT    NOT NULL DEFAULT '' CHECK (length(error_code) <= 64),
    error_message  TEXT    NOT NULL DEFAULT '' CHECK (length(error_message) <= 500),
    updated_at     INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE debrid_accounts;
DROP TABLE downloads;
