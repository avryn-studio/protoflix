-- +goose Up

-- The loudness of music files that carry no ReplayGain tag, measured by the
-- server in the background (EBU R128, ADR 0057 lot 4): what their gain is
-- read from. A row holds for the file's size and mtime it was measured at;
-- a changed file is measured again.
CREATE TABLE music_loudness (
    file_id     BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    size_bytes  INTEGER NOT NULL,
    mtime       INTEGER NOT NULL,
    -- Integrated loudness and true peak; NULL when FFmpeg could not read the
    -- file (failure says why) or it is silence.
    lufs        REAL,
    peak_db     REAL,
    -- The album's loudness, its tracks' energy averaged by duration, once
    -- every present track of the album is measured.
    album_lufs  REAL,
    failure     TEXT,
    measured_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE music_loudness;
