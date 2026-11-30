-- +goose NO TRANSACTION
-- +goose Up
-- A player says what failed on its side (a decoder, the audio, no picture):
-- a session event of its own, for the history and the diagnosis. SQLite cannot
-- change a CHECK in place: the table is rebuilt.
PRAGMA foreign_keys = OFF;

-- +goose StatementBegin
BEGIN IMMEDIATE;
-- +goose StatementEnd

CREATE TABLE playback_session_events_new (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  BLOB    NOT NULL REFERENCES playback_sessions (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('started', 'playing', 'paused', 'buffering', 'seek', 'software_fallback', 'client_error', 'ended')),
    position_ms INTEGER NOT NULL DEFAULT 0,
    detail      TEXT    NOT NULL DEFAULT ''
) STRICT;
INSERT INTO playback_session_events_new (id, session_id, at, kind, position_ms, detail)
SELECT id, session_id, at, kind, position_ms, detail FROM playback_session_events;
DROP TABLE playback_session_events;
ALTER TABLE playback_session_events_new RENAME TO playback_session_events;
CREATE INDEX playback_session_events_session ON playback_session_events (session_id, id);

-- +goose StatementBegin
COMMIT;
-- +goose StatementEnd

PRAGMA foreign_keys = ON;

-- +goose Down
PRAGMA foreign_keys = OFF;

-- +goose StatementBegin
BEGIN IMMEDIATE;
-- +goose StatementEnd

CREATE TABLE playback_session_events_new (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  BLOB    NOT NULL REFERENCES playback_sessions (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('started', 'playing', 'paused', 'buffering', 'seek', 'software_fallback', 'ended')),
    position_ms INTEGER NOT NULL DEFAULT 0,
    detail      TEXT    NOT NULL DEFAULT ''
) STRICT;
INSERT INTO playback_session_events_new (id, session_id, at, kind, position_ms, detail)
SELECT id, session_id, at, kind, position_ms, detail FROM playback_session_events WHERE kind != 'client_error';
DROP TABLE playback_session_events;
ALTER TABLE playback_session_events_new RENAME TO playback_session_events;
CREATE INDEX playback_session_events_session ON playback_session_events (session_id, id);

-- +goose StatementBegin
COMMIT;
-- +goose StatementEnd

PRAGMA foreign_keys = ON;
