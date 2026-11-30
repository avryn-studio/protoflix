-- +goose Up

-- Who made and plays a work, and the saga it belongs to, as a provider says.
-- One person or one saga across every library: rights are checked through the
-- works they are attached to.
CREATE TABLE people (
    id          BLOB PRIMARY KEY CHECK (length(id) = 16),
    source      TEXT NOT NULL,
    external_id TEXT NOT NULL,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 300),
    photo_path  TEXT NOT NULL DEFAULT '',
    UNIQUE (source, external_id)
) STRICT;

CREATE TABLE item_credits (
    item_id   BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    person_id BLOB    NOT NULL REFERENCES people (id) ON DELETE CASCADE,
    role      TEXT    NOT NULL CHECK (role IN ('actor', 'director', 'writer', 'creator')),
    character TEXT    NOT NULL DEFAULT '',
    position  INTEGER NOT NULL,
    PRIMARY KEY (item_id, person_id, role)
) STRICT, WITHOUT ROWID;
CREATE INDEX item_credits_person ON item_credits (person_id, item_id);

CREATE TABLE collections (
    id            BLOB PRIMARY KEY CHECK (length(id) = 16),
    source        TEXT NOT NULL,
    external_id   TEXT NOT NULL,
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 300),
    poster_path   TEXT NOT NULL DEFAULT '',
    backdrop_path TEXT NOT NULL DEFAULT '',
    UNIQUE (source, external_id)
) STRICT;

CREATE TABLE item_collections (
    item_id       BLOB PRIMARY KEY REFERENCES media_items (id) ON DELETE CASCADE,
    collection_id BLOB NOT NULL REFERENCES collections (id) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;
CREATE INDEX item_collections_collection ON item_collections (collection_id, item_id);

-- Search also finds a work by these names. FTS5 cannot add a column: rebuilt
-- empty of them, filled as the works are asked again below.
DROP TABLE search_words;
CREATE VIRTUAL TABLE search_words USING fts5(
    item_id UNINDEXED, title, original_title, genres, credits,
    tokenize = 'unicode61 remove_diacritics 2'
);
INSERT INTO search_words (item_id, title, original_title, genres, credits)
SELECT id, title, original_title, (SELECT group_concat(value, ' ') FROM json_each(genres)), ''
FROM media_items WHERE parent_id IS NULL;

-- Works already identified are asked again, once, for what they now lack.
-- Corrected values stay locked.
UPDATE media_items SET provider_checked_at = NULL
WHERE parent_id IS NULL AND EXISTS (SELECT 1 FROM external_ids x WHERE x.item_id = media_items.id AND x.provider = 'tmdb');

-- +goose Down
DROP TABLE search_words;
CREATE VIRTUAL TABLE search_words USING fts5(
    item_id UNINDEXED, title, original_title, genres,
    tokenize = 'unicode61 remove_diacritics 2'
);
INSERT INTO search_words (item_id, title, original_title, genres)
SELECT id, title, original_title, (SELECT group_concat(value, ' ') FROM json_each(genres))
FROM media_items WHERE parent_id IS NULL;
DROP TABLE item_collections;
DROP TABLE collections;
DROP TABLE item_credits;
DROP TABLE people;
