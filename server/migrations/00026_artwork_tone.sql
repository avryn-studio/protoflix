-- +goose Up

-- What a client can know of an image before it arrives: its colour to fill the
-- room, where to frame it on a narrow screen. Worked out once, from the file.
ALTER TABLE artwork_assets ADD COLUMN dominant_color TEXT NOT NULL DEFAULT '';
ALTER TABLE artwork_assets ADD COLUMN focus_x REAL;
ALTER TABLE artwork_assets ADD COLUMN analyzed_at INTEGER;
CREATE INDEX artwork_assets_to_analyze ON artwork_assets (id) WHERE analyzed_at IS NULL;

-- +goose Down
DROP INDEX artwork_assets_to_analyze;
ALTER TABLE artwork_assets DROP COLUMN analyzed_at;
ALTER TABLE artwork_assets DROP COLUMN focus_x;
ALTER TABLE artwork_assets DROP COLUMN dominant_color;
