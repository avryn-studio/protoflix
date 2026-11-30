-- +goose Up

-- The music player (ADR 0057). One queue per device of an account, held by
-- the server: state is the queue (context, items, settings), rewritten when it
-- changes; the position, reported every 10 s, is kept beside it so that a
-- report does not rewrite the queue. Gone with the device or the account.
CREATE TABLE music_queues (
    account_id    BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    device_id     BLOB    NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    version       INTEGER NOT NULL CHECK (version > 0),
    state         TEXT    NOT NULL CHECK (json_valid(state)),
    position_item TEXT    NOT NULL DEFAULT '',
    position_ms   INTEGER NOT NULL DEFAULT 0 CHECK (position_ms >= 0),
    updated_at    INTEGER NOT NULL,
    PRIMARY KEY (account_id, device_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX music_queues_recent ON music_queues (account_id, updated_at DESC);

-- An account's default settings of the player: autoplay, shuffle, repeat,
-- crossfade, loudness, gapless.
CREATE TABLE music_settings (
    account_id BLOB    PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    settings   TEXT    NOT NULL CHECK (json_valid(settings)),
    updated_at INTEGER NOT NULL
) STRICT;

-- "J'aime" and "Pas ce titre", on this server only. song is "t:<track id hex>"
-- for the library, "v:<video>" for YouTube; what to show of it is kept, a
-- YouTube song having no row of its own.
CREATE TABLE music_feedback (
    account_id  BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    song        TEXT    NOT NULL CHECK (length(song) BETWEEN 3 AND 80),
    kind        TEXT    NOT NULL CHECK (kind IN ('like', 'not_this')),
    meta        TEXT    NOT NULL CHECK (json_valid(meta)),
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (account_id, song)
) STRICT, WITHOUT ROWID;
CREATE INDEX music_feedback_kind ON music_feedback (account_id, kind, created_at DESC);

-- What an account played through the player, from its reports: its tastes and
-- what it plays after what. A year, 5000 per account at most.
CREATE TABLE music_plays (
    id          INTEGER PRIMARY KEY,
    account_id  BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    song        TEXT    NOT NULL,
    artist      TEXT    NOT NULL DEFAULT '',
    played_ms   INTEGER NOT NULL DEFAULT 0 CHECK (played_ms >= 0),
    skipped     INTEGER NOT NULL DEFAULT 0 CHECK (skipped IN (0, 1)),
    at          INTEGER NOT NULL
) STRICT;
CREATE INDEX music_plays_account ON music_plays (account_id, at DESC);

-- +goose Down
DROP TABLE music_plays;
DROP TABLE music_feedback;
DROP TABLE music_settings;
DROP TABLE music_queues;
