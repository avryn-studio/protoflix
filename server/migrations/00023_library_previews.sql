-- +goose Up

-- Seek bar images are worth asking for: they read every file once, which a small
-- server feels. Off until an administrator turns them on.
ALTER TABLE libraries ADD COLUMN previews_enabled INTEGER NOT NULL DEFAULT 0 CHECK (previews_enabled IN (0, 1));

-- +goose Down
ALTER TABLE libraries DROP COLUMN previews_enabled;
