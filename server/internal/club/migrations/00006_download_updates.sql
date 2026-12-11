-- +goose Up

-- One more kind of anonymous counts (counts.go):
--   update: a .deb or .tar.gz fetched by a ProtoFlix server updating itself
--           (agent « ProtoFlix/<version> »), item "<version> <arch>". Until
--           now such a fetch counted as a person's download.
-- And the checks of development builds (« 1.2.0-dev », « 1.2.0-dev.143 »),
-- the project's own servers, are not counted any more: the ones counted are
-- taken out. Their downloads of 2026-12-10 cannot be told apart in the table
-- once counted; a recount from the logs does it (docs/operations/club.md).
CREATE TABLE download_daily_new (
    day   TEXT    NOT NULL CHECK (length(day) = 10),
    kind  TEXT    NOT NULL CHECK (kind IN ('deb', 'archive', 'docker', 'docker-new', 'apk', 'update', 'install-check', 'client')),
    item  TEXT    NOT NULL CHECK (length(item) BETWEEN 1 AND 64),
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (day, kind, item)
);
INSERT INTO download_daily_new SELECT day, kind, item, count FROM download_daily
    WHERE NOT (kind = 'install-check' AND (lower(item) LIKE '%-dev%' OR lower(item) LIKE '%dirty%'));
DROP TABLE download_daily;
ALTER TABLE download_daily_new RENAME TO download_daily;

-- +goose Down
DELETE FROM download_daily WHERE kind = 'update';
CREATE TABLE download_daily_old (
    day   TEXT    NOT NULL CHECK (length(day) = 10),
    kind  TEXT    NOT NULL CHECK (kind IN ('deb', 'archive', 'docker', 'docker-new', 'apk', 'install-check', 'client')),
    item  TEXT    NOT NULL CHECK (length(item) BETWEEN 1 AND 64),
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (day, kind, item)
);
INSERT INTO download_daily_old SELECT day, kind, item, count FROM download_daily;
DROP TABLE download_daily;
ALTER TABLE download_daily_old RENAME TO download_daily;
