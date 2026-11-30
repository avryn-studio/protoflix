-- +goose Up

-- A library groups media of one kind from one or more sources (ADR 0014).
-- Private libraries (ADR 0018) will set owner_account_id.
CREATE TABLE libraries (
    id               BLOB    PRIMARY KEY CHECK (length(id) = 16),
    name             TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    kind             TEXT    NOT NULL CHECK (kind IN ('movies', 'series', 'music', 'personal', 'private')),
    owner_account_id BLOB    REFERENCES accounts (id) ON DELETE CASCADE,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    CHECK ((kind = 'private') = (owner_account_id IS NOT NULL))
) STRICT;
CREATE UNIQUE INDEX libraries_name ON libraries (lower(name)) WHERE owner_account_id IS NULL;

-- A directory scanned for a library. Its state is probed: a share that is
-- down is "unavailable", never a reason to forget its titles (flows.md §10).
CREATE TABLE library_sources (
    id                  BLOB    PRIMARY KEY CHECK (length(id) = 16),
    library_id          BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    root_path           TEXT    NOT NULL CHECK (length(root_path) BETWEEN 1 AND 4096),
    state               TEXT    NOT NULL CHECK (state IN ('online', 'unavailable', 'permission_denied', 'io_error')),
    state_since         INTEGER NOT NULL,
    state_detail        TEXT    NOT NULL DEFAULT '',
    filesystem          TEXT    NOT NULL DEFAULT '',
    last_seen_online_at INTEGER,
    last_full_scan_at   INTEGER,
    created_at          INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX library_sources_root ON library_sources (root_path);
CREATE INDEX library_sources_library ON library_sources (library_id);

-- Libraries visible to an account whose policy is not "all libraries".
CREATE TABLE policy_libraries (
    account_id BLOB NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    library_id BLOB NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    PRIMARY KEY (account_id, library_id)
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE policy_libraries;
DROP TABLE library_sources;
DROP TABLE libraries;
