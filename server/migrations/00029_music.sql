-- +goose NO TRANSACTION
-- ADR 0025. Rebuilding media_items as SQLite prescribes: foreign keys off (a
-- DROP would otherwise run every ON DELETE CASCADE), its own transaction, a
-- check of the keys before the commit. migrate up has taken a backup.

-- +goose Up
PRAGMA foreign_keys = OFF;

BEGIN IMMEDIATE;

CREATE TABLE media_items_new (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    kind           TEXT    NOT NULL CHECK (kind IN ('movie', 'series', 'season', 'episode', 'personal_video', 'album', 'track')),
    parent_id      BLOB    REFERENCES media_items_new (id) ON DELETE CASCADE,
    -- Top-level ancestor (itself for films, series, personal videos and albums):
    -- browsing, rights and availability are computed per root.
    root_id        BLOB    NOT NULL,
    index_number   INTEGER,         -- season or episode number; a track's place and title
    -- Grouping key of a top-level item: normalised title and year.
    match_key      TEXT    NOT NULL DEFAULT '',
    title          TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    sort_title     TEXT    NOT NULL,
    original_title TEXT    NOT NULL DEFAULT '',
    year           INTEGER CHECK (year IS NULL OR year BETWEEN 1880 AND 2200),
    synopsis       TEXT    NOT NULL DEFAULT '',
    -- Minimum age (0 = all audiences); NULL = unknown, hidden under an age
    -- limit (authn-authz.md §2).
    age_min        INTEGER CHECK (age_min IS NULL OR age_min IN (0, 10, 12, 16, 18)),
    genres         TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(genres) AND json_type(genres) = 'array'),
    -- unmatched: named from the file only; auto: identified by an NFO or a
    -- provider; pending_review: ambiguous; manual: set by an admin.
    match_state    TEXT    NOT NULL CHECK (match_state IN ('unmatched', 'auto', 'pending_review', 'manual')),
    added_at       INTEGER NOT NULL,
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    provider_checked_at INTEGER,
    CHECK ((kind IN ('season', 'episode', 'track')) = (parent_id IS NOT NULL)),
    CHECK (kind NOT IN ('season', 'episode', 'track') OR index_number IS NOT NULL),
    CHECK ((parent_id IS NULL) = (root_id = id))
) STRICT;

INSERT INTO media_items_new (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title,
                             original_title, year, synopsis, age_min, genres, match_state, added_at, created_at,
                             updated_at, provider_checked_at)
SELECT id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title,
       original_title, year, synopsis, age_min, genres, match_state, added_at, created_at,
       updated_at, provider_checked_at
FROM media_items;

DROP TABLE media_items;
ALTER TABLE media_items_new RENAME TO media_items;

CREATE UNIQUE INDEX media_items_top ON media_items (library_id, kind, match_key) WHERE parent_id IS NULL;
CREATE UNIQUE INDEX media_items_child ON media_items (parent_id, index_number) WHERE parent_id IS NOT NULL;
CREATE INDEX media_items_root ON media_items (root_id);
CREATE INDEX media_items_added ON media_items (added_at DESC, id) WHERE parent_id IS NULL;
CREATE INDEX media_items_title ON media_items (sort_title, id) WHERE parent_id IS NULL;
CREATE INDEX media_items_to_match ON media_items (library_id, provider_checked_at) WHERE parent_id IS NULL;

-- A season belongs to a series, an episode to a season, a track to an album,
-- in the same library.
-- +goose StatementBegin
CREATE TRIGGER media_items_parent_kind BEFORE INSERT ON media_items
WHEN NEW.parent_id IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'media_items: parent of a different kind or library')
    WHERE NOT EXISTS (
        SELECT 1 FROM media_items p
        WHERE p.id = NEW.parent_id AND p.library_id = NEW.library_id
          AND ((NEW.kind = 'season' AND p.kind = 'series') OR (NEW.kind = 'episode' AND p.kind = 'season')
               OR (NEW.kind = 'track' AND p.kind = 'album')));
END;
-- +goose StatementEnd

CREATE TABLE music_artists (
    id          BLOB    PRIMARY KEY CHECK (length(id) = 16),
    library_id  BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    name        TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 300),
    sort_name   TEXT    NOT NULL,
    match_key   TEXT    NOT NULL,
    musicbrainz_id TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    UNIQUE (library_id, match_key)
) STRICT;
CREATE INDEX music_artists_name ON music_artists (library_id, sort_name);

CREATE TABLE music_albums (
    item_id     BLOB    PRIMARY KEY REFERENCES media_items (id) ON DELETE CASCADE,
    artist_id   BLOB    NOT NULL REFERENCES music_artists (id),
    -- 1: the files name the artist of the album; 0: taken from a track, and
    -- "various artists" as soon as a second one appears.
    artist_tagged INTEGER NOT NULL DEFAULT 0 CHECK (artist_tagged IN (0, 1)),
    compilation INTEGER NOT NULL DEFAULT 0 CHECK (compilation IN (0, 1)),
    musicbrainz_id TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX music_albums_artist ON music_albums (artist_id);

CREATE TABLE music_tracks (
    item_id     BLOB    PRIMARY KEY REFERENCES media_items (id) ON DELETE CASCADE,
    disc        INTEGER NOT NULL DEFAULT 1 CHECK (disc >= 0),
    number      INTEGER NOT NULL DEFAULT 0 CHECK (number >= 0),
    artist      TEXT    NOT NULL DEFAULT '',
    musicbrainz_id TEXT NOT NULL DEFAULT ''
) STRICT;

-- What the file says of itself, kept for identification and later providers.
ALTER TABLE media_files ADD COLUMN tags TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(tags));

