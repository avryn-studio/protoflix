-- +goose Up

-- Catalogue in layers (ADR 0014): item › edition › version › file. A film,
-- a series and its seasons and episodes, or a personal video are items; a
-- file never carries the catalogue, it points to a version.
CREATE TABLE media_items (
    id             BLOB    PRIMARY KEY CHECK (length(id) = 16),
    library_id     BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    kind           TEXT    NOT NULL CHECK (kind IN ('movie', 'series', 'season', 'episode', 'personal_video')),
    parent_id      BLOB    REFERENCES media_items (id) ON DELETE CASCADE,
    -- Top-level ancestor (itself for films, series and personal videos):
    -- browsing, rights and availability are computed per root.
    root_id        BLOB    NOT NULL,
    index_number   INTEGER,         -- season or episode number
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
    CHECK ((kind IN ('season', 'episode')) = (parent_id IS NOT NULL)),
    CHECK (kind NOT IN ('season', 'episode') OR index_number IS NOT NULL),
    CHECK ((parent_id IS NULL) = (root_id = id))
) STRICT;
CREATE UNIQUE INDEX media_items_top ON media_items (library_id, kind, match_key) WHERE parent_id IS NULL;
CREATE UNIQUE INDEX media_items_child ON media_items (parent_id, index_number) WHERE parent_id IS NOT NULL;
CREATE INDEX media_items_root ON media_items (root_id);
CREATE INDEX media_items_added ON media_items (added_at DESC, id) WHERE parent_id IS NULL;
CREATE INDEX media_items_title ON media_items (sort_title, id) WHERE parent_id IS NULL;

-- A season belongs to a series, an episode to a season, in the same library.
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

-- An edition of an item (theatrical, director's cut…); '' is the default.
CREATE TABLE editions (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    item_id    BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    label      TEXT    NOT NULL DEFAULT '' CHECK (length(label) <= 80),
    created_at INTEGER NOT NULL,
    UNIQUE (item_id, label)
) STRICT;

-- A technical version of an edition (4K HDR, 1080p…). Its label is derived
-- from the analysis of its files, never stored.
CREATE TABLE media_versions (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    edition_id BLOB    NOT NULL REFERENCES editions (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX media_versions_edition ON media_versions (edition_id);

-- Files point to their version; identical copies share one.
ALTER TABLE media_files ADD COLUMN version_id BLOB REFERENCES media_versions (id) ON DELETE SET NULL;
-- pending: to identify; linked: has a version; extra: trailer, sample…
-- (kept out of the catalogue); unrecognized: no title could be read
-- (series without episode numbers, for instance).
ALTER TABLE media_files ADD COLUMN identify_state TEXT NOT NULL DEFAULT 'pending'
    CHECK (identify_state IN ('pending', 'linked', 'extra', 'unrecognized'));
CREATE INDEX media_files_version ON media_files (version_id);
CREATE INDEX media_files_to_identify ON media_files (source_id) WHERE identify_state = 'pending' AND presence = 'present';

-- Metadata per field with provenance (ADR 0014). The value shown is the
-- locked one, else the one from the most trusted source; it is copied into
-- media_items for browsing.
CREATE TABLE metadata_values (
    item_id      BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    field        TEXT    NOT NULL CHECK (field IN ('title', 'original_title', 'sort_title', 'year', 'synopsis', 'age_min', 'genres')),
    source       TEXT    NOT NULL CHECK (source IN ('filename', 'nfo', 'manual') OR source LIKE 'provider:%'),
    value        TEXT    NOT NULL CHECK (json_valid(value)),
    is_locked    INTEGER NOT NULL DEFAULT 0 CHECK (is_locked IN (0, 1)),
    collected_at INTEGER NOT NULL,
    PRIMARY KEY (item_id, field, source)
) STRICT, WITHOUT ROWID;

-- Identifiers at metadata providers, from NFO files now, providers later.
CREATE TABLE external_ids (
    item_id     BLOB NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    library_id  BLOB NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    provider    TEXT NOT NULL CHECK (provider IN ('tmdb', 'imdb', 'tvdb')),
    external_id TEXT NOT NULL CHECK (length(external_id) BETWEEN 1 AND 32),
    PRIMARY KEY (item_id, provider)
) STRICT, WITHOUT ROWID;
CREATE UNIQUE INDEX external_ids_unique ON external_ids (library_id, provider, external_id);

-- +goose Down
DROP TABLE external_ids;
DROP TABLE metadata_values;
DROP INDEX media_files_to_identify;
DROP INDEX media_files_version;
ALTER TABLE media_files DROP COLUMN identify_state;
ALTER TABLE media_files DROP COLUMN version_id;
DROP TABLE media_versions;
DROP TABLE editions;
DROP TRIGGER media_items_parent_kind;
DROP TABLE media_items;
