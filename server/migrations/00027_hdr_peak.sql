-- +goose Up

-- How bright a film says it goes, as read from its first frame (0: unknown).
ALTER TABLE media_streams ADD COLUMN hdr_peak_nits REAL NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE media_streams DROP COLUMN hdr_peak_nits;
