-- +goose Up

-- HEVC whose rows can be decoded in parallel (WPP, entropy_coding_sync in its
-- picture parameters): the processor decodes it by rows of one picture rather
-- than by whole pictures (engine/ffmpeg/README.md). 0: no, or unknown.
ALTER TABLE media_streams ADD COLUMN wpp INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE media_streams DROP COLUMN wpp;