-- Audio files of music libraries wait for identification again, with their tags.
UPDATE media_files SET identify_state = 'pending'
WHERE identify_state = 'unrecognized' AND source_id IN (
    SELECT s.id FROM library_sources s JOIN libraries l ON l.id = s.library_id WHERE l.kind = 'music');

-- Any line here fails the commit: nothing may point to a lost row.
CREATE TEMP TABLE music_fk_check (n INTEGER NOT NULL CHECK (n = 0));
INSERT INTO music_fk_check SELECT count(*) FROM pragma_foreign_key_check;
DROP TABLE music_fk_check;

COMMIT;

PRAGMA foreign_keys = ON;

-- +goose Down
PRAGMA foreign_keys = OFF;

BEGIN IMMEDIATE;

DELETE FROM playback_session_events WHERE session_id IN (
    SELECT s.id FROM playback_sessions s JOIN media_items i ON i.id = s.item_id WHERE i.kind = 'track');
DELETE FROM playback_sessions WHERE item_id IN (SELECT id FROM media_items WHERE kind = 'track');
DELETE FROM playback_progress WHERE item_id IN (SELECT id FROM media_items WHERE kind = 'track');
DELETE FROM watch_history WHERE item_id IN (SELECT id FROM media_items WHERE kind = 'track');
UPDATE media_files SET version_id = NULL, identify_state = 'unrecognized' WHERE version_id IN (
    SELECT v.id FROM media_versions v JOIN editions e ON e.id = v.edition_id JOIN media_items i ON i.id = e.item_id
    WHERE i.kind = 'track');
DELETE FROM media_versions WHERE edition_id IN (
    SELECT e.id FROM editions e JOIN media_items i ON i.id = e.item_id WHERE i.kind = 'track');
DELETE FROM editions WHERE item_id IN (SELECT id FROM media_items WHERE kind = 'track');
DELETE FROM media_items WHERE kind = 'track';
DELETE FROM media_items WHERE kind = 'album';

ALTER TABLE media_files DROP COLUMN tags;
DROP TABLE music_tracks;
DROP TABLE music_albums;
DROP TABLE music_artists;

CREATE TABLE media_items_old (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    kind           TEXT    NOT NULL CHECK (kind IN ('movie', 'series', 'season', 'episode', 'personal_video')),
    parent_id      BLOB    REFERENCES media_items_old (id) ON DELETE CASCADE,
    root_id        BLOB    NOT NULL,
    index_number   INTEGER,
    match_key      TEXT    NOT NULL DEFAULT '',
    title          TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    sort_title     TEXT    NOT NULL,
    original_title TEXT    NOT NULL DEFAULT '',
    year           INTEGER CHECK (year IS NULL OR year BETWEEN 1880 AND 2200),
    synopsis       TEXT    NOT NULL DEFAULT '',
    age_min        INTEGER CHECK (age_min IS NULL OR age_min IN (0, 10, 12, 16, 18)),
    genres         TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(genres) AND json_type(genres) = 'array'),
    match_state    TEXT    NOT NULL CHECK (match_state IN ('unmatched', 'auto', 'pending_review', 'manual')),
    added_at       INTEGER NOT NULL,
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    provider_checked_at INTEGER,
    CHECK ((kind IN ('season', 'episode')) = (parent_id IS NOT NULL)),
    CHECK (kind NOT IN ('season', 'episode') OR index_number IS NOT NULL),
    CHECK ((parent_id IS NULL) = (root_id = id))
) STRICT;

INSERT INTO media_items_old (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title,
                             original_title, year, synopsis, age_min, genres, match_state, added_at, created_at,
                             updated_at, provider_checked_at)
SELECT id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title,
       original_title, year, synopsis, age_min, genres, match_state, added_at, created_at,
       updated_at, provider_checked_at
FROM media_items;

DROP TABLE media_items;
ALTER TABLE media_items_old RENAME TO media_items;

CREATE UNIQUE INDEX media_items_top ON media_items (library_id, kind, match_key) WHERE parent_id IS NULL;
CREATE UNIQUE INDEX media_items_child ON media_items (parent_id, index_number) WHERE parent_id IS NOT NULL;
CREATE INDEX media_items_root ON media_items (root_id);
CREATE INDEX media_items_added ON media_items (added_at DESC, id) WHERE parent_id IS NULL;
CREATE INDEX media_items_title ON media_items (sort_title, id) WHERE parent_id IS NULL;
CREATE INDEX media_items_to_match ON media_items (library_id, provider_checked_at) WHERE parent_id IS NULL;

-- +goose StatementBegin
CREATE TRIGGER media_items_parent_kind BEFORE INSERT ON media_items
WHEN NEW.parent_id IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'media_items: parent of a different kind or library')
    WHERE NOT EXISTS (
        SELECT 1 FROM media_items p
        WHERE p.id = NEW.parent_id AND p.library_id = NEW.library_id
          AND ((NEW.kind = 'season' AND p.kind = 'series') OR (NEW.kind = 'episode' AND p.kind = 'season')));
END;
-- +goose StatementEnd

COMMIT;

PRAGMA foreign_keys = ON;
