-- +goose Up

-- Last time a metadata provider was asked about an item (NULL: never, or
-- reset because a new episode arrived). Unmatched items are asked again
-- after a while; manual ones never.
ALTER TABLE media_items ADD COLUMN provider_checked_at INTEGER;
CREATE INDEX media_items_to_match ON media_items (library_id, provider_checked_at) WHERE parent_id IS NULL;

-- Candidates of an ambiguous match, for the admin to choose (ADR 0014).
CREATE TABLE match_candidates (
    item_id     BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    provider    TEXT    NOT NULL,
    external_id TEXT    NOT NULL CHECK (length(external_id) BETWEEN 1 AND 32),
    title       TEXT    NOT NULL,
    year        INTEGER,
    score       REAL    NOT NULL CHECK (score BETWEEN 0 AND 1),
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (item_id, provider, external_id)
) STRICT, WITHOUT ROWID;

-- Images of an item at a provider. The bytes are fetched on first use and
-- cached in CACHE_DIR/artwork (regenerable); only the reference is kept.
CREATE TABLE artwork_assets (
    id          BLOB    PRIMARY KEY CHECK (length(id) = 16),
    item_id     BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('poster', 'backdrop', 'logo', 'still', 'thumb')),
    source      TEXT    NOT NULL,
    remote_path TEXT    NOT NULL CHECK (length(remote_path) BETWEEN 2 AND 200),
    language    TEXT    NOT NULL DEFAULT '',
    width       INTEGER NOT NULL DEFAULT 0,
    height      INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    UNIQUE (item_id, kind, source)
) STRICT;

-- +goose Down
DROP TABLE artwork_assets;
DROP TABLE match_candidates;
DROP INDEX media_items_to_match;
ALTER TABLE media_items DROP COLUMN provider_checked_at;
