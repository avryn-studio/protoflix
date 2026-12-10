-- +goose Up

-- The YouTube Music playlists an account follows: the server reads each again
-- every few hours and downloads its new songs into the library, a limited
-- number a day (ADR 0051, V2 plan).
CREATE TABLE ytmusic_follows (
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    page_id    TEXT    NOT NULL,
    title      TEXT    NOT NULL,
    image      TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    synced_at  INTEGER,
    -- Songs asked for since it is followed, and those of the list still to
    -- ask for (the day's limit was reached).
    added      INTEGER NOT NULL DEFAULT 0,
    waiting    INTEGER NOT NULL DEFAULT 0,
    error      TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (account_id, page_id)
) STRICT, WITHOUT ROWID;

-- The songs of a followed playlist already asked for: never twice, even when
-- they leave the library afterwards.
CREATE TABLE ytmusic_follow_seen (
    account_id BLOB    NOT NULL,
    page_id    TEXT    NOT NULL,
    video_id   TEXT    NOT NULL,
    asked_at   INTEGER NOT NULL,
    PRIMARY KEY (account_id, page_id, video_id),
    FOREIGN KEY (account_id, page_id) REFERENCES ytmusic_follows (account_id, page_id) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;

CREATE INDEX ytmusic_follow_seen_asked ON ytmusic_follow_seen (account_id, asked_at);

-- +goose Down
DROP TABLE ytmusic_follow_seen;
DROP TABLE ytmusic_follows;
