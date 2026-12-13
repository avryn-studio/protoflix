-- +goose Up
-- A file that could not be read although its source was there (a read error, a
-- timeout): analysed again after retry_at, and given up after a few failures.
-- Only while the file is the one that failed (same size and date).
CREATE TABLE analysis_retries (
    file_id    BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    size_bytes INTEGER NOT NULL,
    mtime      INTEGER NOT NULL,
    failures   INTEGER NOT NULL CHECK (failures > 0),
    retry_at   INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- A series whose provider answered, but not yet for all its seasons: written
-- before they are asked for, removed after the last one. Asked again after retry_at.
CREATE TABLE match_unfinished (
    item_id  BLOB    PRIMARY KEY REFERENCES media_items (id) ON DELETE CASCADE,
    failures INTEGER NOT NULL CHECK (failures >= 0),
    retry_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Once, for what earlier versions left behind. Files called unreadable, perhaps
-- because their disk went away for a moment, are read again at the next analysis.
UPDATE media_files SET analysis_version = 0
WHERE id IN (SELECT file_id FROM media_analyses WHERE status = 'unreadable');

-- Names not understood, or taken for a bonus, are read again: their file may have
-- been renamed since. What is linked stays as it is.
UPDATE media_files SET identify_state = 'pending'
WHERE identify_state IN ('unrecognized', 'extra') AND presence <> 'deleted';

-- Series the provider knows, with a season it never said anything of: its answer
-- was probably cut short.
INSERT INTO match_unfinished (item_id, failures, retry_at)
SELECT m.id, 0, 0 FROM media_items m
WHERE m.kind = 'series' AND m.provider_checked_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM metadata_values v WHERE v.item_id = m.id AND v.source = 'provider:tmdb')
  AND EXISTS (SELECT 1 FROM media_items s WHERE s.parent_id = m.id AND s.kind = 'season'
              AND NOT EXISTS (SELECT 1 FROM metadata_values v WHERE v.item_id = s.id AND v.source = 'provider:tmdb'));

-- +goose Down
DROP TABLE match_unfinished;
DROP TABLE analysis_retries;
