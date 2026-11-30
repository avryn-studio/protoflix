-- +goose Up
-- The photos of a private space (ADR 0018). Not catalogue items: a photo has
-- no edition, no version and no playback, and shared libraries must not take the
-- pictures lying around in film folders for photos.
CREATE TABLE private_photos (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id   BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    file_name    TEXT    NOT NULL,
    content_type TEXT    NOT NULL,
    size_bytes   INTEGER NOT NULL,
    width        INTEGER NOT NULL DEFAULT 0,
    height       INTEGER NOT NULL DEFAULT 0,
    -- As the camera wrote it, without a time zone.
    taken_at     TEXT,
    latitude     REAL,
    longitude    REAL,
    camera       TEXT    NOT NULL DEFAULT '',
    orientation  INTEGER NOT NULL DEFAULT 1,
    -- The date a list goes by: taken, else added.
    sort_at      TEXT    NOT NULL,
    created_at   INTEGER NOT NULL
) STRICT;
CREATE INDEX private_photos_account ON private_photos (account_id, sort_at DESC, id);

-- +goose Down
DROP TABLE private_photos;
