-- +goose Up
-- Trailers of a work: a file beside it, or a video named by the metadata provider.
CREATE TABLE media_extras (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    item_id      BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL CHECK (kind IN ('trailer', 'teaser', 'clip')),
    source       TEXT    NOT NULL CHECK (source IN ('local', 'youtube')),
    file_id      BLOB    REFERENCES media_files (id) ON DELETE CASCADE,
    external_key TEXT,
    language     TEXT,
    name         TEXT    NOT NULL,
    official     INTEGER NOT NULL DEFAULT 0 CHECK (official IN (0, 1)),
    provider     TEXT,
    position     INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL,
    CHECK ((source = 'local' AND file_id IS NOT NULL AND external_key IS NULL)
        OR (source = 'youtube' AND file_id IS NULL AND external_key IS NOT NULL AND provider IS NOT NULL))
) STRICT;
CREATE INDEX media_extras_item ON media_extras (item_id);
CREATE UNIQUE INDEX media_extras_file ON media_extras (file_id) WHERE file_id IS NOT NULL;
CREATE UNIQUE INDEX media_extras_video ON media_extras (item_id, external_key) WHERE external_key IS NOT NULL;

-- When a provider was last asked: one request per work, not at each run.
CREATE TABLE media_extras_sync (
    item_id     BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    provider    TEXT    NOT NULL,
    external_id TEXT    NOT NULL,
    checked_at  INTEGER NOT NULL,
    PRIMARY KEY (item_id, provider)
) STRICT;

-- +goose Down
DROP TABLE media_extras_sync;
DROP TABLE media_extras;
