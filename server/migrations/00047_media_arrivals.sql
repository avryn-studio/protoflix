-- +goose Up
-- A film or an episode that is still downloading, already in the catalogue
-- (ADR 0048). Its media_files row stays 'settling' (being written), with its
-- path in the library's .protoflix folder; this row says what the download
-- knows: the name to identify it by, the TMDB id its owner gave, how much has
-- arrived. At the end the file row moves to its place and this row goes.
CREATE TABLE media_arrivals (
    file_id     BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    download_id BLOB    NOT NULL UNIQUE CHECK (length(download_id) = 16),
    -- The download's name: the .part file has none to read.
    name        TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 255),
    tmdb_id     INTEGER NOT NULL DEFAULT 0,
    bytes_total INTEGER NOT NULL CHECK (bytes_total > 0),
    bytes_done  INTEGER NOT NULL DEFAULT 0 CHECK (bytes_done >= 0),
    rate_bps    INTEGER NOT NULL DEFAULT 0 CHECK (rate_bps >= 0),
    state       TEXT    NOT NULL DEFAULT 'running' CHECK (state IN ('running', 'paused')),
    updated_at  INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE media_arrivals;
