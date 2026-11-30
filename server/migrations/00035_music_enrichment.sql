-- +goose Up
-- What MusicBrainz said of an album. No id: asked, not found, asked again later.
CREATE TABLE music_enrichment (
    album_id   BLOB    PRIMARY KEY REFERENCES media_items (id) ON DELETE CASCADE,
    release_id TEXT    NOT NULL DEFAULT '',
    group_id   TEXT    NOT NULL DEFAULT '',
    checked_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE music_enrichment;
