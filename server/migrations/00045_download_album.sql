-- +goose Up
-- The album a download files its music under (ADR 0036, §3 bis): the answer its
-- owner gave when asked « which album? », or what its first track said, so that
-- the tracks that say nothing follow it.
ALTER TABLE downloads ADD COLUMN music_artist TEXT NOT NULL DEFAULT '' CHECK (length(music_artist) <= 400);
ALTER TABLE downloads ADD COLUMN music_album TEXT NOT NULL DEFAULT '' CHECK (length(music_album) <= 400);

-- +goose Down
ALTER TABLE downloads DROP COLUMN music_album;
ALTER TABLE downloads DROP COLUMN music_artist;
