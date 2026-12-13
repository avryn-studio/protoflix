-- +goose Up
-- What really happens with each file host of the debrid provider (ADR 0017):
-- its own list says « up » for hosts it then has no server for. Keyed by the
-- listed domain of the link, never the link itself.
CREATE TABLE debrid_hosters (
    provider   TEXT NOT NULL CHECK (length(provider) BETWEEN 1 AND 64),
    domain     TEXT NOT NULL CHECK (length(domain) BETWEEN 1 AND 253),
    -- Last time bytes came from this host, and last time no server was free for it.
    served_at  INTEGER,
    refused_at INTEGER,
    PRIMARY KEY (provider, domain)
) STRICT;

-- Bytes this server received through the provider, by host and by day of the
-- server's clock: what the account did elsewhere is not in it.
CREATE TABLE debrid_usage (
    provider TEXT    NOT NULL CHECK (length(provider) BETWEEN 1 AND 64),
    domain   TEXT    NOT NULL CHECK (length(domain) BETWEEN 1 AND 253),
    day      TEXT    NOT NULL CHECK (length(day) = 10),
    bytes    INTEGER NOT NULL CHECK (bytes >= 0),
    PRIMARY KEY (provider, domain, day)
) STRICT;

-- The host a debrided link is on, and when a download waiting for it tries again.
ALTER TABLE downloads ADD COLUMN hoster TEXT NOT NULL DEFAULT '' CHECK (length(hoster) <= 253);
ALTER TABLE downloads ADD COLUMN retry_at INTEGER;

-- +goose Down
ALTER TABLE downloads DROP COLUMN retry_at;
ALTER TABLE downloads DROP COLUMN hoster;
DROP TABLE debrid_usage;
DROP TABLE debrid_hosters;
