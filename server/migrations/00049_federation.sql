-- +goose Up

-- Links between ProtoFlix servers (ADR 0050). A server is its installation
-- key (Ed25519); a link belongs to one account on each side.

-- Accounts other than administrators allowed to make links.
CREATE TABLE federation_accounts (
    account_id BLOB    PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    granted_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- An invitation: only the SHA-256 of its secret is kept; it serves once.
CREATE TABLE federation_invites (
    id            BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id    BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    secret_sha256 BLOB    NOT NULL UNIQUE CHECK (length(secret_sha256) = 32),
    label         TEXT    NOT NULL DEFAULT '' CHECK (length(label) <= 80),
    expires_at    INTEGER NOT NULL,
    used_at       INTEGER,
    link_id       BLOB,
    created_at    INTEGER NOT NULL
) STRICT;
CREATE INDEX federation_invites_account ON federation_invites (account_id, created_at DESC);

-- A link to another server. peer_link_id is the link's id over there: the
-- other server names it in each request, signed by its key.
CREATE TABLE federation_links (
    id                BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id        BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    peer_key          BLOB    NOT NULL CHECK (length(peer_key) = 32),
    peer_link_id      BLOB    NOT NULL CHECK (length(peer_link_id) = 16),
    peer_name         TEXT    NOT NULL CHECK (length(peer_name) BETWEEN 1 AND 80),
    peer_account_name TEXT    NOT NULL DEFAULT '' CHECK (length(peer_account_name) <= 64),
    peer_addresses    TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(peer_addresses) AND json_type(peer_addresses) = 'array'),
    label             TEXT    NOT NULL DEFAULT '' CHECK (length(label) <= 80),
    -- active; suspended: refused, kept; revoked_by_peer: the other side undid it.
    state             TEXT    NOT NULL CHECK (state IN ('active', 'suspended', 'revoked_by_peer')),
    max_streams       INTEGER NOT NULL DEFAULT 2 CHECK (max_streams BETWEEN 0 AND 20),
    transcode_allowed INTEGER NOT NULL DEFAULT 1 CHECK (transcode_allowed IN (0, 1)),
    synced_at         INTEGER,
    sync_error        TEXT    NOT NULL DEFAULT '',
    last_seen_at      INTEGER,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    UNIQUE (peer_key, peer_link_id)
) STRICT;
CREATE INDEX federation_links_account ON federation_links (account_id);

-- What this server shares on a link: a library, or a work (a film, a
-- series), the work winning over its library.
CREATE TABLE federation_grants (
    link_id    BLOB    NOT NULL REFERENCES federation_links (id) ON DELETE CASCADE,
    scope      TEXT    NOT NULL CHECK (scope IN ('library', 'item')),
    target_id  BLOB    NOT NULL CHECK (length(target_id) = 16),
    level      TEXT    NOT NULL CHECK (level IN ('none', 'view', 'play', 'copy')),
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (link_id, scope, target_id)
) STRICT, WITHOUT ROWID;

-- Accounts of this server that see what the other one shares (the link's
-- owner always does).
CREATE TABLE federation_viewers (
    link_id    BLOB NOT NULL REFERENCES federation_links (id) ON DELETE CASCADE,
    account_id BLOB NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    PRIMARY KEY (link_id, account_id)
) STRICT, WITHOUT ROWID;

-- A library received on a link: a row of libraries, with one source whose
-- root is "federation:<link>:<library>", never scanned, probed nor checked.
CREATE TABLE federation_libraries (
    library_id BLOB    PRIMARY KEY REFERENCES libraries (id) ON DELETE CASCADE,
    link_id    BLOB    NOT NULL REFERENCES federation_links (id) ON DELETE CASCADE,
    remote_id  BLOB    NOT NULL CHECK (length(remote_id) = 16),
    name       TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    level      TEXT    NOT NULL CHECK (level IN ('view', 'play', 'copy')),
    UNIQUE (link_id, remote_id)
) STRICT;

-- Local rows made for what a link brought: works, files, images, by their
-- id over there.
CREATE TABLE federation_ids (
    link_id   BLOB NOT NULL REFERENCES federation_links (id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('item', 'file', 'artwork')),
    remote_id BLOB NOT NULL CHECK (length(remote_id) = 16),
    local_id  BLOB NOT NULL CHECK (length(local_id) = 16),
    -- item: the level of the work over there (view, play, copy).
    level     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (link_id, kind, remote_id)
) STRICT, WITHOUT ROWID;
CREATE UNIQUE INDEX federation_ids_local ON federation_ids (kind, local_id);

-- Copies of a title received from the other server.
CREATE TABLE federation_copies (
    id          BLOB    PRIMARY KEY CHECK (length(id) = 16),
    link_id     BLOB    NOT NULL REFERENCES federation_links (id) ON DELETE CASCADE,
    account_id  BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    remote_item BLOB    NOT NULL CHECK (length(remote_item) = 16),
    title       TEXT    NOT NULL,
    library_id  BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    state       TEXT    NOT NULL CHECK (state IN ('queued', 'running', 'done', 'failed', 'refused')),
    bytes_done  INTEGER NOT NULL DEFAULT 0,
    bytes_total INTEGER NOT NULL DEFAULT 0,
    error       TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
) STRICT;
CREATE INDEX federation_copies_link ON federation_copies (link_id, created_at DESC);

-- +goose Down
DROP TABLE federation_copies;
DROP TABLE federation_ids;
DROP TABLE federation_libraries;
DROP TABLE federation_viewers;
DROP TABLE federation_grants;
DROP TABLE federation_links;
DROP TABLE federation_invites;
DROP TABLE federation_accounts;
