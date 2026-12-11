-- +goose Up
-- What a download's name says it is, found before any file is there (V2): the
-- work's title and picture at TMDB, in the library or at MusicBrainz, and what
-- « which album? » proposes. JSON written by the downloads service alone, apart
-- from the job's own updates.
ALTER TABLE downloads ADD COLUMN guess TEXT NOT NULL DEFAULT '' CHECK (length(guess) <= 8000);

-- +goose Down
ALTER TABLE downloads DROP COLUMN guess;
