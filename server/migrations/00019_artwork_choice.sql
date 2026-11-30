-- +goose Up

-- An image chosen by an administrator stays: matching does not replace it.
ALTER TABLE artwork_assets ADD COLUMN locked INTEGER NOT NULL DEFAULT 0 CHECK (locked IN (0, 1));

-- Enough to choose between two works of the same name.
ALTER TABLE match_candidates ADD COLUMN poster_path TEXT NOT NULL DEFAULT '' CHECK (length(poster_path) <= 200);
ALTER TABLE match_candidates ADD COLUMN overview TEXT NOT NULL DEFAULT '' CHECK (length(overview) <= 2000);

-- +goose Down
ALTER TABLE match_candidates DROP COLUMN overview;
ALTER TABLE match_candidates DROP COLUMN poster_path;
ALTER TABLE artwork_assets DROP COLUMN locked;
