-- +goose Up

-- Whether accounts allowed to download may send files to this library: seeing
-- a library is not the right to add to it (ADR 0017). Closed until an
-- administrator opens it; administrators are not bound by it.
ALTER TABLE libraries ADD COLUMN accepts_downloads INTEGER NOT NULL DEFAULT 0 CHECK (accepts_downloads IN (0, 1));

-- +goose Down
ALTER TABLE libraries DROP COLUMN accepts_downloads;
