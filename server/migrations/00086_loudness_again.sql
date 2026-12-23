-- +goose Up

-- Up to 1.4.2 the packages' FFmpeg had no ebur128 filter: every song was
-- noted as unreadable, for good. Those notes are dropped, and the songs
-- measured again; one that is really unreadable is noted once more.
DELETE FROM music_loudness WHERE failure IS NOT NULL;

-- +goose Down
SELECT 1;
