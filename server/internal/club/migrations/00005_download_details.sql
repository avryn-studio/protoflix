-- +goose Up

-- Two more kinds of anonymous counts (counts.go), still one number per day,
-- kind and item, nothing per request:
--   docker-new: an image pull that downloaded the image's base layer, which
--               a machine that already had an earlier version does not fetch
--               again: a first installation; item: the architecture.
--   client:     the family of the client behind a download, in broad classes
--               (« deb Navigateur · Windows », « docker Docker · macOS
--               (OrbStack) »); never the user agent itself.
-- The docker item becomes "<version> <arch>", as for the packages.
CREATE TABLE download_daily_new (
    day   TEXT    NOT NULL CHECK (length(day) = 10),
    kind  TEXT    NOT NULL CHECK (kind IN ('deb', 'archive', 'docker', 'docker-new', 'apk', 'install-check', 'client')),
    item  TEXT    NOT NULL CHECK (length(item) BETWEEN 1 AND 64),
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (day, kind, item)
);
INSERT INTO download_daily_new SELECT day, kind, item, count FROM download_daily;
DROP TABLE download_daily;
ALTER TABLE download_daily_new RENAME TO download_daily;

-- +goose Down
DELETE FROM download_daily WHERE kind IN ('docker-new', 'client');
CREATE TABLE download_daily_old (
    day   TEXT    NOT NULL CHECK (length(day) = 10),
    kind  TEXT    NOT NULL CHECK (kind IN ('deb', 'archive', 'docker', 'apk', 'install-check')),
    item  TEXT    NOT NULL CHECK (length(item) BETWEEN 1 AND 64),
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (day, kind, item)
);
INSERT INTO download_daily_old SELECT day, kind, item, count FROM download_daily;
DROP TABLE download_daily;
ALTER TABLE download_daily_old RENAME TO download_daily;
