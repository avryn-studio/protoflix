-- +goose Up

-- Where the administrator also wants the notifications (ADR 0034): Discord,
-- Telegram, ntfy, or a signed webhook. The address and its tokens are sealed
-- together with the server's secret key and never read back by the API
-- (associated data "notify_destinations/config_sealed/<id>").
CREATE TABLE notify_destinations (
    id            BLOB    PRIMARY KEY CHECK (length(id) = 16),
    kind          TEXT    NOT NULL CHECK (kind IN ('discord', 'telegram', 'ntfy', 'webhook')),
    name          TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 64),
    -- The kinds of notifications sent there.
    events        TEXT    NOT NULL CHECK (json_valid(events)),
    -- The administrator said this address is on the home's network.
    local_network INTEGER NOT NULL DEFAULT 0 CHECK (local_network IN (0, 1)),
    enabled       INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    config_sealed BLOB    NOT NULL,
    -- Grows with each change: a send that failed never sets aside what was corrected meanwhile.
    revision      INTEGER NOT NULL DEFAULT 1,
    -- Set aside after the last try: nothing more goes there until it works again.
    error_code    TEXT    NOT NULL DEFAULT '' CHECK (length(error_code) <= 64),
    error_at      INTEGER,
    last_sent_at  INTEGER,
    created_at    INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE notify_destinations;
