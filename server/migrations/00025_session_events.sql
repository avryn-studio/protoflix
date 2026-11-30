-- +goose Up

-- What happened during a playback, for an administrator to read it afterwards.
-- Bounded per session by the application; goes with the session.
CREATE TABLE playback_session_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  BLOB    NOT NULL REFERENCES playback_sessions (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('started', 'playing', 'paused', 'buffering', 'seek', 'software_fallback', 'ended')),
    position_ms INTEGER NOT NULL DEFAULT 0,
    detail      TEXT    NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX playback_session_events_session ON playback_session_events (session_id, id);

-- The history of an administrator: finished sessions, the latest first.
CREATE INDEX playback_sessions_ended ON playback_sessions (started_at DESC, id DESC) WHERE ended_at IS NOT NULL;

-- Works identified earlier are asked again, once: genres and roles now read in
-- the catalogue's language. Corrected values stay locked.
UPDATE media_items SET provider_checked_at = NULL
WHERE parent_id IS NULL AND EXISTS (SELECT 1 FROM external_ids x WHERE x.item_id = media_items.id AND x.provider = 'tmdb');

-- +goose Down
DROP INDEX playback_sessions_ended;
DROP TABLE playback_session_events;
