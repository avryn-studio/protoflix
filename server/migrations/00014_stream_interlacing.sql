-- +goose Up

-- Interlaced video (TV recordings) cannot be copied to a browser: the
-- playback decision needs to know. Files are analysed again automatically:
-- the parser version went up.
ALTER TABLE media_streams ADD COLUMN interlaced INTEGER NOT NULL DEFAULT 0 CHECK (interlaced IN (0, 1));

-- +goose Down
ALTER TABLE media_streams DROP COLUMN interlaced;
