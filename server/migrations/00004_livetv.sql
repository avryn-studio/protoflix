-- +goose Up

-- Live TV sources (ADR 0021). Today only the Freebox; the app token is
-- sealed with secretbox (associated data "tv_sources/app_token/<id>").
CREATE TABLE tv_sources (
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
-- One Freebox per server.
CREATE UNIQUE INDEX tv_sources_kind ON tv_sources (kind);

-- Channels imported from a source. IDs stay stable across imports (matched
-- on the source's service id).
CREATE TABLE tv_channels (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    source_id  BLOB    NOT NULL REFERENCES tv_sources (id) ON DELETE CASCADE,
    number     INTEGER NOT NULL CHECK (number > 0),
    name       TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
    service    TEXT    NOT NULL DEFAULT '' CHECK (length(service) <= 64),
    variants   TEXT    NOT NULL CHECK (json_valid(variants)),
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX tv_channels_source ON tv_channels (source_id, number);

-- Programme guide (XMLTV), kept from 6 hours ago to 8 days ahead.
CREATE TABLE tv_programmes (
    id          BLOB    PRIMARY KEY CHECK (length(id) = 16),
    channel_id  BLOB    NOT NULL REFERENCES tv_channels (id) ON DELETE CASCADE,
    start_at    INTEGER NOT NULL,
    end_at      INTEGER NOT NULL,
    title       TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    subtitle    TEXT    NOT NULL DEFAULT '' CHECK (length(subtitle) <= 300),
    description TEXT    NOT NULL DEFAULT '' CHECK (length(description) <= 4000),
    category    TEXT    NOT NULL DEFAULT '' CHECK (length(category) <= 80),
    icon        TEXT    NOT NULL DEFAULT '' CHECK (length(icon) <= 1000),
    CHECK (end_at > start_at)
) STRICT;
CREATE INDEX tv_programmes_time ON tv_programmes (end_at, start_at);
CREATE INDEX tv_programmes_channel ON tv_programmes (channel_id, start_at);

-- +goose Down
DROP TABLE tv_programmes;
DROP TABLE tv_channels;
DROP TABLE tv_sources;
