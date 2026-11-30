-- +goose Up
-- An account's playlists: its own, nobody else sees them.
CREATE TABLE playlists (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX playlists_account ON playlists (account_id, updated_at DESC);

-- A track may come twice: an entry is a place in the list, not a track.
CREATE TABLE playlist_entries (
    id          BLOB    PRIMARY KEY CHECK (length(id) = 16),
    playlist_id BLOB    NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    track_id    BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    added_at    INTEGER NOT NULL
) STRICT;
CREATE INDEX playlist_entries_order ON playlist_entries (playlist_id, position);
CREATE INDEX playlist_entries_track ON playlist_entries (track_id);

-- +goose Down
DROP TABLE playlist_entries;
DROP TABLE playlists;
