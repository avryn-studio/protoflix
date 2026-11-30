-- +goose NO TRANSACTION
-- +goose Up

-- IPTV playlists (M3U) become TV sources next to the Freebox (ADR 0021).
-- SQLite cannot change CHECK constraints in place: tv_sources is rebuilt
-- (standard procedure: foreign keys off, copy, rename, check), so that
-- channels keep their source.
PRAGMA foreign_keys = OFF;

-- +goose StatementBegin
BEGIN;
-- +goose StatementEnd

CREATE TABLE tv_sources_new (
    id               BLOB    PRIMARY KEY CHECK (length(id) = 16),
    kind             TEXT    NOT NULL CHECK (kind IN ('freebox', 'm3u')),
    name             TEXT    NOT NULL DEFAULT '' CHECK (length(name) <= 80),
    url              TEXT    NOT NULL DEFAULT '' CHECK (length(url) <= 2000),
    allow_local      INTEGER NOT NULL DEFAULT 0 CHECK (allow_local IN (0, 1)),
    host             TEXT    NOT NULL DEFAULT '' CHECK (length(host) <= 255),
    model            TEXT    NOT NULL DEFAULT '' CHECK (length(model) <= 64),
    box_uid          TEXT    NOT NULL DEFAULT '' CHECK (length(box_uid) <= 64),
    state            TEXT    NOT NULL CHECK (state IN ('linked', 'denied', 'active', 'disabled')),
    scope            TEXT    NOT NULL DEFAULT 'all' CHECK (scope IN ('all', 'tnt')),
    epg              INTEGER NOT NULL DEFAULT 1 CHECK (epg IN (0, 1)),
    pvr              INTEGER NOT NULL DEFAULT 0 CHECK (pvr IN (0, 1)),
    xmltv_url        TEXT    NOT NULL DEFAULT '' CHECK (length(xmltv_url) <= 2000),
    max_streams      INTEGER NOT NULL DEFAULT 2 CHECK (max_streams BETWEEN 0 AND 16),
    app_token_sealed BLOB,
    last_sync_at     INTEGER NOT NULL DEFAULT 0,
    last_guide_at    INTEGER NOT NULL DEFAULT 0,
    last_error       TEXT    NOT NULL DEFAULT '' CHECK (length(last_error) <= 500),
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    CHECK (kind <> 'freebox' OR app_token_sealed IS NOT NULL),
    CHECK (kind <> 'm3u' OR length(url) > 0)
) STRICT;

INSERT INTO tv_sources_new (id, kind, host, model, box_uid, state, scope, epg, pvr, xmltv_url, max_streams,
                            app_token_sealed, last_sync_at, last_guide_at, last_error, created_at, updated_at)
SELECT id, kind, host, model, box_uid, state, scope, epg, pvr, xmltv_url, max_streams,
       app_token_sealed, last_sync_at, last_guide_at, last_error, created_at, updated_at
FROM tv_sources;

DROP TABLE tv_sources;
ALTER TABLE tv_sources_new RENAME TO tv_sources;
-- One Freebox per server; any number of playlists.
CREATE UNIQUE INDEX tv_sources_freebox ON tv_sources (kind) WHERE kind = 'freebox';

-- Playlist channels carry their own logo, group and guide id.
ALTER TABLE tv_channels ADD COLUMN logo     TEXT NOT NULL DEFAULT '' CHECK (length(logo) <= 1000);
ALTER TABLE tv_channels ADD COLUMN grp      TEXT NOT NULL DEFAULT '' CHECK (length(grp) <= 64);
ALTER TABLE tv_channels ADD COLUMN guide_id TEXT NOT NULL DEFAULT '' CHECK (length(guide_id) <= 128);

-- +goose StatementBegin
COMMIT;
-- +goose StatementEnd

PRAGMA foreign_keys = ON;

-- +goose Down
PRAGMA foreign_keys = OFF;

-- +goose StatementBegin
BEGIN;
-- +goose StatementEnd

DELETE FROM tv_programmes WHERE channel_id IN (
    SELECT c.id FROM tv_channels c JOIN tv_sources s ON s.id = c.source_id WHERE s.kind = 'm3u');
DELETE FROM tv_channels WHERE source_id IN (SELECT id FROM tv_sources WHERE kind = 'm3u');
DELETE FROM tv_sources WHERE kind = 'm3u';

ALTER TABLE tv_channels DROP COLUMN guide_id;
ALTER TABLE tv_channels DROP COLUMN grp;
ALTER TABLE tv_channels DROP COLUMN logo;

CREATE TABLE tv_sources_old (
    id               BLOB    PRIMARY KEY CHECK (length(id) = 16),
    kind             TEXT    NOT NULL CHECK (kind IN ('freebox')),
    host             TEXT    NOT NULL CHECK (length(host) BETWEEN 1 AND 255),
    model            TEXT    NOT NULL DEFAULT '' CHECK (length(model) <= 64),
    box_uid          TEXT    NOT NULL DEFAULT '' CHECK (length(box_uid) <= 64),
    state            TEXT    NOT NULL CHECK (state IN ('linked', 'denied')),
    scope            TEXT    NOT NULL DEFAULT 'all' CHECK (scope IN ('all', 'tnt')),
    epg              INTEGER NOT NULL DEFAULT 1 CHECK (epg IN (0, 1)),
    pvr              INTEGER NOT NULL DEFAULT 0 CHECK (pvr IN (0, 1)),
    xmltv_url        TEXT    NOT NULL DEFAULT '' CHECK (length(xmltv_url) <= 2000),
    max_streams      INTEGER NOT NULL DEFAULT 2 CHECK (max_streams BETWEEN 1 AND 4),
    app_token_sealed BLOB    NOT NULL,
    last_sync_at     INTEGER NOT NULL DEFAULT 0,
    last_guide_at    INTEGER NOT NULL DEFAULT 0,
    last_error       TEXT    NOT NULL DEFAULT '' CHECK (length(last_error) <= 500),
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL
) STRICT;
INSERT INTO tv_sources_old SELECT id, kind, host, model, box_uid, state, scope, epg, pvr, xmltv_url, max_streams,
       app_token_sealed, last_sync_at, last_guide_at, last_error, created_at, updated_at FROM tv_sources;
DROP TABLE tv_sources;
ALTER TABLE tv_sources_old RENAME TO tv_sources;
CREATE UNIQUE INDEX tv_sources_kind ON tv_sources (kind);

-- +goose StatementBegin
COMMIT;
-- +goose StatementEnd

PRAGMA foreign_keys = ON;
