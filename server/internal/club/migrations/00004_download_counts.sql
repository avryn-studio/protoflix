-- +goose Up

-- Anonymous download and install counters (counts.go). Caddy writes a log
-- without addresses for updates.protoflix.club and /fichiers/applications/;
-- pfclub reads it and keeps only a count per day (UTC), kind and item. No
-- address, no identifier, no user agent beyond the ProtoFlix version, and
-- nothing per request: the lines are not kept once counted.
--   kind: deb, archive (item "<version> <arch>"), docker (item: the tag),
--         apk (item "<app> <version>"), install-check (item: the version of
--         the server that asked for stable/latest.json, or "other").
CREATE TABLE download_daily (
    day   TEXT    NOT NULL CHECK (length(day) = 10),
    kind  TEXT    NOT NULL CHECK (kind IN ('deb', 'archive', 'docker', 'apk', 'install-check')),
    item  TEXT    NOT NULL CHECK (length(item) BETWEEN 1 AND 64),
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (day, kind, item)
);

-- Where the reading of each log stopped: the file is known by a digest of its
-- first line (a rotated log starts with another), and read up to offset.
CREATE TABLE counts_cursor (
    path    TEXT    PRIMARY KEY,
    head    TEXT    NOT NULL DEFAULT '',
    offset  INTEGER NOT NULL DEFAULT 0,
    read_at INTEGER NOT NULL DEFAULT 0
);

-- The owner holds every permission; the admin every one but the roles'.
UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'stats.view')
WHERE id IN ('owner', 'admin') AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'stats.view');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(roles.permissions) WHERE value != 'stats.view')
WHERE id IN ('owner', 'admin');
DROP TABLE counts_cursor;
DROP TABLE download_daily;
