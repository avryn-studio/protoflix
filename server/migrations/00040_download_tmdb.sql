-- +goose Up
-- The TMDB id an owner may give when a download asks « film or series? » (ADR 0036):
-- the import writes it beside the file as a one-line NFO, which the catalogue reads.
ALTER TABLE downloads ADD COLUMN tmdb_id INTEGER NOT NULL DEFAULT 0 CHECK (tmdb_id >= 0);

-- +goose Down
ALTER TABLE downloads DROP COLUMN tmdb_id;
